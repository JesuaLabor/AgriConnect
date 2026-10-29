# Next features: implementation plan (items 8 to 15)

Status: **partly implemented (uncommitted)**: #14, #12, #15, #8 and #11 (without the revenue tile and the job-health tile) are built; **#9 billing, #10 tenant export, the shared jobs endpoint and #13 are not**, waiting for your decisions. See section 16.

Numbering follows your list: **#8** price alerts, **#9** billing and plans, **#10** tenant data export, **#11** Platform Admin dashboard, **#12** audit export and retention, **#13** shared rate limiting, **#14** `packages/api-client`, **#15** end-to-end browser tests.

## 1. Summary and recommended order

| Order | Item | Size | Why here |
|---|---|---|---|
| 1 | **#14** decide `packages/api-client` (recommend: delete) | S | Removes a stale 720-line package before more API changes land. |
| 2 | **#12** audit export + retention fix | S | Small, high value for "official reviews", and it builds the CSV helper that #10 reuses. |
| 3 | **#15** Playwright end-to-end tests | M | Built early so every later feature ships with an e2e test and the tenant-isolation rules are guarded. |
| 4 | **Jobs endpoint** (new, shared) | S | Needed by trial emails (#9); the free Render plan sleeps, so an in-process timer is not reliable (see 2.2). |
| 5 | **#8** price alerts | M | Event-driven (no scheduler), reuses the notification system and the outlier flag from the price-quality work. |
| 6 | **#11** Platform Admin dashboard | M | Needs `last_login_at` (small change) and, for revenue tiles, billing (#9), so the revenue tiles come last. |
| 7 | **#9** billing and plans | L | Biggest and the one with business decisions in it (prices, tax, payment method). |
| 8 | **#10** tenant data export | M | After billing so `invoices.csv` is included; reuses the CSV and zip helpers. |
| - | **#13** shared rate limiting | deferred | Fine on one instance (see section 11). |

Each item ships as its own commit(s), with tests, and none depends on a later item except where stated.

## 2. What exists today (verified in the code)

| Area | Today |
|---|---|
| Notifications | `models/notification.go`, `NotificationService` / `NotificationRepository` (`CreateNotification`, `CreateMany`), bell in web and mobile. Types: `order_status`, `payment_status`, `produce_inquiry`, `community_reply`, `system`. |
| Tenants | `models/tenant.go`: `Status` (trial, active, suspended, cancelled), `Plan` (free text), `SeatLimit`, `TrialEndsAt`, `EffectiveStatus` (an ended trial counts as suspended), contact. No prices, invoices, reminders or billing contact logic. |
| Email | `EmailService` (Brevo): invite and password-reset only. `Configured()` is false without `BREVO_API_KEY`; callers then show the link in the UI. |
| Audit | Insert-only `audit_logs`, `List` with filters, cursor paging, tenant scoping. TTL index from `AUDIT_RETENTION_DAYS`; the code notes that changing the value later conflicts with the existing index and is silently ignored. No export. |
| Dashboard | Platform Admin sees a role-based dashboard page with generic text; no platform metrics. `LGUDashboardPage` is per jurisdiction. Users have no `last_login_at`. |
| Rate limit | `middleware/ratelimit.go`: in-memory fixed window per IP, per process (documented shortcut). |
| api-client | `packages/api-client` (720 lines) is imported by neither `web` nor `mobile`, and is already stale (still `cropName`-based prices, no tenants or crops). Web and mobile have diverged on purpose (web: response cache; mobile: in-memory token, timeout, offline Dexie). |
| Tests | Go tests (Mongo-backed in CI), no browser tests; `scripts/check-emoji.mjs` in CI. |
| Hosting | `render.yaml`: free web service (sleeps when idle), MongoDB Atlas. |

### 2.1 Cross-cutting rules for every item

- Authorization with `authorize(actor, record.TenantID, perm)`; tenant from the stored actor, never from the request.
- Every privileged action gets an `AuditService.Log` call and a test (`CLAUDE.md` convention).
- Mongo-backed tests, no SKIP, mutation checks on the authorization and money/limit rules, a live scenario against a throwaway database, screenshots (light, dark, phone) for UI.
- No emoji in UI chrome (`<Icon/>`); crop emoji stay data.

### 2.2 Shared piece: the jobs endpoint (needed by #9, optional for #8 housekeeping)

Time-based work (trial-ending emails, overdue reminders, invoice generation) needs something to run daily. The Render free service sleeps after idle time, so a `time.Ticker` inside the API would simply not run. Plan:

- `POST /api/internal/jobs/run` protected by a `JOBS_SECRET` header (constant-time comparison; 404 when the secret is unset so the route does not exist by default), rate limited.
- Every job is **idempotent** (it records what it already did, for example `reminders_sent` on the tenant), so running it twice, late or from two callers is harmless. This also makes it safe when the API later runs on more than one instance.
- Trigger: a scheduled **GitHub Actions** workflow (`.github/workflows/jobs.yml`, daily cron, calls the API URL with the secret from GitHub secrets). A Render cron job is the alternative (paid). Risk: GitHub pauses scheduled workflows in repos with no activity for 60 days; the Platform Admin dashboard shows "jobs last ran at ..." so a silent stop is visible.
- A `job_runs` record (name, started, finished, counts, error) feeds that dashboard tile.

## 3. #14 Decide `packages/api-client`

**Recommendation: delete it.**

Why: nothing imports it, it is already wrong against the current API, and the two apps differ on purpose (token storage, caching, timeouts, offline). Adopting it means porting both apps to a package that must then carry every difference as an option, which is a large change for little gain at 1,000 lines of API code per app. "Three edits per API change" is better solved by tests that fail on drift (#15) than by a shared package.

Alternative (if you want sharing): a **types-only** package (`@agriconnect/types`) imported by both apps; no runtime code, so no behavioural differences to reconcile. Not recommended now: web and mobile types already differ slightly (for example mobile has no tenant types), and the type duplication has not caused a bug yet.

Work: delete `packages/api-client`, remove the line from `CLAUDE.md` ("currently unused ... undecided") and the skill, check CI and `.gitignore` for references. `grep` first to be sure nothing references it (build scripts, Docker contexts).

Tests/checks: web and mobile `tsc` and builds unchanged; CI green.

## 4. #12 Audit export and retention

### 4.1 Export

`GET /api/audit-logs/export` returns a CSV download. Same authorization and same visibility rules as the list (it must call the same filter builder; the existing `List` filter code is extracted into one function used by both, so the two can never disagree about who sees what).

| Rule | Value |
|---|---|
| Who | Anyone who may read the audit trail today: Platform Admin, and tenant staff with `audit.view` (their own tenant only). |
| Required params | `from` and `to` (YYYY-MM-DD, Philippine time like the list). Optional: `action`, `actorId`, `role`, `outcome`, `q`, and (Platform Admin) `tenantId`. |
| Limits | Date range at most 366 days; at most **50,000 rows** per export (response ends with a clear "truncated" row and the UI asks to narrow the range). Rate limit 5 per minute. |
| Format | UTF-8 with BOM (opens correctly in Excel), CRLF, one header row. Columns: `timestamp` (Philippine time, ISO 8601), `actor`, `role`, `position`, `action` (label) and `action_key`, `outcome`, `target_type`, `target`, `tenant`, `municipality`, `changes` (`field: before -> after; ...`), `note`, `ip`, `request_id`. |
| Safety | **CSV injection**: any cell starting with `=`, `+`, `-`, `@`, tab or CR is prefixed with `'`, because names, notes and targets are user-controlled text opened in Excel by officials. |
| Streaming | Read the cursor in pages and write rows as they come; never hold the range in memory. |
| Audited | The export itself is logged: action `audit.export`, note with the filters and the row count (written after the rows are produced, outcome `success`; a refused attempt is logged as `denied`). |
| Filename | `audit-<municipality-or-platform>-<from>-<to>.csv`. |

Web: an **Export CSV** button on `AuditTrailPage` that uses the current filters and date range (disabled until both dates are set), plus the row cap message.

### 4.2 Retention

- Fix the known shortcut: apply a changed `AUDIT_RETENTION_DAYS` with `collMod` on the existing TTL index (create it if missing, remove it when set to 0), so changing the value takes effect at the next start instead of being ignored.
- Show "Entries are kept for N days" (or "kept indefinitely") on the audit page, from a small `retentionDays` field in the list response.
- Note in the docs: retention is **platform-wide** (one value); per-tenant retention is out of scope.

### 4.3 Tests

Authorization (staff without `audit.view` refused and audited; tenant isolation: tenant A's export never contains tenant B rows, mutation-checked), range and cap rules, CSV format (BOM, quoting, injection prefixing for each trigger character, multi-line notes), the export is audited, `collMod` retention changes (Mongo-backed), router RBAC for the new route.

## 5. #15 End-to-end browser tests (Playwright)

### 5.1 Setup

- New top-level `e2e/` package (own `package.json`, `@playwright/test`, Chromium only).
- CI job `e2e`: Mongo service container, build the backend binary, start it with a fresh `DB_NAME`, a seeded Platform Admin (`SEED_ADMIN_*`) and a test `JWT_SECRET`; build the web app with `VITE_API_URL` pointing at it and serve it with `vite preview`; run the tests. Browsers are installed with `npx playwright install --with-deps chromium` (about a minute; cached by version).
- Locally the same via `npm run e2e` (a script starts the stack on free ports), able to use the installed Chrome (`channel: 'chrome'`) so no download is needed.
- **Rate limits**: the auth routes allow 20 requests a minute per IP. Tests therefore sign in through the API once per role in a setup step and reuse the token through Playwright `storageState`; only one or two tests drive the login form. (No test-only switch is added to production code.)
- Each run uses its own database and unique emails, so runs do not collide and the job needs no cleanup.

### 5.2 Scenarios (about 8 tests, targeted at rules that must never regress)

1. **Login**: wrong password shows an error; the right one lands on the dashboard; a farmer cannot open `/platform/tenants` (redirect).
2. **Onboarding**: Platform Admin creates a municipality with an admin; the admin accepts the invite link and sets a password; the admin invites staff with the "price encoder" preset.
3. **Tenant isolation (the important one)**: staff of municipality A records a price and a crop request; staff of B cannot see A's request, cannot edit or delete A's price (API returns 403 and the UI shows no buttons), and B's audit page shows none of A's events.
4. **Record a price**: pick a crop, enter a price, see it in the list; an outlier price shows the warning and "Save anyway".
5. **Bulk entry**: "Start from my last survey", fill prices, save, see saved rows; rerun shows the duplicate confirmation.
6. **Crop request**: staff requests a crop; Platform Admin approves it with a correction; the staff member can price it.
7. **Edit history**: edit a price twice and see the "was ₱X ... edited 2 times" line on the public price page.
8. **Audit export** (after #12): export downloads a CSV containing the event and not other tenants' events. Later additions follow the same pattern: price alert fires (#8), invoice flow (#9).

### 5.3 Maintenance rules

- Tests use role/label selectors (the app already has labels and `aria` attributes), not CSS classes, so styling changes do not break them.
- Flake control: no fixed sleeps; web-first assertions; one retry in CI; traces and screenshots kept as CI artifacts on failure.
- Run on every push and pull request; target under 4 minutes. If it grows past that, split smoke tests (every push) from the full set (pull requests to `main`).

## 6. #8 Price alerts

### 6.1 Behaviour

A farmer (or buyer or supplier) **follows a crop** in their region and gets an in-app notification when the regional price moves by at least the chosen percentage.

- **What counts as "the price"**: the median of the visible price records of that crop, unit and region on the most recent day that has records (a single record could be a typo; the median of the day is steadier). Records flagged `outlierConfirmed` are **ignored** (the outlier check from the price-quality work already marks them as unusual).
- **Baseline**: when someone follows a crop the baseline is the current price (or set at the first data if none yet). After each alert the baseline resets to the new price, so alerts are about movement since the last alert, not since the beginning.
- **Trigger**: `|current - baseline| / baseline >= threshold`. Direction can be "any", "up" or "down".
- **Cooldown**: at most one alert per follow per 24 hours, so a flapping price does not spam.
- **Thresholds**: presets of 5, 10, 20 and 30 percent (default 10). Free numbers are not offered, which keeps the UI and the tests small.
- **Region and unit**: one follow is crop + unit + region (default: the user's region and the crop's default unit). Prices are stored per region, so "your municipality" is not available yet (future: municipality-level).
- **Limits**: at most 20 follows per user.
- **Message**: "Tomato price up 18%: ₱45.00 to ₱53.10 per kg in Region X" with a link to `/market-prices` for that crop (new type `price_alert`; the bell shows a trend icon).

### 6.2 When it runs (no scheduler)

Evaluation is **event-driven**: after a price is created, edited or bulk-saved, the service starts a detached goroutine for each affected crop/unit/region (de-duplicated within one bulk save) that loads the matching follows (indexed by `crop_id, region, unit`), compares and notifies. It never blocks or fails the price request (errors are logged). Hidden or deleted records do not retract alerts that were already sent.

Concurrency: the baseline update is a conditional `findOneAndUpdate` (only if the baseline and last-alert time are still what was read), so two simultaneous price saves, or two API instances, cannot send the same alert twice.

Cap: at most 5,000 followers are notified per event (the rest are logged); notifications are written with `CreateMany`.

### 6.3 Data and API

| Piece | Design |
|---|---|
| Collection `price_watches` | `user_id`, `crop_id`, `unit`, `region`, `threshold_pct`, `direction`, `baseline_price` (nil until known), `baseline_at`, `last_alert_at`, `created_at`. Unique index `(user_id, crop_id, unit, region)`; index `(crop_id, region, unit)` for the evaluator. |
| Endpoints (all authenticated, role farmer/buyer/supplier) | `GET /api/price-watches` (mine), `POST /api/price-watches` (follow; validates crop is active, unit allowed, threshold preset, limit), `PUT /api/price-watches/{id}` (threshold/direction), `DELETE /api/price-watches/{id}`. Only the owner may touch a watch (404 for others). |
| Model | `models/price_watch.go`; `NotifTypePriceAlert`. |
| Service | `PriceAlertService` (watch CRUD + `OnPricesRecorded`), called from `PriceService` after create, update and bulk. |
| Account rules | Suspended or deleted users stop receiving (the evaluator skips non-approved users). |

### 6.4 Web and mobile

- **Web** (`MarketPriceMonitoringPage`): a **Follow** bell button on the selected crop; a small dialog for threshold and direction; "Your alerts" card listing follows with edit and unfollow; the bell icon on the notification list for the new type.
- **Mobile PWA**: farmers live in the mobile app, but it has **no market price screen today**. Recommended: add a small read-only **Market prices** screen (crop chips, latest price and region, follow bell). Without it, farmers can only follow from the web (decision D6). The mobile notification bell already shows new notification types.

### 6.5 Tests

Median-of-day, outlier-flag exclusion, baseline set on first data, up/down/any directions, boundary at exactly the threshold, cooldown, baseline reset after an alert, unit and region isolation, 20-follow limit, owner-only access, suspended user skipped, no alert for a record from another region, concurrent evaluation sends one alert (race test with goroutines), bulk save evaluates each crop once. Mutation checks on the threshold comparison, the cooldown and the outlier exclusion. E2E (#15): farmer follows, staff records a big move, farmer sees the notification.

## 7. #11 Platform Admin dashboard

### 7.1 What it shows (answers "is anyone using this?")

| Tile / table | Source |
|---|---|
| **Tenants**: total, by effective status; trials ending in 7 days; tenants whose admin has not accepted the invite | `tenants`, users (`must_set_password`) |
| **Seats**: used vs limit per tenant, tenants at their limit | users, `seat_limit` |
| **People**: staff active in the last 30 days, members by role, new registrations in the last 30 days | users + new `last_login_at` |
| **Prices recorded per day**, last 30 days (bar chart) and per tenant for the last 7 days | `market_prices.created_at`, grouped by Philippine day |
| **Adoption table**: per tenant, last activity (latest price or audit event), prices last 7 days, staff active, with "quiet for 14+ days" highlighted | aggregation |
| **Queues**: pending crop requests, pending account approvals, unmatched price names | existing counters |
| **Health**: when the daily job last ran (and its counts) | `job_runs` (see 2.2) |
| **Revenue** (after #9): monthly recurring revenue, outstanding and overdue invoices | `invoices` |

### 7.2 Design

- `last_login_at` on users, set at login (and invite acceptance); no backfill (shown as "no data" for older accounts; "active" counts begin from release).
- `GET /api/platform/overview` (Platform Admin only), aggregation pipelines (no per-row loops), index on `market_prices.created_at`; result cached 60 seconds in the existing cache. A `?tenantId=` drill-down is out of scope for v1.
- Web: a "Platform overview" section at the top of the Platform Admin's dashboard and a link in the sidebar; simple SVG bar chart component (one chart; colours from the existing palette; readable in dark mode; values also available as a table for screen readers).

### 7.3 Tests

Counts against seeded data (several tenants, statuses, dates in two time zones' day boundaries), Philippine day bucketing, authorization (only Platform Admin; router RBAC), cache behaviour, empty-database case, `last_login_at` set on login and invite acceptance.

## 8. #9 Billing and plans

This is the largest item and contains business decisions. Recommended scope is a **manual-invoice billing system** with automatic reminders, because local governments mostly pay against invoices (transfer, check or procurement paperwork), not by card. Online payment is a later phase.

### 8.1 Concepts

- **Plan catalog** (`plans` collection, managed by the Platform Admin): code, name, price per month and per year in centavos (integers, never floats), seat limit, description, active flag. Tenants point at a plan by code; today's free-text `Plan` and `SeatLimit` migrate to it (seat limit stays editable per tenant as an override).
- **Subscription fields on the tenant**: `plan_code`, `billing_cycle` (monthly or annual), `current_period_end`, `payment_terms_days` (default 30), `billing_email` (falls back to the tenant contact email), `reminders_sent` (what was already emailed).
- **Invoices** (`invoices` collection): sequential number `INV-2026-0001` from an atomic counter, tenant, plan, period, line items, subtotal, tax line (optional, see D4), total, currency PHP, status (`draft`, `issued`, `paid`, `void`), `issued_at`, `due_at`, `paid_at`, payment (method, reference, note, recorded by). **Never deleted**: a wrong invoice is voided and replaced. Amounts are fixed at issue time (editing the plan later does not change old invoices).
- **Lifecycle**: trial → (invoice issued before trial ends) → paid → `active` with `current_period_end` extended; unpaid past due → `overdue` flag and reminders; suspension stays a Platform Admin decision in v1 (D5).

### 8.2 Roles and screens

| Who | Can do |
|---|---|
| **Platform Admin** | Manage plans; assign a plan to a tenant; create, issue, mark paid (with method and reference) and void invoices; see all invoices and the revenue tiles (#11). |
| **Municipal/City Admin** (not staff) | See their plan, seats, trial/renewal dates and invoices; open a printable invoice (print-to-PDF page, no PDF library); see payment instructions text the Platform Admin configures. Cannot change anything. |
| Staff, members | No access (403). |

Web pages: `/platform/billing` (plans tab, invoices tab, per tenant billing panel inside the tenant detail dialog) and `/billing` (tenant admin). The printable invoice page uses print CSS and shows the seller details, which come from configuration (D4 asks for them).

### 8.3 Emails and notifications

Using the existing Brevo service (new templates) and an in-app notification to the tenant's admins (works without Brevo; the email adds reach):

| Event | When | To |
|---|---|---|
| Trial ending | 7, 3 and 1 days before `trial_ends_at` | tenant admin and billing email |
| Trial ended | the day it ends (the tenant is already treated as suspended by `EffectiveStatus`) | same + Platform Admin |
| Invoice issued | on issue | billing email, tenant admin |
| Payment received | on mark-paid | same |
| Invoice overdue | 1 and 7 days after the due date | same + Platform Admin |

A reminder is sent at most once per kind (recorded in `reminders_sent`, written with a conditional update so a double run does not duplicate). The daily job (2.2) evaluates all of them.

### 8.4 Audit and security

New audit actions: `plan.create/update`, `tenant.plan_assign`, `invoice.create/issue/pay/void`, `billing.reminder` (system events). Invoice and payment fields are visible only to the Platform Admin and that tenant's admin (tenant isolation test). Money arithmetic uses integer centavos with tests for rounding and tax. `invoice.pay` requires a method and a reference or note, and cannot be applied twice (atomic status change from `issued`). Void keeps the original and records who and why.

### 8.5 Phases inside #9

1. Plans, tenant subscription fields and migration of the free-text plan, audit, tests.
2. Invoices (create, issue, pay, void), sequence counter, tenant and platform pages, printable invoice, tests.
3. Emails and in-app reminders through the jobs endpoint, `reminders_sent`, tests with a fake clock.
4. Revenue tiles in the dashboard (#11) and the e2e invoice scenario (#15).
5. **Later, only if wanted**: online payment (PayMongo or Xendit for card, GCash, Maya, bank) with webhook signature checks; the invoice model already has the fields it needs.

### 8.6 Business and legal points I cannot decide for you

- **Prices and plan limits** (D3).
- **Tax**: whether VAT applies and how it is shown (D4). An invoice from this system is a billing statement, **not** a BIR-registered official receipt; check requirements with your accountant before charging municipalities.
- **Government procurement**: LGUs often need a billing statement, a contract or purchase order, and an official receipt after payment. The model leaves room for a "PO / reference number" field; the receipt itself is outside this system.

### 8.7 Tests

Plan CRUD authorization, invoice numbering under concurrency (no duplicates, no gaps beyond voids), state machine (each illegal transition refused), double-pay refused, money rounding, tenant isolation of invoices, reminder idempotency (job run twice), trial reminders at the 7/3/1-day marks with a fake clock, overdue detection, tenant admin read-only, staff refused. Mutation checks on the state machine, the isolation rule and the idempotency key.

## 9. #10 Tenant data export

### 9.1 What it is

A municipality can download **its own data** as a zip of CSV files (plus a readme), for backup, for audits, and for leaving the service.

| File | Contents |
|---|---|
| `members.csv` | farmers, buyers, suppliers of the tenant: name, email, phone, role, status, barangay, joined, last login. **Not** included: password hashes, tokens, and each person's GCash, Maya and bank payout details. |
| `staff.csv` | admins and staff: name, email, position, role, permissions, status, last login. |
| `prices.csv` | the tenant's price records, including hidden ones with `deleted`, reason and date; original price and edit count. |
| `programs.csv`, `applications.csv` | programs and applications of the tenant. (Uploaded beneficiary PDFs are not in v1; they are large and already downloadable per program.) |
| `audit.csv` | the tenant's audit trail (same format as #12). |
| `invoices.csv` | after #9. |
| `README.txt` | what each file contains, the column meanings, export time, tenant, who exported. |

### 9.2 Rules

- **Who**: the Municipal/City Admin for their own tenant (`GET /api/tenant/export`), and the Platform Admin for any tenant (`GET /api/platform/tenants/{id}/export`) for offboarding. Staff cannot, even with other permissions (a new `data.export` permission exists but only the admin holds it by default and presets never include it).
- **Suspended or cancelled tenants**: their staff are blocked by the account gate today, so self-service export stops with suspension. Recommendation: the Platform Admin exports on request for 30 days after cancellation (D8), and an in-app notice tells the tenant admin that.
- **Streaming**: the zip is written to the response while rows are read from cursors (`archive/zip` and `encoding/csv` from the standard library); nothing is held in memory. Cap of 500,000 rows per file with a note in the readme if reached.
- **Rate limit**: 3 per hour per IP.
- **Personal data**: the export is personal data about the tenant's members, so it is audited (`tenant.export`, with row counts per file), served with `Cache-Control: no-store`, and the web UI warns that the file must be stored securely (Data Privacy Act of 2012). Which party is the data controller for members is a legal question for you (D8 notes it).
- CSV injection protection and BOM as in #12.

### 9.3 Web

An **Export my data** section on the tenant admin's Team/Billing area with the warning text and a single button; the Platform Admin has the same action in the tenant detail dialog.

### 9.4 Tests

Tenant isolation (a mutation check that removes the tenant filter must fail), what is excluded (no password, no payout fields, asserted by scanning the zip for field names and sample values), staff and members refused (403, audited), Platform Admin can export any tenant, suspended tenant's admin refused with a clear message, zip structure, CSV escaping, row caps, the export is audited with counts, streaming test with many rows (memory stays flat).

## 10. File and API overview

| Area | New or changed |
|---|---|
| Backend models | `price_watch.go`, `plan.go`, `invoice.go`, `job.go`; changes to `tenant.go`, `user.go` (`LastLoginAt`), `audit.go` (new actions), `notification.go` (`price_alert`), `permissions.go` (`data.export`). |
| Backend repositories | `price_watch_repository.go`, `plan_repository.go`, `invoice_repository.go`, `counter_repository.go`, `job_repository.go`; audit repository (`collMod`, streaming find). |
| Backend services | `price_alert_service.go`, `billing_service.go`, `export_service.go`, `overview_service.go`, `jobs_service.go`; changes to `audit_service.go` (shared filter), `price_service.go` (alert hook), `auth_service.go` (last login), `email_service.go` (templates). |
| Backend handlers/router | `price_watch_handler.go`, `billing_handler.go`, `export_handler.go`, `overview_handler.go`, `jobs_handler.go`; routes listed in each section. |
| Web | `PriceWatch` UI on the price page; `PlatformOverview` dashboard section; `BillingPage`, `PlatformBillingPage`, printable invoice; export buttons; audit export button. |
| Mobile | optional read-only market prices screen with follow (D6). |
| Repo/CI | delete `packages/api-client`; `e2e/` package and CI job; `.github/workflows/jobs.yml`; `render.yaml` and `backend/.env.example` get `JOBS_SECRET` and the seller details for invoices. |
| Docs | `CLAUDE.md`, project skill, implementation notes appended to this file. |

## 11. #13 Shared rate limiting: deferred

Nothing in this plan requires it and one instance is correct today. What changes when you scale to two instances: the limiter counts per process, so the effective limit doubles per extra instance and the "5 per minute" caps above become softer. Upgrade path when needed: a Mongo TTL counter collection (no new infrastructure, a few milliseconds per request) or Redis. The new designs are already multi-instance safe where it matters (idempotent jobs, conditional updates for alerts and reminders, atomic invoice numbering). Trigger to revisit: a second instance, or login abuse seen in the audit trail (`auth.login_failed`).

## 12. Build order and checks

| Phase | Work | Check |
|---|---|---|
| 1 | #14 delete package; #12 audit export and `collMod` retention | Go tests (no SKIP), web build, screenshots |
| 2 | #15 e2e harness and scenarios 1 to 8 | e2e green locally and in CI |
| 3 | Jobs endpoint, `job_runs` | tests, secret handling |
| 4 | #8 alerts (backend, web, optional mobile screen) | tests incl. race test, e2e addition, screenshots |
| 5 | #11 dashboard (without revenue) | tests, screenshots |
| 6 | #9 billing in the four phases of 8.5 | tests incl. fake-clock reminders, e2e addition |
| 7 | #11 revenue tiles, #10 tenant export | tests, e2e addition |
| 8 | Docs, live end-to-end scenario against a throwaway database, implementation notes | all green; servers stopped and database dropped |

Every phase is reviewable and committable on its own (you decide when to commit).

## 13. Risks and mitigations

| Risk | Mitigation |
|---|---|
| Alert spam or false alerts from a typo price | median of the day, outlier-flagged records ignored, cooldown, presets only, per-user cap |
| Scheduled job silently stops (GitHub pauses idle schedules, Render sleeps) | idempotent jobs, "last ran" tile, secret-protected manual trigger |
| Billing mistakes (wrong amounts, double payment, duplicate invoice numbers) | integer centavos, atomic counter, state machine with conditional updates, void instead of delete |
| Legal or tax mistakes in invoices | labelled billing statement, tax and seller details configured by you, accountant review before first invoice (D4) |
| Personal data leaving the system in exports | admin-only, audited, rate limited, excludes credentials and payout details, no-store header, security warning, signed off on the controller question (D8) |
| CSV opened in Excel runs a formula | injection prefixing on every cell, tested per trigger character |
| E2E tests flaky or slow | role/label selectors, no sleeps, one CI retry, traces as artifacts, size budget |
| Dashboard queries slow with growth | aggregation pipelines with indexes, 60-second cache, no per-row loops |
| Scope growth in billing | v1 is manual invoicing; online payments only after you decide |

## 14. Out of scope for this plan

- Online payment gateway (phase 5 of #9), recurring card billing, proration, credit notes.
- Email or push notifications for price alerts (in-app only), municipality-level alert regions.
- Per-tenant audit retention; signed or hashed export manifests.
- Exporting uploaded PDFs and images in the tenant export.
- Shared rate limiting (#13), a shared types package, mobile offline caching of prices.

## 15. Decisions needed from you

| # | Question | Recommendation |
|---|---|---|
| D1 | #14: delete `packages/api-client`, adopt it, or replace it with a types-only package? | Delete. |
| D2 | Billing v1: manual invoices plus automatic reminders, online payment later? | Yes. |
| D3 | What are the plans and prices (names, monthly and annual price in pesos, seat limits)? | You provide them; I will not invent prices. I can seed a placeholder "Standard" plan so the screens can be reviewed. |
| D4 | Tax and invoice details: is VAT shown, what are the seller name, address and TIN to print, what is the payment instruction text? | Prices tax-inclusive with no tax line, labelled "Billing statement" until your accountant confirms; seller details from environment configuration. |
| D5 | Overdue invoices: only reminders and a visible flag, or automatic suspension after a grace period? | Reminders and flag only in v1; the Platform Admin suspends manually. |
| D6 | Add a read-only Market prices screen with "follow" to the mobile app? | Yes, small; otherwise farmers must use the web to follow crops. |
| D7 | Alerts: presets 5/10/20/30 %, region level, in-app only, 24-hour cooldown, ignoring outlier-flagged records? | Yes. |
| D8 | Tenant export: admin-only, Platform Admin on behalf for cancelled tenants for 30 days, exclude passwords and payout details, who is the data controller? | Yes to the first three; the last is a legal question for you (and your counsel) before launch. |
| D9 | Audit export: required date range up to 366 days, 50,000 rows, IP address included? | Yes. |
| D10 | Dashboard: "active staff" means signed in within 30 days (counted from the release date because older logins were not stored)? | Yes. |
| D11 | E2E in CI on every push (Chromium, about 8 scenarios, under 4 minutes)? | Yes. |
| D12 | Jobs trigger: scheduled GitHub Actions workflow (free) or a Render cron job (paid)? | GitHub Actions; revisit if the schedule proves unreliable. |
| D13 | #13 stays deferred until a second instance? | Yes. |

## 16. Implementation notes (what was built, and how it differs)

Built: #14, #12, #15, #8 and #11. Not built (waiting for decisions): #9 billing (D2 to D5), #10 tenant export (D8), the jobs endpoint (only billing needs it, so the dashboard's "jobs last ran" tile and the revenue tile are also skipped), and #13 (deferred as planned).

- **#14**: `packages/api-client` deleted; `CLAUDE.md` and the project skill updated. The mobile app had a related bug that this uncovered: its price calls went to `/api/prices`, which does not exist, so the home screen always showed a hard-coded placeholder rate. `listPrices` now reads `/api/market-prices` (latest price per crop), and an unused `createPriceRecord` call to the same missing route was removed.
- **#12**: `GET /api/audit-logs/export` as planned. Deviations: one `action` column (the key, for example `price.update`) instead of a label plus a key, because labels live in the web app; the truncation marker is a normal-width row (`action = TRUNCATED`) so strict CSV readers accept the file; the response headers `X-Export-Rows` and `X-Export-Truncated` tell the web app before the download starts. `List` and the export share one filter builder (`filterConds`). The retention index now follows `AUDIT_RETENTION_DAYS` (created, changed with `collMod`, or dropped for 0); the list response carries `retentionDays` and the page says how long entries are kept.
- **#15**: `e2e/` (Playwright, Chromium or installed Chrome) with `run-stack.mjs` that builds and starts a throwaway API and web build; CI job `e2e`. Ten spec files, 16 tests: login and route guards, accepting an invite, tenant isolation (API and browser), recording a price with the outlier confirmation, bulk entry with the duplicate confirmation, crop request and approval, edit history on the public page, audit export, price alerts, the platform overview. Rows use `data-testid` (`price-row`, `catalog-row`) where there is no accessible role to select by. The onboarding test creates tenants through the API in global setup and drives the invite page in the browser; creating a municipality through the form is not covered (it needs the location pickers).
- **#8**: as planned, plus: unfollow and change are owner-only (404 for anyone else); a follow with no baseline starts from the first data without alerting; alerts skip people who are no longer approved and are not lost for them (the baseline only moves when an alert is claimed). The web price page has a "Price alerts" card for members; the mobile PWA has a Market prices screen with follow, reachable from the home screen. Notification type `price_alert`. Deviation: the notification link is `/market-prices?crop=<id>`, which the price page now reads.
- **#11**: tiles, per-day chart (Philippine days, last 30), adoption table with "quiet for 14+ days" (usable tenants only), queues. `last_login_at` is set at sign-in and invite acceptance (not on failed logins and not touching `updated_at`). Cached 60 seconds. The chart has a "Show the numbers" table.
- **Tests**: `audit_export_test.go`, `price_alert_test.go`, `overview_test.go`, handler and router RBAC additions, mutation checks on the authorization, tenant-isolation, threshold, cooldown, outlier-exclusion, conditional-claim, Philippine-time and seat-limit rules (a mutation that removed the per-user filter from a repository method exposed an unused method, which was deleted).
