# AgriConnect

Monorepo: `backend/` (Go API + MongoDB), `web/` (Vite React 19), `mobile/` (Vite React 18 PWA in a Capacitor Android shell; the phone client), `packages/shared/` (types, pure helpers and design tokens used by `web/`, with copies in `mobile/`). Details: `.claude/skills/project-knowledge/SKILL.md`. Full feature reference (long, read the section you need): `docs/FEATURES.md`.

## Commands
- All services: `./run_project.sh`
- Backend: `cd backend && go run ./cmd/api/main.go`; verify with `go build ./... && go vet ./... && go test ./...`
- Mongo-backed Go tests are skipped unless `TEST_MONGO_URI` is set (e.g. a local `mongod`); always run them with it and check for no SKIP lines. Mongo tests run in parallel (each owns a throwaway database, one shared client, `testdb.New`), so use a mongod that is fast and has a high open-file limit: `eval "$(scripts/test-mongo.sh start)"` starts an in-memory one (about 10 s for the whole service suite instead of minutes on a disk-backed mongod; a low `nofile` limit makes mongod crash with "Too many open files" mid-run); `scripts/test-mongo.sh stop` removes it. Test fixtures hash the password once per process (`testPasswordHash`).
- Web/mobile: `npm run dev|build` in each dir; web also `npm run lint`

## Rules
Hard invariants. Details and the reasons are in `docs/FEATURES.md`.

