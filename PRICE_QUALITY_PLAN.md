# Price quality and speed: implementation plan

Status: **implemented (uncommitted)**, decisions D1 to D8 accepted as recommended. See section 9 for how the build differs from this plan.

Three improvements to market price recording, in the order they should be built:

1. **Outlier warning.** Warn staff when a price is far from the crop's recent median in that region.
2. **Visible edit history.** Show what an edited price used to be, on the public record.
3. **Bulk entry.** Record a whole market survey (10 to 30 crops) in one table.

They share code (the same price checks run for a single entry, an edit and a bulk row), so they are planned together but ship as three separate commits.

## 1. What exists today (verified in the code)

| Area | Today |
|---|---|
| Price checks | `service/price_service.go`: `validPrice` only rejects `<= 0` and `> 1,000,000`. |
| Recording | `POST /api/market-prices` (one record), `PUT/DELETE /api/market-prices/{id}` (edit, soft delete, audited). |
| Edited marker | `MarketPrice` has `edited`, `lastEditedAt`. The staff page (`ManageMarketPricesPage.tsx`) shows an "Edited" badge. The public page (`MarketPriceMonitoringPage.tsx`) shows nothing. Old and new values exist only in the audit trail, which the public cannot read. |
| Recording UI | One form: crop picker, price, unit, date, market, source. |
| Reads | `PriceRepository.ListPriceHistory` / `GetLatestPrice` (exclude soft-deleted records). Prices are stored per record with `crop_id`, `unit`, `region`, `tenant_id`, `recorded_at`. |

## 2. Feature 1: price outlier warning

### Rules

- **Reference value:** the median of visible price records for the same **crop**, same **unit** and same **region**, recorded in the last **30 days**. A median ignores one earlier typo, so a past mistake does not shift the reference.
- **Minimum evidence:** at least **3** records. With fewer, no warning is shown (a new crop or a quiet region should not nag).
- **Outlier:** the new price is more than **3 times** the median or less than **one third** of it. The two numbers are named constants (`outlierHighFactor`, `outlierLowFactor`) in the service.
- **Warn, not block.** Real prices do jump (typhoon, shortage). Staff see the warning and may confirm. The existing 1,000,000 ceiling stays as the only hard limit.
- **Units are never mixed.** A price per sack is only compared with other prices per sack.
- **Other municipalities count.** The region median uses all municipalities' records in the region, not only the recorder's own, so a municipality with a short history is still checked.
- **Edits are checked too**, with the same rule (editing a ₱27 price to ₱2700 should warn).

### How the check reaches the user

Two parts, so staff get the warning before they submit and the server stays the authority:

1. **Live hint.** `GET /api/market-prices/reference?cropId=&unit=&region=` returns `{ median, count, from, to, low, high }` (or `count: 0`). The form shows "Usual price in your region: ₱27.50 per kg (12 records, last 30 days)" under the price field as soon as crop and unit are chosen, and an amber warning when the typed price falls outside the band. Public read, cached 2 minutes (the price cache is already cleared on every write).
2. **Server enforcement.** `POST` and `PUT` return **409** with `{ "error": "...", "code": "price_outlier", "median": 27.5, "count": 12 }` when the price is an outlier and the request does not carry `"confirmOutlier": true`. The UI turns that into a "Save anyway" confirmation. Saving anyway stores `outlierConfirmed: true` on the record and writes the median and the confirmation in the audit entry's note.

So the warning cannot be skipped by a client that ignores the hint, and an API user sees the same rule.

### Data and code changes

| Layer | Change |
|---|---|
| Model | `MarketPrice.OutlierConfirmed bool` (`bson:"outlier_confirmed,omitempty"`, json `outlierConfirmed,omitempty`). `CreateMarketPriceRequest` and `UpdateMarketPriceRequest` gain `ConfirmOutlier bool`. New `PriceReference` response type and `ErrPriceOutlier` (a typed error carrying median and count; the handler maps it to 409 plus the JSON above). |
| Repository | `RecentPrices(ctx, cropID, unit, region, since, limit)` returns only the price values of the last 30 days (projection, limit 200, excludes soft-deleted). The median is computed in Go. This avoids `$median`, which needs MongoDB 7 and is not guaranteed on every Atlas or local version. Uses the existing `(crop_id, region, recorded_at)` index. |
| Service | `PriceService.Reference(...)`; `checkOutlier(ctx, cropID, unit, region, price, confirm)` called from `CreatePriceRecord` and `UpdatePriceRecord` after the existing validation. The median helper is a small pure function with its own unit test. |
| Handler/router | `GET /api/market-prices/reference` (public, like the other price reads); 409 mapping in `writePriceError` and `CreateRecord`. |
| Audit | `price.record` / `price.update` entries get a note such as `Outlier confirmed: ₱2700 vs median ₱27.50 (12 records)`. No new action key. |
| Web | `api/price.ts` (`reference`, `confirmOutlier` payload), `ManageMarketPricesPage.tsx` (hint line, amber state, "Save anyway" step in the create form and the edit dialog). A small shared `PriceHint` component so the single form, the edit dialog and the bulk table show the same wording. |

