# Next phase plan: pre-production hardening and product depth

Status: **proposed, for review. Nothing here is built yet.**

## 1. Context

- AgriConnect has no real data and is not in production. That makes some work cheap right now (no data to migrate, no users to break) and lets us postpone launch work (production migration dry run, backups, monitoring, billing prices, VAT, privacy and legal review, load test).
- This plan covers six workstreams, in the order I recommend:

| # | Workstream | Why now |
|---|---|---|
| 0 | Quick wins: formatting, lint, faster Go tests | Speeds up everything after it |
| 1 | PSGC finish (phases 5 and 6 of `PSGC_LOCATIONS_PLAN.md`) | Cheapest while there is no old data |
| 2 | Demo / seed dataset | Needed for demos and manual testing; replaces real data |
| 3 | Mobile PWA parity for the community | Farmers will mostly use a phone |
| 4 | AgriBot step 2: actions that write after a Confirm click | Biggest remaining AI feature; needs design first |
| 5 | Accessibility checks | Not covered by the current e2e suite |

- Working rules for every workstream (from `CLAUDE.md` and our habits): commit by feature and never push; `go build ./... && go vet ./... && go test ./...` with `TEST_MONGO_URI` set and no SKIP lines; web `tsc`, lint, build, `check-emoji`, `check-close-buttons`; the Playwright suite green; mutation checks for any new security guard; a cross-tenant denial test for anything governed; docs (`CLAUDE.md`, project skill) updated with each feature.

## 2. Workstream 0: quick wins

### 0.1 Faster Go tests
**Facts measured today.** The service package has 172 tests; each builds its own throwaway database and all its repositories (index creation included). The same suite took 79 s on one run and 190 to 212 s on others, so part of the time is machine load, not the tests. The slowest single tests are 7 to 9 s (`TestProgramAudit`, `TestEditHistory`, `TestListNotifications`, `TestRemoveDeletesTheKey`).

**Plan.**
1. Profile first: log the time spent in the fixture constructors (`newAuditEnv`, `newProfEnv`, `testdb.New`) against the test body. Decide from numbers, not guesses.
2. Run tests in parallel. Every test has its own database, so isolation already holds. Call `t.Parallel()` inside `testdb.New` (it is the first thing each Mongo test does). Tests that use process-wide state (`t.Setenv`, package-level variables, a fake clock set globally) are found by running the suite several times with `-count=3 -race` and fixed or excluded one by one.
3. Cheaper fixtures: create indexes only for the collections a test uses where that is safe; reuse one `mongo.Client` per package instead of one per test (`testdb` connects each time today).
4. Investigate the four 7 to 9 s tests individually (likely sleeps or timeouts).

**Done when:** the suite runs in at most about a third of the current time on a quiet machine, three consecutive full runs pass, and no test relies on ordering.
**Risk:** parallel flakiness from hidden shared state. Mitigation: step 2 above, and the old serial behaviour can be restored with one flag (`-parallel 1`).

### 0.2 Formatting and lint
- `gofmt -w` on the 15 pre-existing unformatted Go files as **one formatting-only commit** (no logic changes, easy to review and skip in blame).
- Web lint has 26 warnings (missing hook dependencies, fast-refresh exports). Fix those that are real bugs (stale closures), annotate the rest with a reason, and add `npm run lint` with zero warnings to CI once reached. I will not rewrite the very large pages (`ProduceTransactionsPage` 3,659 lines, `SupplyOrdersPage` 2,468, and so on) in this plan.

## 3. Workstream 1: PSGC finish

Remaining from `PSGC_LOCATIONS_PLAN.md`: phase 5 (queries and the tenant key use codes) and phase 6 (delete the static list). Both were deferred "until the migration is clean on production data". With no production data that condition is moot.

