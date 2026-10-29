# Next steps: implementation plan

Status: **built and verified, uncommitted** (decisions D2, D3 and D4 taken, see section 8; notes in section 12). Written 2026-10-29, after the PSGC work (phases 1 to 4) was committed on `develop`.

**What this build covers:** the migration dry-run script (step 0), the jobs endpoint, billing phases A to D, tenant data export and the documentation. **What it deliberately does not cover:** step 1 (licence check) and step 4 (Cloudflare setting) are yours to do; step 2 (PSGC phases 5 and 6) waits for the production dry-run report, which only you can produce; step 8 (shared rate limiting) waits for its trigger, a second API instance.

This plan sequences everything that is left: making the PSGC work safe to ship, then the open items from `NEXT_FEATURES_PLAN.md` (jobs endpoint, billing #9, tenant export #10, shared rate limiting #13). **Billing is detailed in section 6** and uses **placeholder prices and a free Pilot plan**, so you can see the breakdown of what a municipality or city would pay and change every number later without a deploy. The earlier billing design (`NEXT_FEATURES_PLAN.md` section 8: invoices, state machine, reminders, audit) still stands; this plan adds the plan catalog, the price breakdown and the pilot on top of it and does not repeat the rest.

## 1. Order of work

| # | Step | Size | Why here |
|---|---|---|---|
| 0 | Migration dry run on a copy of production data | S | The only step that can hurt real data. Everything else waits for its report. |
| 1 | PSGC data provenance (licence check or rebuild from the PSA file) | S | Legal risk, mostly a decision, not code. |
| 2 | PSGC phases 5 and 6 (names to codes, delete the static list) | M | Only after step 0 is clean. |
| 3 | Visual pass on the new screens | S | Tests cannot see layout problems. |
| 4 | Cloudflare preview builds | XS | A setting, not code. |
| 5 | Jobs endpoint | S | Billing reminders and the trial/pilot emails need a daily trigger. |
| 6 | Billing: plans, pilot, quote, invoices, reminders | L | Four phases, section 6. |
| 7 | Tenant data export (#10) | M | After billing so `invoices.csv` is included. |
| 8 | Shared rate limiting (#13) | S | Only when a second API instance exists. |

Steps 0 to 4 can start today and do not depend on each other except 2 after 0. Steps 5 to 7 are one chain. Step 8 is a trigger, not a date.

## 2. PSGC: make it safe to ship (steps 0 to 4)

### 2.1 Step 0: migration dry run

Goal: see what `MigratePlaces` would do to real data before it runs in production, and fix the dataset or aliases if it guesses wrong or leaves too much unmatched.

1. Dump production: `mongodump --uri "$PROD_URI" --db agriconnect --out dump/` (read-only; the dump is personal data, so it stays on your machine, is never committed and is deleted afterwards).
2. Restore into a **throwaway local database** with a different name: `mongorestore --nsFrom 'agriconnect.*' --nsTo 'agriconnect_dryrun.*' dump/`. Never point the API at production for this.
3. Start the API against `agriconnect_dryrun` (`MONGO_URI`, `DB_NAME` from env) and read the `PlaceMigrationReport` log line. It lists, per collection, matched, already coded, unmatched and conflicts.
4. Open `/platform/places` (Unmatched places) on that instance. For each unmatched name decide: add a province alias or a name rule in `psgc/match.go` (with a test using the real spelling), or leave it for the Platform Admin to settle by hand.
5. Check the three known side effects: (a) provinces now in the Negros Island Region change region; (b) highly urbanized and Metro Manila cities lose their province text; (c) tenants that collide on one municipality code (the report calls them conflicts). Decide per tenant before deploy.
6. Run the migration a second time on the same copy; the report must show zero changes (idempotency on real data).
7. Drop `agriconnect_dryrun` and delete `dump/`.

Exit criteria: unmatched share is small and understood, no conflict left unexplained, second run changes nothing. Record the numbers in `PSGC_LOCATIONS_PLAN.md` section 11.

Deliverable: `scripts/places-dryrun.sh` (dump, restore, run, print the report, clean up) so the same check can be repeated after every PSGC release.

### 2.2 Step 1: data provenance

The embedded dataset comes from a community MIT package derived from the PSA masterlist (the PSA site refused our download). Two ways out, pick one:

- **Confirm the PSA's reuse terms** for the PSGC publication and keep the current file, noting the source in `psgc.json.gz` meta (already there) and in `README.md`; or
- **Rebuild it from the official file**: download the PSGC publication from psa.gov.ph in a browser, convert to the flat JSON the importer expects, run `go run ./cmd/psgcimport -in <file> -version <release> -source "PSA PSGC <release>"`. The importer prints a diff against the embedded release; review it (renamed or new places) and commit the new file.

Either way, add a quarterly reminder to run the importer (the PSA updates about every quarter). No code change beyond the data file.

### 2.3 Step 2: phases 5 and 6 (after step 0 is clean)

**Phase 5: names to codes.**
- Replace the case-insensitive name regexes with code equality where a code exists: price list and latest price (`region_code`), analytics, admin filters, program targeting (`municipality_code`), tenant lookup by place (`municipality_code` first, name key as the fallback for rows without a code).
- Price outlier reference and price alerts group by `region_code` instead of the region string.
- The tenant's unique key becomes the municipality code (the partial unique index already exists); the name key stays until no row lacks a code, then is dropped in a later release.
- Filters in the web apps send codes, show names.
- Tests: each switched query has a case where the names differ in spelling but the code matches (the old behaviour would have split them), and a cross-tenant denial test where it touches governed data.

**Phase 6: delete the static list.**
- `web/src/data/philippineLocations.ts` goes; `usePlaceLists` falls back to the cached last API answer (the localStorage cache keyed by dataset version already exists) instead of the static file.
- Run `scripts/check-emoji.mjs`, web `tsc` and build to prove nothing imports it.
- Offline behaviour test (Playwright with the network blocked after one load).

Both phases ship as separate commits so each can be reverted alone. Between them, the name columns stay (display and audit snapshots), so nothing is lost if a phase has to be rolled back.

### 2.4 Steps 3 and 4

- **Visual pass:** screenshots in light, dark and phone width of the location selector (open, searching, a city with districts, a city with no province), `/platform/places`, and the mobile picker. Fix spacing and truncation of long names ("City of General Santos", long barangay names). Add Playwright screenshot checks only if something regresses twice.
- **Cloudflare:** in the project settings turn off "Builds for Preview branches" (or restrict to `main`), so `develop` pushes stop failing the check. No code.

## 3. Jobs endpoint (step 5)

Unchanged from `NEXT_FEATURES_PLAN.md` section 2.2; restated as a work list.

- `POST /api/internal/jobs/run`, header `X-Jobs-Secret` compared in constant time against `JOBS_SECRET`; **404 when the secret is unset**, so the route does not exist by default; rate limited (5 per minute).
- A small `Job` interface (`Name()`, `Run(ctx, now) (Result, error)`), a registry in `service/jobs.go`, and a `job_runs` collection (name, started, finished, counts, error) feeding a "jobs last ran" tile on the Platform overview.
- Every job is idempotent (it records what it already did) and takes `now` as a parameter so tests use a fake clock.
- Trigger: `.github/workflows/jobs.yml`, daily cron plus manual dispatch, calls the API with the secret from GitHub secrets. Risk: GitHub pauses schedules in repos with no activity for 60 days; the overview tile makes a silent stop visible (amber after 36 hours).
- Tests: wrong or missing secret refused (404 when unset), job run twice does the work once, failure of one job does not stop the others and is recorded.

## 4. Billing: model (step 6)

### 4.1 Principles

- **Prices are data, not code.** The Platform Admin edits plans on a page; the seed values below are placeholders. Changing a price never needs a deploy and never changes an invoice that was already issued (amounts are frozen at issue time).
- **Integer centavos everywhere.** Never floats. Display `₱5,000.00` from `500000`.
- **The breakdown is a single function** (`service/billing_quote.go`: `Quote(plan, cycle, seats, overrides, now) Breakdown`) used by the quote preview, the invoice builder and the tests. The screen, the invoice and the revenue tile cannot disagree because they all call it.
- Manual invoices first (section 8 of `NEXT_FEATURES_PLAN.md`); online payment stays a later option.

### 4.2 Plan catalog (placeholder values)

All amounts are **dummy placeholders** to be replaced once you decide your pricing (decision D3). Currency PHP.

| Code | Name | For | Monthly | Annual (10 months charged) | Seats included | Each extra seat / month | Notes |
|---|---|---|---|---|---|---|---|
| `pilot` | **Pilot (free)** | any | ₱0 | ₱0 | unlimited | not billed | Free, no end date, no cap, Platform Admin assigns and stops it; see 4.4 |
| `starter` | Starter | municipality | ₱2,500 | ₱25,000 | 3 | ₱300 | Small municipalities |
| `standard` | Standard | municipality | ₱5,000 | ₱50,000 | 5 | ₱300 | Default for a municipality |
| `city` | City | city | ₱12,000 | ₱120,000 | 15 | ₱400 | Cities |
| `legacy` | Legacy | any | ₱0 | ₱0 | unlimited | 0 | Tenants created by the first multi-tenant migration; hidden from new assignments |

Plan fields (`plans` collection): `code` (unique), `name`, `description`, `applies_to` (`any`, `municipality`, `city`), `monthly_centavos`, `annual_centavos` (explicit, so a discount is whatever you type; the seed uses 10x monthly), `seats_included` (0 = unlimited), `extra_seat_monthly_centavos`, `pilot` (bool), `active`, `sort`, `created_at`, `updated_at`. A plan in use is deactivated, never deleted.

### 4.3 The price breakdown

For a tenant on a plan, cycle and seat count:

| Line | Formula |
|---|---|
| Base subscription | plan price for the cycle (`monthly` or `annual`) |
| Extra staff seats | `max(0, seats - seats_included) x extra_seat_monthly` for monthly; `x 10` months for annual (same two-months-free rule as the base; the multiplier is a plan field `annual_months`, seed 10) |
| Negotiated adjustment (optional) | per tenant `price_override_centavos` replaces the base, or `discount_percent` (0 to 100); shown as its own line with a required note |
| Subtotal | sum of the lines |
| Tax | per configuration (D4): either "prices include tax" (no line) or `vat_percent` shown as a line |
| **Total** | subtotal + tax |

Worked example, **placeholder prices**, a municipality on Standard with 8 staff seats (5 included):

| | Monthly | Annual |
|---|---|---|
| Base subscription | ₱5,000.00 | ₱50,000.00 |
| Extra seats: 3 x ₱300 | ₱900.00 | ₱9,000.00 (3 x ₱300 x 10) |
| Subtotal | ₱5,900.00 | ₱59,000.00 |
| Tax (if VAT 12% were added) | ₱708.00 | ₱7,080.00 |
| Total with 12% VAT shown | ₱6,608.00 | ₱66,080.00 |
| Total with tax included (default) | ₱5,900.00 | ₱59,000.00 |

That is the table the Platform Admin sees when opening **Preview quote** for a tenant, and the one the Municipal/City Admin sees on their `/billing` page for their own tenant, so the cost is known before an invoice exists. Seat counts come from the tenant's real staff count (`staffSeats` in `tenant_service.go`) unless the Platform Admin types another number for the quote.

### 4.4 The free Pilot plan

Purpose: let a municipality use the platform at no cost while you test, and show them what they would pay afterwards. **Decision D2: no limits** (no fixed length, no cap on how many pilots, no seat limit), and a pilot can be **stopped or cancelled at any time**.

- **Assignment**: Platform Admin only (a municipality cannot pick it; it is hidden from any tenant-facing plan list).
- **Status**: assigning the pilot makes the tenant `active` and **clears `trial_ends_at`** in one audited update. A pilot must not stay a `trial`, because `EffectiveStatus` suspends a trial 30 days after creation, which would lock the pilot's staff out. A test moves the clock 31 days and checks the pilot is still usable.
- **Seats**: unlimited (`seat_limit` 0) while on the pilot. The tenant's hard seat cap is independent of the plan from then on (extra seats are billed, not blocked); the Platform Admin can still set a cap by hand.
- **No invoices** are generated for a plan with `pilot: true`; issuing one is refused.
- **Stop or cancel anytime**: the existing status control (`PUT /api/platform/tenants/{id}/status`, `suspended` or `cancelled`) is the mechanism; no new one is added. The tenant page shows "Stop pilot" and "Cancel" buttons for a pilot that call it. A stopped pilot's staff are blocked, its members are not, and it can be reactivated.
- **Visible as a pilot**: a "Pilot" badge in the tenant list and detail. The tenant admin's `/billing` page says "You are on a free pilot" and, when the Platform Admin chose an intended plan (`intended_plan_code`), "After the pilot, the Standard plan would cost ₱X per month", from the quote in 4.3.
- **No pilot reminders**: with no end date there is nothing to remind about.
- **Converting to paid**: one action for the Platform Admin, "Convert pilot": choose plan and cycle, `current_period_end` is set, and the first invoice is created as a draft. Audited (`tenant.pilot_convert`).
- **Negotiated prices**: a per-tenant `discount_percent` with a note covers a founding-municipality price without new code.

### 4.5 Data model changes

| Where | Change |
|---|---|
| `plans` (new) | fields in 4.2; unique index on `code` |
| `tenants` | add `plan_code`, `billing_cycle` (`monthly` or `annual`), `current_period_end`, `payment_terms_days` (default 30), `billing_email`, `price_override_centavos`, `discount_percent`, `discount_note`, `intended_plan_code`, `reminders_sent` (map of kind to time). The free-text `plan` stays as a read-only label filled from the plan name, then is dropped later. |
| `invoices` (new) | as in `NEXT_FEATURES_PLAN.md` 8.1, with `lines` (the breakdown rows: code, description, quantity, unit centavos, amount centavos), `subtotal`, `tax_percent`, `tax`, `total`, `po_number` (optional), `status` (`draft`, `issued`, `paid`, `void`), payment fields, `void_reason` |
| `counters` (new) | atomic `invoice` sequence per year for `INV-2026-0001` |
| Startup `SeedPlans` | inserts the placeholder plans of 4.2 **only if the `plans` collection is empty**; never overwrites an edit |
| Startup `MigrateTenantPlans` | idempotent: tenants with plan `legacy` get `plan_code=legacy`; others keep the label, `plan_code` empty until a Platform Admin assigns one (never guesses) |

### 4.6 API

| Route | Who | What |
|---|---|---|
| `GET /api/platform/plans`, `POST`, `PUT /{code}` | Platform Admin | catalog; deactivate instead of delete |
| `GET /api/platform/tenants/{id}/quote?plan=&cycle=&seats=` | Platform Admin | breakdown without creating anything |
| `PUT /api/platform/tenants/{id}/subscription` | Platform Admin | assign plan and cycle, overrides, intended plan, billing email, terms; audited with before and after |
| `POST /api/platform/tenants/{id}/convert-pilot` | Platform Admin | 4.4 |
| `GET/POST /api/platform/invoices`, `POST /{id}/issue`, `/pay`, `/void` | Platform Admin | lifecycle from `NEXT_FEATURES_PLAN.md` 8.1; `pay` needs method and reference, not repeatable |
| `GET /api/billing` | tenant admin of that tenant | plan, seats, dates, the quote for their own tenant, their invoices |
| `GET /api/billing/invoices/{id}` | tenant admin | one invoice (printable page) |

Staff and members get 403. Authorization is `authorize(actor, record.TenantID, perm)`, tenant from the stored actor; each new route has a cross-tenant denial test and an audit `Log` call (`plan.create/update`, `tenant.plan_assign`, `tenant.pilot_convert`, `invoice.create/issue/pay/void`, `billing.reminder`).

### 4.7 Web

- `/platform/billing`: tabs **Plans** (table with inline edit of every number, an "Active" toggle, a "Placeholder prices" banner until you confirm D3), **Invoices**, **Revenue** (monthly recurring revenue and overdue amounts, which fills the dashboard tiles that were skipped).
- Tenant detail dialog: **Subscription** panel (plan, cycle, seats used, overrides, intended plan, **Preview quote**, **Convert pilot**).
- `/billing` for the tenant admin: read-only plan, pilot countdown, quote, invoices, printable invoice (print CSS, no PDF library), payment instructions text from configuration.
- Icons through `<Icon>` only; add names to both icon maps if needed.

## 5. Billing: phases and tests (step 6)

| Phase | Content | Tests |
|---|---|---|
| A | `plans`, seed placeholders, tenant subscription fields, `Quote`, plan CRUD, subscription assignment, pilot rules and convert, migration, audit | `Quote` table tests (every row of 4.3, rounding, annual multiplier, override, discount, tax on and off, unlimited seats, zero price); plan authorization; pilot only by Platform Admin; assigning the pilot clears the trial clock (still usable 31 days later); stopping a pilot blocks staff, not members; convert keeps the tenant active; seed does not overwrite edits; migration idempotent |
| B | `invoices`, counter, issue, pay, void, tenant `/billing`, printable invoice | numbering under concurrency (no duplicates), state machine (each illegal transition refused), double pay refused, amounts frozen after a plan edit, tenant isolation, tenant admin read-only, staff refused |
| C | Reminders through the jobs endpoint (trial ending 7/3/1 days, invoice issued, paid, overdue 1 and 7 days), in-app notifications, Brevo emails | fake clock at each mark, idempotency (job run twice sends once, conditional update on `reminders_sent`), pilots never produce invoices or reminders |
| D | Revenue tiles in the overview, Platform billing pages, e2e scenario | e2e: assign Pilot, see the quote, convert, issue, mark paid, tenant admin sees the invoice and another tenant cannot |

Mutation-check the quote function, the state machine, the isolation rule and the reminder idempotency key before calling a phase done.

## 6. Tenant data export (step 7)

As specified in `NEXT_FEATURES_PLAN.md` section 9, with one addition from billing: `invoices.csv` and `subscription.csv` (plan, cycle, dates) are included. Summary of the work: `GET /api/tenant/export` (tenant admin) and `GET /api/platform/tenants/{id}/export` (Platform Admin, offboarding, allowed for 30 days after cancellation), a zip of CSV files (users, programs, applications metadata, prices, audit, invoices) reusing the existing BOM and formula-injection-safe CSV helper, a `README.txt` inside, a new `data.export` permission held only by the admin, the export itself audited (`tenant.export`), row and size caps, rate limit 2 per hour. Tests: isolation (A's export never contains B), staff refused, audited, formula safety.

## 7. Shared rate limiting (step 8)

Today `middleware/ratelimit.go` is in memory and per process (documented shortcut). With two or more API instances the limits multiply and a login brute force gets N times the allowance.

- **Trigger:** do this the day before running a second instance (`render.yaml` instance count above 1, or a move to a platform that scales out). Not before.
- **Recommended:** a Mongo-backed fixed window for the **auth and invite routes only** (`rate_limits` collection, `_id = route|ip|window`, `$inc` upsert, TTL index on `expires_at`), keeping the in-memory limiter for everything else. No new infrastructure. Cost: one small write per auth request, acceptable at the auth rate (20 per minute per IP).
- **Alternative:** Redis, only if you add it for another reason.
- **Also fix with it:** the client IP comes from `RemoteAddr`/RealIP, which is spoofable without a trusted proxy; configure the proxy header explicitly (`TRUSTED_PROXY_HEADER`, default unset) so the limiter keys on the real client.
- **Tests:** two limiter instances over one Mongo share a budget; window expiry; fails open or closed on a Mongo error (decide: closed for auth routes, with an audit-free log line).

## 8. Decisions needed from you

| # | Decision | My default if you do not choose |
|---|---|---|
| D1 | PSGC provenance: confirm the PSA reuse terms and keep the file, or rebuild from the official PSA download? | Confirm and keep; rebuild on the next PSA release |
| D2 | Pilot limits | **Decided: no limits** (no end date, no cap, unlimited seats); stoppable or cancellable at any time |
| D3 | Real prices and seat rules | **Decided: the placeholder prices of 4.2 stay for now**; the Platform Admin edits them on the Plans tab. Issuing invoices stays blocked while `BILLING_PRICES_CONFIRMED` is not `true`; drafts and quotes always work |
| D4 | Tax and seller details | **Decided: no tax line** (`tax_percent` 0; the platform is not VAT or BIR registered yet). Every document is titled "Billing statement" and says it is not an official receipt or BIR invoice. Seller name, address, TIN and payment instructions come from env vars (`SELLER_NAME`, `SELLER_ADDRESS`, `SELLER_TIN`, `PAYMENT_INSTRUCTIONS`); the TIN line is omitted while empty. When you register, set `BILLING_VAT_PERCENT` and the TIN, no code change |
| D1 | PSGC provenance | Yours to do; default: confirm and keep |
| D5 | Overdue invoices | Reminders and a flag only; the Platform Admin suspends by hand |
| D6 | Plan per tenant type | As in 4.2 |
| D7 | Tenant export window after cancellation | 30 days |
| D8 | Production dry run | You run `scripts/places-dryrun.sh` and give me the report |

Note on D3: the "no invoice while prices are placeholders" guard is deliberate; it prevents a placeholder amount from ever reaching a municipality by mistake.

## 9. Risks

| Risk | Mitigation |
|---|---|
| Migration mismatches real place names | dry run (2.1), never-guess matcher, Platform Admin Unmatched page, second-run idempotency check |
| Placeholder price sent to a real municipality | D3 guard (`BILLING_PRICES_CONFIRMED`), banner, pilots never produce invoices |
| Money rounding or tax errors | integer centavos, one `Quote` function, table tests, accountant review (D4) before the first real invoice |
| Pilot stays free forever | accepted by D2; visible Pilot badge, the intended-plan quote, and the Platform Admin can stop it any time |
| Jobs silently stop (GitHub pauses idle schedules) | "jobs last ran" tile, amber after 36 hours |
| Plan edited after invoices exist | invoice lines are frozen at issue time; a test proves it |
| Two API instances before shared limiter | step 8 trigger written into `render.yaml` comments |

## 10. Out of scope

Online payment (PayMongo, Xendit, GCash, Maya), automatic suspension, proration on mid-period plan changes, multi-currency, official receipts, and usage-based metering. Each can be added later on the same plan and invoice model.

## 11. Files this plan will touch (for orientation)

Backend: `models/plan.go`, `models/invoice.go`, `models/tenant.go`, `repository/plan_repository.go`, `repository/invoice_repository.go`, `service/billing_quote.go`, `service/billing_service.go`, `service/jobs.go`, `service/tenant_export.go`, `handler/billing_handler.go`, `handler/jobs_handler.go`, `router/router.go`, `cmd/api/main.go` (seed and migration), `middleware/ratelimit.go`. Web: `pages/PlatformBillingPage.tsx`, `pages/BillingPage.tsx`, `pages/PlatformTenantsPage.tsx`, `api/billing.ts`, `types/billing.ts`. Scripts and CI: `scripts/places-dryrun.sh`, `.github/workflows/jobs.yml`. Docs: `CLAUDE.md` bullets for billing, jobs and export; `e2e/tests/12-billing.spec.ts`.

## 12. Implementation notes (what was built, and how it differs)

Built: `scripts/places-dryrun.sh` (tested with stubbed dump tools; the real `mongodump`/`mongorestore` are not installed on the dev machine, so the dump and restore steps themselves are untested), the jobs endpoint with `.github/workflows/jobs.yml`, billing phases A to D (plans, quote, subscription, pilot, invoices, reminders, revenue tiles, web pages, e2e), tenant data export, docs.

Differences from the plan:
- **Pilot (D2)**: no end date, no cap, unlimited seats; assigning it makes the tenant `active` and clears the trial clock. No pilot reminders. `PILOT_MAX_TENANTS` was dropped.
- **D3/D4**: placeholder prices stay; no tax line (`BILLING_VAT_PERCENT=0`); issuing is blocked while `BILLING_PRICES_CONFIRMED` is not `true`; the document is titled "Billing statement" and says it is not an official receipt or BIR invoice. The e2e stack sets `BILLING_PRICES_CONFIRMED=true` and a jobs secret.
- Invoice numbers are taken at issue (drafts have none). Two callers racing to issue the same draft may burn one number (documented shortcut); a repeated issue takes none.
- Seat limit is independent of the plan (extra seats are billed, not blocked); only the pilot sets it to 0.
- The tenant's free-text `plan` is now a read-only label once a plan code is assigned.
- Creating a tenant with a plan is two calls from the web (create, then assign), because the pilot must clear the trial the create call starts.
- Audit entries of billing actions carry the tenant ID, so a staff member with `audit.view` sees that an invoice was issued or paid (number and total), not the invoice itself.

Not done: step 1 (licence check) and step 4 (Cloudflare setting) are yours; step 2 (PSGC phases 5 and 6) waits for the dry-run report; step 8 (shared rate limiting) waits for a second API instance; the mobile app has no billing (out of scope).

Verification: Go suite with Mongo (no skips), Playwright 30 tests, 21 deliberate breakages of the billing/export guards each caught by a test, web `tsc`/lint/build, emoji check, screenshots in light, dark and phone width.