### Edge cases

- Crop retired or unit not allowed: existing errors come first, the outlier check runs last.
- Region empty for the recorder: already rejected earlier.
- Median of an even count: average of the two middle values.
- A price that equals the band edge is not an outlier (strict comparison).
- Backdated records (a date in the past): the 30-day window is relative to **today**, not the record date, so back-filling last month's prices can warn wrongly. Rule: skip the check when the recorded date is more than 30 days old. Same-month backdating is checked.
- Race: two near-identical submissions are both judged on the data at their time; this is a warning, not an integrity rule, so no locking.

### Tests

- Median helper: odd, even, empty, one value, duplicates (table test).
- Service (Mongo-backed): under 3 records means no warning; exact boundary; high and low outliers; other unit ignored; other region ignored; soft-deleted records ignored; records older than 30 days ignored; confirm flag saves and sets `outlierConfirmed`; audit note present; edit path; backdated record skipped.
- Handler/router: 409 body shape; `reference` endpoint is public; a viewer without `prices.record` still gets 403 before any outlier logic.
- Mutation checks: flip the factor comparison, drop the unit filter, drop the soft-delete filter, drop the minimum count. Each must fail a test.

## 3. Feature 2: visible edit history

### What "visible" means

The public may see **that** a price was changed and **what it was before**, but not who changed it (that stays in the audit trail, which is private to the municipality and Platform Admin).

### Design

Store a small snapshot on the record the first time it is edited, and keep it updated:

- `originalPrice`, `originalUnit`: set **once**, on the first edit, from the values at that moment. Never overwritten later.
- `editCount`: incremented on each effective edit.
- `lastEditedAt`: already exists.

The record then answers "was ₱27.50 per kg when first published, edited 2 times, last on Oct 29" without exposing intermediate steps or the editor. (The previous value is the same as the original after one edit, which is the common case; a full public step-by-step history is deliberately not built, since it would expose more than the municipality may want and the audit trail already has it for authorized readers.)

| Layer | Change |
|---|---|
| Model | `MarketPrice`: `OriginalPrice *float64`, `OriginalUnit string`, `EditCount int`, all `omitempty` and public in JSON. `Edited` stays for compatibility. |
| Service | `UpdatePriceRecord`: when `p.Edited` is false, set `original_price`/`original_unit` from the current values; always `$inc` the edit count (done in the same `Update` call as the other fields, so it is atomic with the change). Only effective edits count (the existing "nothing to update" check already rejects no-ops). |
| Backfill | Records edited before this feature have no original. They keep working: the UI falls back to "Edited on <date>" with no old price. No migration is needed, and nothing is invented. |
| Web, staff page | Under the price: `was ₱27.50 per kg` (struck through, small) and an "Edited" badge. |
| Web, public page | `MarketPriceMonitoringPage.tsx` currently does not show the marker at all, so the table and the latest-price card get the same badge and line. |
| Accessibility | A `title` tooltip alone does not work on touch or for screen readers. So the "was ₱… (edited N times, last on …)" text is rendered **inline** (small text), and the badge has an `aria-label` with the same sentence. No hover-only information. |
| Unit changed | If the unit changed, the old price is not comparable; show "was ₱X per sack" using `originalUnit` instead of a misleading difference. |

### Tests

- First edit stores the original; second edit keeps it and increments the count; no-op edit changes nothing.
- Unit change stores `originalUnit`.
- Legacy edited record (no original) serializes without the fields and the web falls back (a TypeScript-level check plus a screenshot).
- Public JSON never includes the editor id (already `json:"-"`; add an assertion).
- Mutation check: overwrite the original on each edit; it must fail a test.

## 4. Feature 3: bulk price entry

### User flow

A **Record many** button on the price page opens a full-width panel (a table, not a small dialog):