### Current state (verified)
- Tenants already have a unique index on `municipality_code`; name-key uniqueness also remains.
- Name matching remains in `analytics_repository` (municipality and region regexes), `program_repository` (municipality regex, plus the "All Municipalities" and empty cases), `price_repository` (region regexes and exact region in price reference and alerts), `price_watch_repository` (region), and `program_service` (farmer must live in the program's municipality, compared by name).
- The static list `web/src/data/philippineLocations.ts` is still imported by `usePlaceLists`, used by six pages (price alerts, LGU dashboard, Platform approvals, manage programs, price monitoring, manage prices).

### Steps
1. **Queries by code.** For each place above, filter on `municipality_code` / `region_code` instead of regexes on names. Keep the API's old `region`/`municipality` query parameters accepted and translated to codes on the server, so clients keep working while they are switched. Regions keep the legacy label format; the region code becomes the identity.
2. **Authorization by code.** Program eligibility (`farmer in the program's municipality`) compares `municipality_code`. Add tests for names that differ only by spelling (they now match) and for same-named places in different provinces (they no longer collide).
3. **Tenant key.** Make `municipality_code` required on tenant creation and the only uniqueness rule; drop the name-key index.
4. **Clients.** Replace `usePlaceLists` with the API-backed lists (`/api/locations`), delete `philippineLocations.ts` from web (and check mobile has none), and record the bundle size before and after.
5. **Remove legacy.** With no data to migrate: delete `MigratePlaces`, the "Unmatched places" page and endpoints, `place_legacy`, and the legacy-scope audit matching; keep `MigrateToTenants` only if any code path still needs it (check, otherwise delete). Update the existing tests, e2e `11-places`, `CLAUDE.md` and the PSGC plan's implementation notes.

**Prerequisite (decision D1):** local development databases are wiped and recreated (the seed from workstream 2 refills them). Without this step, old name-only records would stop matching.

**Tests.** Go: code-based filters for analytics, programs, prices and alerts; cross-tenant denial for each changed query; program eligibility. Playwright: update `11-places`, `03-isolation`, `04-prices`, `09-price-alerts`.
**Risk:** a missed name comparison leaves a silent mismatch. Mitigation: grep for every `Municipality`/`Region`/`Province` comparison, list them in the PR description, and cover each with a test.

## 4. Workstream 2: demo / seed dataset

**What.** A command `backend/cmd/seed` that fills an empty database with a realistic, small, reproducible world through the real services (so every record is valid, tenant-scoped and audited as in real use).

**Contents.**
- Platform Admin; 2 municipalities (one trial, one active on a paid plan, one deliberately suspended for demos is optional);
- per municipality: a Municipal/City Admin, staff with different presets (Approver, Program officer, Price encoder, Guide editor, Viewer), 6 to 10 farmers, 2 buyers, 2 suppliers (some pending approval);
- crop catalog (about 25 crops), 30 days of market prices per municipality with a few deliberate outliers, price watches;
- programs (an application program and a beneficiary-list program with a small generated PDF), applications in each state;
- produce listings with photos, supply products, a few orders and chat threads;
- community posts, comments, follows, a block and a report; guides (starter ones plus a municipality guide and a draft);
- an invoice in each state.

**Rules.**
- **Safety:** refuses to run unless the database name starts with `agri_dev` or `--force` is passed, and never against a URI that looks remote (checked by host), so it cannot touch production by accident.
- **Idempotent:** re-running adds nothing; `--reset` drops the dev database first, after a printed confirmation unless `--yes`.
- **Fake data only:** generated names and `@demo.test` addresses; passwords printed once to the console, never stored in the repo; images generated in code (no copyrighted files).
- **Not** used by CI e2e (that keeps its own minimal setup), but a smoke test runs the seed against a throwaway database and asserts counts and that every governed record has a tenant.

**Docs.** One section in `CLAUDE.md` and the project skill with the command and the demo accounts table.
**Risk:** the seed drifting from the real services. Mitigation: it only calls service functions, and the smoke test runs in CI.

## 5. Workstream 3: mobile PWA parity (community first)

**Facts.** The mobile PWA's community screen still uses the old simple API (`listCommunityPosts`, `createCommunityPost`, `toggleUpvotePost`). It has no profile editing, follow, block, report, people search, comments, photo upload or post edit/delete, although the backend already supports all of it. Mobile has no automated tests today; the Playwright suite drives the web build only.

**Phases (each ships separately).**
| Phase | Work | Check |
|---|---|---|
| M0 | Test harness: extend `e2e/run-stack.mjs` to build and serve the mobile app and add a phone-sized Playwright project | Specs can sign in and open mobile screens |
| M1 | `mobile/src/api` profile and post clients (mirroring the web ones, kept separate on purpose per `CLAUDE.md`) | `tsc`, build |
| M2 | Feed rewrite: categories, Following filter, reactions, comments, share, photo/video attach, edit and delete own post; the same rules as the web `PostCard` | New mobile specs |
| M3 | Own profile: headline, bio, crops, show barangay, visibility, open-to chips, photo and cover, in the existing bottom-sheet style | Specs and phone screenshots (light, dark) |
| M4 | Other people: follow and unfollow, block and unblock, report, people search (3+ letters) | Specs; blocked people disappear from feed and search |
| M5 | Offline behaviour: reading the cached feed works; writes show a clear "you are offline" message and are not queued (queued posts could surprise people) | Offline spec |

**Constraints.** Mobile keeps its own `src/api` (token storage and offline differ); no emoji (use the shared `Icon`, copied to both apps); all sheets use `.modal-close`; tap targets at least 44 px; the same privacy allow-list (profiles show nothing beyond `models.PublicProfile`).
**Risk:** scope creep into marketplace parity. Out of scope here; community only.

## 6. Workstream 4: AgriBot step 2 (writes after Confirm)

**Today.** AgriBot can only open pages, prepare forms for a person to submit, and start on-screen tours; nothing it does writes data. Tool results are treated as untrusted and no member data reaches the model (minimal mode).

**Proposed design (needs your decisions, section 9).**
1. **Propose, never execute.** The model calls a tool such as `propose_price`; the server validates the arguments exactly like the normal form, stores a **pending action** (actor, tenant from the stored actor, tool name, the validated arguments, a 10-minute expiry, single use) and sends the browser an `action` event with a plain-language summary.
2. **Confirm button.** The browser shows a card ("Record price: Tomato, 45 per kg, Valencia Market. Confirm / Cancel"). Pressing **Confirm** calls `POST /api/ai/actions/{id}/confirm`. The browser sends **only the id**; the server runs the stored, already-validated arguments. A model message can therefore never change what is executed after the person has seen it.
3. **Same code path as the UI.** Confirm calls the existing service method as the signed-in person (`PriceService.CreatePrice`, and so on), so permission checks, tenant scope, outlier confirmation, limits and audit are identical to doing it by hand. The audit note records "via AgriBot".
4. **Atomicity and replay.** Confirm is a conditional update on the pending record (`pending -> done`), so a double click or replay executes once; an expired, cancelled, or other person's action answers 404.
5. **Rate limits and visibility.** At most 3 pending actions per person; the admin's AgriBot usage view counts executed actions per tool (no names).
6. **First release is deliberately small:** two low-risk, easy-to-undo actions: **record one market price** (editable and deletable later) and **save a program as a draft** (not published). Higher-risk actions (approve or reject accounts, send invitations, change billing) stay manual.

**Privacy review (prerequisite for anything beyond the two actions).** The proposal never exposes member names to the model; a short written review of what each new tool sends and stores goes into the plan notes before more tools are added. The "fuller data mode" stays out of scope.

**Tests.** Go: a pending action cannot be confirmed by another person, by another tenant, after expiry, twice, or after cancel; arguments cannot be changed between proposal and confirm; a staff member without the permission never sees the tool; prompt-injection test (tool-result text asks for a write; nothing is proposed); mutation checks on each guard. Playwright: propose, confirm and see the price; cancel; expired.
**Risk:** people confirming without reading. Mitigation: the card shows every field in plain words, the Confirm button names the action, and nothing is pre-selected.

## 7. Workstream 5: accessibility

- Add automated checks with `@axe-core/playwright` (a new dev dependency: decision D6) over the key pages (login, dashboard, marketplace, community hub, profile, guides, programs, team, audit) in light and dark mode, at desktop and phone width. Fail the suite on **serious** and **critical** violations; list the rest in a report.
- Keyboard spec: every modal opens, traps focus, closes with Escape and returns focus; skip links; tab order on the community feed and the guide editor.
- Fix what the checks find: contrast tokens first (one change fixes many places), then labels, roles and focus handling in shared components (`Modal`, `FormField`, `CloseButton`, `MoreMenu`, `CommunityTabs`).
- A screen-reader pass (NVDA or VoiceOver) on the three main flows is a **manual** step I cannot do; I will prepare the checklist.

## 8. Order, sizing and commits

| Step | Workstream | Rough size | Commits (by feature) |
|---|---|---|---|
| 1 | 0.2 gofmt, then 0.1 test speed | small | formatting only; test infrastructure |
| 2 | 1 PSGC finish | medium | queries by code; tenant key; remove static list and legacy migration |
| 3 | 2 Seed command | medium | seed command + smoke test + docs |
| 4 | 3 Mobile M0 to M5 | large | one commit per phase |
| 5 | 4 AgriBot step 2 | large | pending-action core; price action; program-draft action |
| 6 | 5 Accessibility | medium | test harness; fixes in shared components |

Each step ends with the full verification list in section 1 before I stop, and nothing is pushed.

## 9. Decisions for you

| # | Question | Recommendation |
|---|---|---|
| D1 | Wipe local development databases when PSGC code-only queries land (no migration of old name-only data)? | Yes, the seed refills them |
| D2 | Delete the old place migration, "Unmatched places" page and `place_legacy` (no data needs them)? | Yes, in the same PSGC step |
| D3 | Seed: refuse non-`agri_dev*` databases unless `--force`? | Yes |
| D4 | Mobile: community only for now, marketplace parity later? | Yes |
| D5 | AgriBot step 2 first actions: record a price and save a program draft only? | Yes |
| D6 | Add `@axe-core/playwright` as a dev dependency? | Yes (dev-only, no runtime effect) |
| D7 | Order as in section 8, or move mobile ahead of PSGC? | Section 8: PSGC first, since the seed and mobile both build on the location rules |
| D8 | Anything in this list you want dropped or postponed? | |

## 10. Out of scope (for this plan)

Production migration dry run, backups and monitoring, billing prices and VAT, legal and privacy documents, load testing, marketplace parity on mobile, rewriting the very large web pages, new AgriBot data modes, municipality-level price comparison.


## 11. Status (updated as the work was done)

- **0 Quick wins: done.** Go suite about 9 s on an in-memory Mongo (`scripts/test-mongo.sh`; the real cause was bcrypt in every fixture and mongod's file-limit crash, not only disk speed); lint at zero warnings with `--deny-warnings` in CI; the 15 files gofmt'd.
- **1 PSGC finish: done.** Everything compares places by code; legacy migration and the Unmatched places page removed. Found and fixed on the way: invited staff and members did not carry their tenant's codes.
- **2 Seed: done.** `backend/cmd/seed` (HTTP, local only), with e2e spec 23.
- **3 Mobile community: done** (M0 to M5). Video attach from the phone was added afterwards. Not included: marketplace parity.
- **4 AgriBot confirm-to-write: done for ONE action, record a price.** Deviation from D5: the second action ("save a program as a draft") is not built because a program has no draft status (open or closed only), and adding one touches every program list, application and notification. The generic pending-action core makes a second tool small once a draft status exists.
- **5 Accessibility: done except the manual screen-reader pass.** axe over 16 pages, both themes, desktop and phone (64 checks) plus two keyboard tests; fixed missing labels, a keyboard-unreachable scroll region, zoom disabled by the viewport meta, about 60 contrast failures across light and dark mode, and the shared dialog's focus handling. `ACCESSIBILITY_CHECKLIST.md` is the prepared manual pass.
