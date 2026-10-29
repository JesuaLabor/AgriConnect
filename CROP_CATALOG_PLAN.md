# Crop catalog and price governance: implementation plan

Status: **implemented (uncommitted)**. See "Implementation notes" at the end for how the build differs from this plan.

## 1. The idea and the decisions already made

**Idea.** The Platform Admin owns the list of crops the platform trades (the **crop catalog**). Only a municipality's or city's own team may **add and edit prices**. Municipalities cannot invent crops; they pick from the catalog or **request** a new one.

| # | Decision | Answer |
|---|---|---|
| D1 | May staff edit and delete prices, with an audit trail? | Yes |
| D2 | Build the "request a crop" flow now? | Yes |
| D3 | May staff type a crop that is not in the catalog? | No: they must pick from it |

The follow-up decisions (D4 to D9) were also answered; see section 13.

## 2. What exists today (verified in the code)

- **No crop catalog on the server.** The crop list is a hardcoded array of 12 presets in `web/src/pages/ManageMarketPricesPage.tsx` (another in `MarketPriceMonitoringPage.tsx`), and staff may also type any crop name. A typo such as "Tomatto" silently starts a separate price history.
- **Prices** (`market_prices`): `crop_name` (free text), `category`, `unit`, `price`, `region`, `market_location`, `recorded_at`, `source`, `recorded_by`, `tenant_id`. Region is forced to the recorder's region.
- **Who may write prices:** a tenant's team with the `prices.record` permission (`POST /api/market-prices`). The Platform Admin cannot record prices, although its menu shows "Manage Price Benchmarks" (the page has no working record button for it).
- **No edit or delete exists** for prices at all, only create and read.
- **Reads are public** (`GET /api/market-prices`, `/latest`); price benchmarks are platform-wide content. Results are cached for 2 minutes and the cache is cleared on write.
- `GET /latest` builds a regex from the crop name without escaping it (a small existing weakness; fixed as part of Phase 1).
- Farmers' produce listings also use a free-text crop name. That stays as it is (out of scope, see section 12).

## 3. Target rules

| Action | Platform Admin | Municipal/City Admin | LGU staff with `prices.record` | Others |
|---|---|---|---|---|
| Read crops and prices | yes | yes | yes | yes (public) |
| Create, edit, retire/reactivate a crop | **yes** | no | no | no |
| Request a new crop | n/a | yes | yes | no |
| Approve or reject a crop request | **yes** | no | no | no |
| Create a price | **no** | yes | yes | no |
| Edit or delete a price | no (may only **hide** a record, D5) | yes (own tenant) | yes (own tenant) | no |

- Prices are always filed under the recorder's tenant; tenant scope comes from the stored profile, never from the request (same rule as the rest of the SaaS model).
- Every crop and price change is audited with before and after values.

## 4. Data model

### 4.1 `crops`
```
_id, name (canonical English), key (normalized, unique), localNames [] (Filipino/Cebuano/etc.),
category (fixed list, D8), defaultUnit, units [] (allowed units, includes defaultUnit),
emoji (optional, single glyph for crop cards), active bool,
createdBy, createdAt, updatedAt, retiredAt (nullable)
```
- **Normalized key** = lower-cased, accents and extra spaces removed. A unique index on `key`, plus a check at write time that neither `name` nor any local name collides with another crop's name or local names, so "Kamatis" cannot become a second tomato.
- **Crops are never deleted**, only retired. A retired crop stays on old price records and in history, disappears from the picker, and cannot receive new prices.
- Fixed category list (server-side enum): grains and cereals, vegetables, fruits, root crops, livestock and poultry, fish, spices, other. Labels are shared with the existing price-page categories.

### 4.2 `crop_requests`
```
_id, tenantId, requestedBy, name, suggestedCategory, suggestedUnit, notes,
status: pending|approved|rejected, decidedBy, decidedAt, decisionNote, cropId (set when approved),
createdAt
```
- One pending request per (tenant, normalized name). A request for a crop that already exists is refused with a message that links to the existing crop.

### 4.3 `market_prices` additions
`crop_id`, `edited` (bool), `last_edited_by`, `last_edited_at`, `deleted_at`, `deleted_by`. `crop_name`, `category`, `unit` stay as snapshots of the catalog at record time, so old records keep reading correctly. Indexes on `(crop_id, region, recorded_at)` and `(tenant_id, recorded_at)`.

## 5. API

### Catalog (Platform Admin writes, everyone reads)
| Route | Who | Purpose |
|---|---|---|
| `GET /api/crops` | public | active crops (supports `category`, `q`); cached 5 min |
| `GET /api/crops?includeInactive=true` | Platform Admin | full list incl. retired, with price-record counts |
| `POST /api/crops`, `PUT /api/crops/{id}` | Platform Admin | create / edit |
| `PUT /api/crops/{id}/retire`, `/reactivate` | Platform Admin | retire or bring back |