1. Shared header: **date** (default today), **market / trading post**, **data source**. These apply to every row, which is how a survey works.
2. A table: one row per crop with **crop**, **price**, **unit** (limited to the crop's units, default unit preselected), and a status cell.
3. **Start from my last survey** button: fills the rows with the crops the municipality recorded most recently (up to 30) and leaves the price empty, so staff only type numbers. This is the main time saver, because a market survey covers the same crops every day.
4. Keyboard: Enter in a price field moves to the next row's price; the last row's Enter adds a new row; a remove button per row; a crop picker per row (reusing `CropPicker`).
5. **Save all** sends every row. Rows that are saved turn green and show a check; rows with a problem stay in the table with the message next to them, so staff fix only those and press Save again. Nothing is lost and nothing is saved twice.
6. A draft of the table (rows and header) is kept in `localStorage` so a closed tab or a lost connection does not erase half a survey. It is cleared after a fully successful save.

Pasting from a spreadsheet and CSV upload are **not** in this plan (see section 7).

### API

`POST /api/market-prices/bulk`

```json
{
  "recordedAt": "2026-10-29",
  "marketLocation": "Valencia Public Market",
  "source": "DA-AMAS",
  "items": [
    { "cropId": "...", "unit": "kg", "price": 45.5, "confirmOutlier": false }
  ]
}
```

Response **200** with one result per item, in order:

```json
{ "results": [
  { "index": 0, "status": "saved", "id": "..." },
  { "index": 1, "status": "error", "error": "Tomato cannot be priced per ton (use kg, sack)" },
  { "index": 2, "status": "outlier", "median": 27.5, "count": 12, "error": "..." }
] }
```

Rules:

- **Per-row outcome, not all-or-nothing.** Valid rows are saved; invalid rows are reported and not saved. This fits the "fix only the broken ones" flow. (All-or-nothing was rejected: one typo in 30 rows would block the other 29.)
- **Outlier rows are not saved** until the row is resent with `confirmOutlier: true`, the same rule as single entry.
- **Limits:** 1 to 50 items per request; the whole request body is capped at the existing 1 MB decode limit; route rate limit 10 per minute per IP (like crop requests).
- **Duplicates inside one request** (same crop and unit twice) are rejected for the later row.
- **Duplicate of an earlier record** (same tenant, crop, unit, date and market already exists): reported as a warning row `duplicate` that needs `confirmDuplicate: true`, so a double click or a re-run of the same survey does not silently double the data. (Applies to bulk only; single entry is unchanged.)
- **Authorization is identical to single entry:** the actor must be an approved staff role with `prices.record`; the tenant and region come from the stored actor, never from the request. The Platform Admin and farmers are refused (403, audited as `denied` once for the request).
- **Reuse, not a copy:** the service factors the existing single-record logic into one `buildPrice(...)` (validation, crop lookup, unit check, date, outlier check) used by both `CreatePriceRecord` and the bulk path. The bulk path calls it per row. This is a small refactor of working code and is covered by the existing single-entry tests.
- **Insert:** `InsertMany` for the rows that passed (one round trip), then one cache clear.
- **Audit:** one `price.record` entry per saved record (same as today, so the trail and its filters stay uniform), each with the note `bulk entry` and a shared batch id in the note. No new audit action.

| Layer | Change |
|---|---|
| Model | `BulkPriceRequest`, `BulkPriceItem`, `BulkPriceResult`. |
| Repository | `CreateMany(ctx, []*MarketPrice)`; `ExistsSameDay(ctx, tenantID, cropID, unit, day, market)` for the duplicate check (one query per row, bounded by the 50-item cap; a single `$or` query is a later optimisation). |
| Service | `buildPrice` refactor; `CreatePriceRecordsBulk`. |
| Handler/router | `POST /api/market-prices/bulk` (staff roles) with `RateLimit(10, time.Minute)`. |
| Web | `components/prices/BulkPriceEntry.tsx` (table, draft storage, row states), a **Record many** button on `ManageMarketPricesPage.tsx`, `priceApi.createBulk`. Uses the shared `Modal`-style full-width layout, `CropPicker`, `FormField`, `<Icon/>`; on phones the table collapses to one card per row (like the existing tenant table). |

### Tests

- Authorization: viewer without `prices.record`, tenantless staff, farmer, Platform Admin (all 403; denied audit logged once).
- Partial success: a mixed request saves only valid rows and the results align by index.
- Limits: 0 items, 51 items, duplicate crop and unit in one request, retired crop, wrong unit, future date.
- Outlier and duplicate rows need their confirm flags; resending with the flag saves them.
- Tenant and region come from the actor even if the request names others.
- One audit entry per saved record; cache cleared (latest price reflects the batch).
- Mutation checks: remove the permission check, remove the per-row unit check, save outlier rows without confirm, ignore the item cap.
- Live scenario against a throwaway database: 30-row survey, one typo row, one outlier, one duplicate rerun.
- Screenshots: desktop, dark, phone, with errors shown.

## 5. Build order

| Phase | Work | Check |
|---|---|---|
| 1 | Median helper, `RecentPrices`, `Reference`, outlier check in create and update, 409 mapping, tests | `go build/vet/test` with `TEST_MONGO_URI`, no SKIP, mutation checks |
| 2 | Web: hint line, amber state, "Save anyway" in the form and edit dialog | `tsc`, lint, screenshots |
| 3 | Edit snapshot fields, `UpdatePriceRecord` change, tests | Go tests |
| 4 | Web: edit history line and badge on the staff and public pages | `tsc`, screenshots (light, dark, phone) |
| 5 | `buildPrice` refactor, `CreateMany`, bulk endpoint, tests | Go tests, mutation checks |
| 6 | Web: `BulkPriceEntry`, draft storage, "Start from my last survey" | `tsc`, lint, build, emoji guard, screenshots |
| 7 | Live end-to-end run, docs (`CLAUDE.md`, project skill), implementation notes in this file | all checks green |

Features can be reviewed and committed separately (1 plus 2, then 3 plus 4, then 5 plus 6). Feature 3 depends on feature 1 (bulk rows use the outlier check); feature 2 is independent.

## 6. Risks and mitigations

| Risk | Mitigation |
|---|---|
| Warning fatigue: staff click "Save anyway" without reading | Warn only at a wide band (3x), only with enough evidence, show the median and count in the message, and keep a record flag plus audit note so repeated overrides are visible to the municipality admin. |
| Wrong reference from sparse or bad data | Minimum 3 records, a median instead of a mean, units never mixed, soft-deleted records excluded. |
| A bulk request saves half and the user does not notice | Per-row results are always shown, saved rows are marked, the button label shows "3 rows need attention", and the draft is kept until everything is saved. |
| Double submission of a survey | Duplicate detection (same tenant, crop, unit, date, market) needs an explicit confirm. |
| Refactoring `CreatePriceRecord` breaks single entry | The refactor is a pure extraction covered by the existing single-entry tests, which run first, unchanged. |
| Public exposure of internal information | Only the original price and unit and the edit count are public; the editor and every intermediate value stay in the private audit trail. |
| Old edited records have no original | Graceful fallback text; no data is invented or migrated. |

## 7. Out of scope

- Hard-blocking prices (only warning plus confirm, plus the existing ceiling).
- A public step-by-step price history per record.
- CSV or spreadsheet paste/upload for the bulk table (a likely next step once the table exists; the endpoint already accepts the shape it would need).
- Per-crop custom thresholds set by the Platform Admin (one global band for now).
- Price alerts to farmers, and the mobile PWA (it does not use market prices).

## 8. Decisions needed from you

| # | Question | Recommendation |
|---|---|---|
| D1 | Outlier band: more than 3 times or under one third of the median? | Yes, 3x and 1/3. Easy to change later because they are two constants. |
| D2 | Evidence window and minimum: last 30 days, at least 3 records, same region? | Yes. If a region has fewer, no warning (no fallback to the national median). |
| D3 | Warn and allow "Save anyway", or block? | Warn and allow; record that it was confirmed. |
| D4 | Public edit history: original price and edit count only (no editor, no intermediate steps)? | Yes. |
| D5 | Bulk save: per-row results (valid rows saved) or all-or-nothing? | Per-row results. |
| D6 | Bulk duplicate protection (same crop, unit, date and market needs a confirm)? | Yes. |
| D7 | Include "Start from my last survey" and the local draft now? | Yes. They are the features that actually save time; the table alone mostly saves clicks. |
| D8 | Cap of 50 rows per request? | Yes (a market survey is 10 to 30). |

## 9. Implementation notes

Built as planned (all three features) with these details and deviations:

- **Outlier.** Constants are at the top of `service/price_quality.go`. The record being edited is excluded from its own reference. A record dated more than 30 days ago is not judged (back-filling). Confirmed outliers are stored as `outlierConfirmed` and noted in the audit entry. The public reference value is cached for 2 minutes and cleared on every price write.
- **Edit history.** `originalPrice`, `originalUnit` and `editCount` are stored on the first edit; the edit count is bumped with an atomic `$inc` in the same update. Records edited before this existed show only "last edited on <date>". The web shows the sentence inline under the price (staff list and the public price card), not in a tooltip.
- **Bulk entry.** `POST /api/market-prices/bulk` (staff, 10 per minute, up to 50 rows). Deviation from the plan: a row that needs a confirmation has status `confirm` with `reasons` (`outlier`, `duplicate`, or both) instead of separate `outlier`/`duplicate` statuses, so a row that is both is confirmed in one step. A row with a crop but no price is a template line and is skipped, not an error. The shared `buildPrice` function is used by single entry and every bulk row.
- **Tests.** `service/price_quality_test.go` (median, outlier rules, evidence rules, edit path, reference, edit history, bulk entry, bulk authorization), `handler/price_handler_test.go` (409 body), router RBAC for `/bulk` and `/reference`. Mutation checks on every rule were run; two mutations first failed to compile and were redone as valid mutations.
- **Not done (as planned).** CSV paste/upload, per-crop thresholds, farmer price alerts, a public step-by-step history.