- Backend layering: router → handler → service → repository → models. No DB access in handlers (`internal/archtest`: no collection outside a repository package).
- Tenant isolation: authorize with `authorize(actor, record.TenantID, perm)` / `authorizeRecord` / `canGovern` (`service/access.go`), never with place names; the tenant comes from the stored actor, never the request. Another tenant's record is 404 (`ErrOtherTenant`), own-tenant without permission is 403. Governed writes take a `repository.Scope` (`ScopeOf(actor)`). A new governed collection or route needs: `tenant_id`, an `authorize` call, a cross-tenant denial test, a case in `repository/scope_test.go`, `internal/router/testdata/routes.golden` regenerated (`go test ./internal/router -run RouteGuards -update`, after review), a row in `AUTHZ_MATRIX.md`, and the attempt in `e2e/tests/30-tenant-isolation.spec.ts`.
- Audit: `audit_logs` is insert-only (never add update/delete). Every privileged action calls `AuditService.Log`, has its key in `models/audit_events.go` (`AuditActions`), a label in `web/src/pages/AuditTrailPage.tsx` and a test. A new alert rule = a `case` in `evaluate` plus a test.
- Data protection: a new collection or field with personal data goes to `DATA_INVENTORY.md`, `service/my_export.go` (`mySources`) and `repository/anonymize_repository.go` in the same commit, and the privacy notice if its meaning changes. Bump `privacy.Version` only after counsel has approved the text (the notice is a DRAFT). Logs, errors, audit and metric labels never carry e-mails, phones, tokens or passwords.
- Farm outline privacy: a farm's or field's outline/centroid never appears in a log, error, metric label, audit entry, notification, e-mail or any response except to its owner and that municipality's verifiers. The Field Report never stores an outline.
- Private pictures: payment proofs, payment QR codes, RSBSA cards and farm evidence go through `POST /api/files` (`api.uploadPrivateImage`) and signed links, never `/uploads`. Picture addresses a client sends must be this app's own uploads (`uploadURLs`, `ErrBadUploadURL`).
- Input: handlers read JSON only through `decodeBody`/`decodeBodyMax`/`readJSON`. `STRICT_JSON` is true in e2e, so our own clients must send no unknown field. Searches use `repository.QuoteSearch`. Lists are bounded (`repository.Page`); a `Find` with no limit needs a `// unbounded: <reason>` comment.
- Randomness and secrets: no `math/rand` in non-test backend code (only `cmd/loadseed`). Secrets (`MONGO_URI`, `JWT_SECRET`, S3 keys, `AI_KEY_ENCRYPTION_KEY`) come from env only. A setting that must not stay at its dev value goes in `config.Problems` (production refuses to start) with a test.
- Sign-in: code that completes a sign-in goes through `AuthService.session`. Password rules live in `service/password.go`; match `service.ErrWeakPassword` with `errors.Is`. Clients refresh a token only on `WWW-Authenticate: invalid_token`; a temporary renewal failure never signs anyone out (`utils/sessionRefresh.ts`). Access tokens stay in memory only.
- Events: never refetch messages on a `read` event (fetching marks read, which publishes `read`: endless loop). Event payloads are `{type, kind}` only. Keep global middleware `http.Flusher`/`Unwrap`-safe (`router_test.go`).
- Money: billing is integer centavos, never floats; `service.Quote` is the one price calculation.
- Places: a place is chosen only by PSGC code (`locationCode`); compare and filter by codes, never spellings (`regionCodeOf`, `municipalityCodeOf`, `placeCodeOf`).
- Marketplace buying: only farmers and buyers buy (`canBuy` in `service/access.go` and the router; `isPurchaser` in web and `mobile/src/utils/access.ts` must match). Only the supplier confirms a payment. Supply orders follow `supplyTransitionAllowed`.
- Seller manage lists (My Listings, My Products): build from `web/src/components/manage/ManageList.tsx`, styled only by the `.manage-*` rules in `web/src/index.css`; a page supplies words, data and actions, never its own styles.
- UI: no emoji in UI code (`<Icon name="..."/>`, add a name to both `web` and `mobile` maps; `node scripts/check-emoji.mjs`). Close buttons are always `<CloseButton/>` (`node scripts/check-close-buttons.mjs`). Dialogs use the shared `Modal`. Every control has a label (`htmlFor`/`id` or `aria-label` that contains the visible text); a scrollable region needs `tabIndex={0}`, `role="region"`, `aria-label`; never `user-scalable=no`; every page has its own title. axe in `e2e/tests/25-accessibility.spec.ts` fails CI on serious findings. In effect hooks use `const { success, error } = useToast()`, never the `useToast()` object. No raw-HTML sinks (`scripts/check-no-danger.mjs`).
- Shared code: `packages/shared/src` holds pure code (`types/*`, `utils/*`, `theme/tokens.generated.ts`); no React, DOM or platform API in it. The generated tokens come from `node scripts/gen-tokens.mjs` (CI runs `--check`; never hand-edit). The web's `src/types` and `src/utils` files of the same name re-export it. Token storage, caching and offline stay separate in `web/src/api` and `mobile/src/api`. Copies in `mobile/src` carry a header line naming the source; `cd mobile && npm run test:unit` fails when a copy drifts (outline rules run over `backend/internal/fieldreport/testdata/polygons.json`; change a rule in both).
- Phone (`mobile/`): writes are online only unless a section says otherwise; saved copies are slimmed to the fields used and cleared at sign-out (`db/userData.ts`); tabs come only from `mobile/src/utils/tabs.ts`.
- e2e (`cd e2e && npm test`): import `test` from `e2e/helpers/fixtures.ts`; shared-role browsers get their session by stubbing `/api/auth/refresh`, so a spec that changes a shared account's permissions, password or MFA must sign it in again and call `replaceSession`. `signIn()` answers `/api/events` with 403; pass `{ liveEvents: true }` to get the real stream. MFA accounts are enrolled through the real API and codes made with otplib (`finishSignIn`, `acceptInviteLink` in `e2e/helpers/api.ts`); there is no test bypass. Add a test (and, for guards, a mutation check) for every new rule.
- Programs: a draft program is invisible everywhere except the municipality team's `GET /api/programs/drafts`; any new place that reads programs must decide what a draft means (default: invisible).
- AI assistant: a new tool needs a permission, tenant scope, a minimal-data scrub and a test; a write tool only PROPOSES (`ai_confirm.go`) and runs after the person confirms; update `internal/ai/help/platform.md` when a feature changes.
- Docs to keep honest: `SECURITY_STATUS.md` (a row is Pass or Fixed only when a named test or command shows it).
- Never commit `backend/.env`, `node_modules`, `dist`, `uploads/`, `backend/bin`, or logs. Never push unless asked.