### Requests
| Route | Who | Purpose |
|---|---|---|
| `POST /api/crop-requests` | team with `prices.record` | request a crop (rate limited) |
| `GET /api/crop-requests` | team: own tenant's; Platform Admin: all (`?status=`) | list |
| `PUT /api/crop-requests/{id}/approve` | Platform Admin | create the crop (admin may correct name, category, units first) or link to an existing duplicate; requester is notified |
| `PUT /api/crop-requests/{id}/reject` | Platform Admin | `{note}` required; requester is notified |

### Prices
| Route | Who | Change |
|---|---|---|
| `POST /api/market-prices` | team with `prices.record` | body now takes `cropId` (required); `cropName` is ignored; the unit must be one of the crop's allowed units |
| `PUT /api/market-prices/{id}` | own tenant's team with `prices.record` | edit price, unit, market location, date, source (not the crop: delete and re-record instead) |
| `DELETE /api/market-prices/{id}` | same (and Platform Admin, see D5) | soft delete with a reason |
| `GET /api/market-prices`, `/latest` | public | accept `cropId` (preferred) or `cropName` (legacy); deleted records are excluded; public JSON includes `edited: true` |

## 6. Business rules and validation
- **Crop:** name 2 to 80 characters; up to 10 local names of at most 60 characters; no control characters; emoji optional (a single non-alphanumeric glyph); units from a sane list (kg, sack, bag, ton, piece, bundle, dozen, liter, crate) with the default included.
- **Price:** greater than zero and below a sanity ceiling; recorded date not in the future (one day of slack) and not older than one year; crop must be active.
- **No edit window (D4):** LGU staff and the Municipal/City Admin may edit or delete their own tenant's records at any time. Accountability comes from the audit trail (who changed what, from which value, when) and from the public "edited" marker on the record.
- **Renaming a crop** updates the stored `crop_name` of its price records (one `UpdateMany`), so charts stay consistent. Changing the allowed units never rewrites old records.
- **Retiring a crop** with active price records is allowed; it just stops new prices.
- The unescaped regex in `GetLatestPrice` and the history filter is replaced by an exact, escaped match.

## 7. Audit trail
New actions (insert-only trail, tenant-aware like the rest):
`crop.create`, `crop.update`, `crop.retire`, `crop.reactivate` (platform-level, tenant empty, Platform Admin sees them), `crop.request`, `crop.request_approve`, `crop.request_reject` (filed under the requesting tenant, so that tenant sees its own requests), `price.update`, `price.delete` (before/after in `changes`, plus the reason in `note`). Labels and filters are added to the audit page.

## 8. Notifications
In-app notification to the requester (and the tenant admin) when a request is approved or rejected, with the decision note. A pending-request count appears on the Platform Admin's sidebar item.

## 9. Migration of existing data (startup, idempotent)
1. **Seed the catalog** from the existing hardcoded presets (about 12 crops with their units and categories), so day one is not an empty picker.
2. **Link existing price records:** for each distinct `crop_name` without a `crop_id`, normalize it (including names such as "Yellow Corn (Mais)", split into name and local name) and match it to the catalog. Matches get `crop_id` and the canonical snapshot.
3. **Report, do not guess:** unmatched names are listed (with record counts) in the log and on a Platform Admin "Unmatched names" view where they can be assigned to a crop or turned into a new one (audited). Until then those records stay readable by name.
4. Legacy price records with no tenant stay as they are and can only be hidden by the Platform Admin (D5), never edited.

## 10. User interface (web)

**Platform Admin: new page "Crop catalog" (`/platform/crops`)**
- Tabs: **Catalog** (table of crops with category, units, status, price-record count; add/edit dialog; retire/reactivate), **Requests** (pending list with approve-with-edits and reject-with-note), **Unmatched names** (assign to a crop).
- The existing "Manage Price Benchmarks" page becomes a read-only overview for the Platform Admin (filter by municipality), with no record controls.

**Staff: "Record Market Prices" page**
- The free-text crop field and hardcoded presets are replaced by a **searchable crop picker** showing the name, local names and category; unit options come from the crop.
- "**Can't find your crop? Request it**" opens a small dialog (name, category, unit, notes); a "My requests" list shows pending, approved and rejected requests.
- Each record in the municipality's list gets **Edit** and **Delete** (a confirmation with a required reason).
- The Platform Admin's read-only overview has a **Hide** action (reason required) for clearly wrong or abusive records.
- An "edited" badge on records that were changed.

**Public market prices page:** crop and category filters come from the catalog instead of fixed lists.

**Mobile PWA:** read-only price displays are unaffected. No mobile changes in this plan.

All new dialogs use the shared Modal and FormField components, icons come from `<Icon/>` (no emoji in UI chrome; a crop's own emoji is allowed on crop cards).

## 11. Phases and verification

| Phase | Scope | Exit criteria |
|---|---|---|
| 1 | Crop model, repository, service, handlers, seed, normalization and duplicate rules; price create takes `cropId`; regex fix; Platform Admin write limits | tests for who may write the catalog, duplicates (case, accents, local names), retire blocks new prices, platform admin cannot record |
| 2 | Price edit and soft delete, tenant scoping, audit before/after, `edited` flag, Platform Admin hide-only moderation, cache invalidation | tests: cross-tenant denied, platform admin can hide but not create or edit, deleted records vanish from lists and `/latest`, audit entries correct |
| 3 | Crop requests, approve/reject, notifications, rate limit | tests: dedupe, approve with edits, link to existing, reject needs a note, tenant isolation of requests |
| 4 | Migration of existing prices, unmatched report and assignment | tests: matching incl. "(Mais)" style names, idempotent second run, unmatched reported not guessed |
| 5 | Web UI (platform catalog page, picker, request dialog, edit/delete, public filters) | `tsc`, lint at the recorded baseline, build, emoji guard, screenshots in light, dark and phone width |
| 6 | Docs (`CLAUDE.md`, skill), plan implementation notes | docs match behaviour |

**Per-phase checks:** `go build`, `go vet`, Mongo-backed tests with no skipped tests, mutation checks on the authorization rules, and a live scenario against a running API (catalog admin, two municipalities, request round trip, edit/delete, migration on a database with old data).

## 12. Out of scope
- Farmers' produce listings keep free-text crop names (a later step can offer the catalog as suggestions and use it to normalize the supply side).
- Price alerts, forecasts, per-market (not per-region) benchmarks, and bulk price import.
- Per-tenant private crops (everything in the catalog is platform-wide).

## 13. Decisions (final)

- **D4. Edit window: none.** LGU staff and the Municipal/City Admin may edit or delete their tenant's prices at any time; the audit trail records every change (before and after values, who, when) and the public record shows "edited".
- **D5. Moderation: yes.** The Platform Admin may **hide** (soft-delete, with a required reason) a clearly wrong or abusive price record, audited like any delete, but never create or edit one.
- **D6. Crop emoji: yes.** Optional emoji per crop in the catalog, used on crop cards.
- **D7. Request limits: accepted.** One pending request per municipality and name, and at most 10 requests per day per municipality.
- **D8. Categories: accepted.** A fixed category list on the server (grains and cereals, vegetables, fruits, root crops, livestock and poultry, fish, spices, other), changed only by a developer.
- **D9. Unmatched legacy names: accepted.** The Platform Admin assigns them by hand from the "Unmatched names" view; no crops are created automatically, and the records stay readable by name until assigned.

## 14. Risks and mitigations

| Risk | Mitigation |
|---|---|
| Existing free-text records do not match the catalog | seed from the presets, match with normalization, report the rest, keep name-based reads until assigned |
| Rewritten history through edits | no time limit by decision, so: audit before/after on every change, `edited` marker on the public record, and Platform Admin hide-only moderation |
| Duplicate crops through spelling or local names | normalized key plus a collision check across names and local names |
| Renaming a crop leaves stale names | rename updates stored names in one query; the id is the real link |
| Public read endpoint load | catalog is small and cached; price cache cleared on every write |
| A municipality blocked by a missing crop | request flow with in-app decision notice |
| Scope creep into produce listings | explicitly out of scope; revisit after this ships |

## 15. Implementation notes

Built as planned (phases 1 to 6) with these details and deviations:

- **Seed.** `MigrateCropCatalog` seeds 12 crops (the old presets, with local names, categories, units kg/sack/ton and emoji) and links legacy price names by normalized key (`Yellow Corn (Mais)` matches on the whole name, `Yellow Corn` or `Mais`). A name that matches no crop, or more than one, stays unlinked and shows in the Platform Admin's "Unmatched names" tab. It is idempotent and runs at startup, after the tenant migration.
- **Dates.** A price's recorded date is stored as midnight UTC (a missing date means today, UTC); it may not be in the future (one day of slack) or over a year old. The web shows it with `formatDay` (UTC) so every viewer sees the same calendar day.
- **Limits.** Price ceiling 1,000,000 per unit; crop names 2 to 80 characters, at most 10 local names; delete/decline reasons 2 to 300 characters.
- **Denied attempts.** Refused edit/delete attempts by staff are audited as `denied` under the record's own tenant, so a municipality sees when someone outside tried to change its prices. The Platform Admin's refused edit is audited the same way.
- **Approval.** The request is validated first, then claimed atomically (only one decision wins), then the crop is created; if creation fails the claim is released so the request stays pending. Requester and the municipality's admins are notified.
- **Tests.** `service/crop_test.go` (authorization, duplicates, retirement, rename, edit/delete/hide with audit and cache checks, tenantless legacy records, regex escaping, requests, daily limit, concurrent decisions, migration), `models/crop_test.go`, router RBAC test; mutation checks on the authorization and validation rules were run and all caught.
- **Not done (as planned).** Farmers' produce listings still use free-text crop names; the mobile PWA does not use market prices.