## Feature reference
Each line: area, its section in `docs/FEATURES.md`, key files or plan file.

- Program types and drafts: `#program-types`, `#program-drafts`; `service/program_service.go`, `program_draft_test.go`.
- Multi-tenant SaaS: `#multi-tenant-saas`; `models/permissions.go`, `service/access.go`.
- Marketplace orders and buying: `#marketplace-orders`, `#marketplace-buying-rules`; `service/supply_service.go`, `produce_service.go`.
- Seller manage lists: `#seller-manage-lists`; `web/src/components/manage/ManageList.tsx`, e2e `57-manage-lists`.
- Close buttons, UI icons, accessibility: `#close-buttons`, `#ui-icons`, `#accessibility`; `ACCESSIBILITY_CHECKLIST.md`.
- Community profiles and posts: `#community-profiles`; `service/profile_service.go`, `components/community/*`.
- Learn & Field Guides: `#learn--field-guides`; `service/guide_service.go`.
- Audit trail, export, chain and alerts: `#audit-trail`, `#audit-export`, `#audit-chain-alerts-and-monitoring`; `models/audit_events.go`, `service/alerts.go`.
- Crop catalog and prices, price alerts: `#crop-catalog-and-prices`, `#price-alerts`; `service/price_service.go`.
- Billing: `#billing`; `service/` `Quote`, `models.Subscription`.
- AI assistant (AgriBot): `#ai-assistant`; `internal/ai`, `service/ai_*.go`.
- Jobs, housekeeping, tenant export, platform overview: `#jobs`, `#pilot-housekeeping`, `#tenant-data-export`, `#platform-overview`; `service/jobs*.go`, `PILOT_READINESS_PLAN.md`.
- Demo data and e2e: `#demo-data`, `#end-to-end-tests`; `backend/cmd/seed`, `e2e/`.
- Places (PSGC): `#places-psgc`; `internal/psgc`, `service/location.go`.
- Security P1 to P9: `#sign-in-security`, `#sessions-and-tokens`, `#tenant-isolation`, `#input-and-api-hardening`, `#account-lifecycle`, `#data-protection`, `#secrets-infrastructure-and-ci`, `#final-verification`; `SECURITY_HARDENING_PLAN.md`, `SECURITY_AUDIT.md`, `SECURITY_STATUS.md`, `SECURITY_SETUP.md`, `AUTHZ_MATRIX.md`, `DATA_INVENTORY.md`, `INCIDENT_RESPONSE.md`.
- Phone PWA: `#phone-marketplace`, `#phone-programs-and-my-farms`, `#phone-tabs-by-role`, `#notifications-on-phones-web-push`; `mobile/src`, `PWA_PROGRAMS_FARMS_PLAN.md`.
- Scaling (metrics, malware scan, bounded lists, indexes, events, copies, presence, chat limits): `#metrics`, `#malware-scanning`, `#bounded-lists`, `#indexes-database-client-http-and-clients`, `#event-stream`, `#several-api-copies`, `#online-dot`, `#chat-text-and-limits`; `SCALING_PLAN.md`, `SCALING_STATUS.md`, `internal/events`, `internal/cluster`.
- Farm finances, calendar, rotation planner: `#farm-finances`, `#farm-calendar`, `#rotation-planner`; `service/farm_calendar_service.go`, `internal/rotation`, `ROTATION_PLANNER_PLAN.md`.
- Field Report: `#field-report`; `internal/fieldreport`, `FIELD_PIXEL_PLAN.md`, `FIELD_VALIDATION.md`.
- Farm geotag: `#farm-geotag`; `FARM_GEOTAG_PLAN.md`, `service/farm_*.go`.
- History (Expo app removed): `#history`; `OPTION_A_WEB_AS_APP_ESTIMATE.md`.
