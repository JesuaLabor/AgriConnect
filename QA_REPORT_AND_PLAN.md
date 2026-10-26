# AgriConnect — QA Report & Implementation Plan

Date: 2026-10-26. Method: static checks on all packages + black-box API testing against a throwaway local API/MongoDB (scratch data, since deleted).

## 1. What was tested

| Area | Check | Result |
|---|---|---|
| backend | `go build`, `go vet` | Pass |
| backend | `go test` | **0 test files** in the whole module |
| web | `tsc -b` | Pass |
| web | `oxlint` | ~30 warnings (missing hook deps, unused catch vars, fast-refresh exports) |
| mobile | `tsc --noEmit` | Pass |
| packages/api-client | typecheck | Not run (no `node_modules`) |
| API (live) | auth, RBAC, ownership, validation, upload, CORS, JWT tampering, injection, oversize body | See findings |

Not tested: web/mobile UI in a browser, the PWA/offline (Dexie) sync, chat/notifications/programs/supply order flows end to end, email sending (Brevo), R2 storage, load/performance, deployed Render environment.

## 2. Findings (ranked)

### Critical
1. **Anyone can become Super Admin.** `POST /api/auth/register` with `"role":"super_admin"` returns an approved account and a valid token (`auth_service.go` auto-approves that role). Verified live. That token reaches every admin and LGU endpoint.
2. **Hard-coded Super Admin credentials.** `SeedSuperAdmin` creates `superadmin@agriconnect.gov.ph` / `SuperAdmin123!` on every start. Verified live; login succeeds.
3. **Default JWT secret.** `config.go` falls back to `change-me-to-a-secure-random-string` when `JWT_SECRET` is unset. Anyone who reads the source can forge tokens against any deployment missing the variable.

### High
4. **Suspended or rejected users keep access.** `JWTAuth` only validates the signature; it never rechecks account status. A suspended farmer's existing token still returned `/api/users/me` (200). With 24 h tokens that is a full day of access.
5. **CORS reflects any origin with `Allow-Credentials: true`.** Verified: `Origin: https://evil.example` is echoed back. Auth uses Bearer headers rather than cookies, so exploitability is limited today, but it breaks the moment cookies are introduced.
6. **No rate limiting on login, register or forgot-password.** 12 consecutive wrong logins all returned 401. Brute force and email-bomb are open.
7. **Upload accepts any content.** Disallowed extensions are silently rewritten to `.jpg`, and file bytes are never sniffed. A text file named `a.png` was stored as a public image. Files are served unauthenticated from `/uploads/`, and 60 MB is allowed per upload with no per-user quota.

### Medium
8. No email-format validation: `"email":"notanemail"` registered successfully.
9. Email is not case-normalised: `F@X.com` registered separately from `f@x.com`, so duplicate accounts are possible and logins are case-sensitive.
10. No security headers (no `X-Content-Type-Options`, etc.). The API sets nothing beyond CORS.
11. Registration accepts self-chosen role `lgu_staff` (held pending, which is right) but there is no password complexity or lockout policy beyond length 8.
12. Error messages and statuses are inconsistent: ownership failures return 400 instead of 403, and a negative quantity produces a misleading "insufficient harvest" message.
13. `mobile/.env.production`, `web/.env.production` and `backend/.env` exist in the working tree. There is no `.gitignore`, so one `git add .` commits them. The scan flagged all four as sensitive.

### Low
14. Web lint warnings (stale `useEffect` dependencies could cause stale data in Checkout, Supply and Prices pages). `ManageProduceListingsPage.tsx` was reported by the graph tool as having a syntax-level parse issue even though `tsc` passes; likely a tool limitation, worth a glance.
15. Stray `//Test` comment in `middleware/rbac.go`; unreferenced `backend/server` binary and `backend.log` in the tree.
16. `api-client` is not wired into web or mobile as a dependency (both keep their own `api/` folders), so the shared package may be duplicated dead code.

### Verified good
- JWT `alg:none` rejected; unauthenticated admin routes return 401; non-admin approving users returns 403.
- Ownership checks hold: another farmer could not edit or delete a listing, and an outsider could not change a transaction's status.
- Buyers cannot over-order, order negative quantities in effect, or buy their own listing. Buyers cannot self-complete an unconfirmed order.
- Profile update could not escalate `role`. Path traversal on `/uploads/` returned 404. A 5 MB junk body returned 400. Search parameters showed no regex or NoSQL injection. Forgot-password gives an identical response for known and unknown emails.
- Passwords are bcrypt-hashed. Reset tokens are stored hashed with a 30-minute expiry.

## 3. Implementation plan

### Phase 0 — Today (stop the bleeding, ~half a day)
1. Reject `super_admin` (and any non-public role) in `Register`; only `farmer`, `buyer`, `supplier`, `lgu_staff` are self-service.
2. Remove the hard-coded seed password: read `SEED_ADMIN_EMAIL` / `SEED_ADMIN_PASSWORD` from env and skip seeding if unset. Change the password anywhere the default has already run, and delete the `evil@x.com`-style accounts if any exist in production.
3. Make `JWT_SECRET` required: fail startup if unset or equal to the default. Rotate the production secret on Render.
4. Add `.gitignore` (`.env*`, `node_modules`, `dist`, `uploads/`, `backend/bin`, `backend/server`, `*.log`, `graphify-out/`). Confirm no secret was ever committed before the first push; rotate any that were.

### Phase 1 — This week (auth hardening)
5. In `JWTAuth`, load the user and reject non-`approved` status (short in-memory cache, e.g. 30–60 s, via the existing `cache` package). Add a login-time `jti`/token-version if instant revocation is needed.
6. Restrict CORS to an allow-list from env (`CORS_ORIGINS`); never echo arbitrary origins with credentials.
7. Add rate limiting (e.g. `httprate`) on `/api/auth/*`: ~5/min per IP+email for login, stricter for forgot-password and register.
8. Validate and lowercase/trim email on register, login, forgot-password; add a unique index on the normalised value.
9. Upload hardening: reject unknown extensions instead of rewriting; sniff content with `http.DetectContentType`; set `X-Content-Type-Options: nosniff` on `/uploads/`; lower the size limit for images (keep video separate); per-user quota.
10. Add a small security-headers middleware.

### Phase 2 — Next 2 weeks (safety net)
11. Backend tests, in this order: `middleware` (JWT, RBAC) → `auth_service` (register/login/status/reset) → ownership and state transitions in `produce_service`, `supply_service` → `financial_service`. Use `httptest` plus a Mongo test container or the in-process mongod used here. Target: every route in `router.go` has at least one authz test (401/403/200).
12. Turn the live checks from this report into a repeatable smoke script (`scripts/smoke.sh`) and run it in CI.
13. CI (GitHub Actions): `go build/vet/test`, `govulncheck`, `staticcheck`; web `tsc -b` + `oxlint`; mobile `tsc`; fail on warnings once the backlog is cleared.
14. Normalise error codes (403 for ownership, 404 for not found, 422 for validation) and fix the negative-quantity message; add explicit `quantity > 0` checks.

### Phase 3 — Following sprint (quality and coverage)
15. Fix the web lint warnings (stable `useCallback`s, correct dependency arrays) and move non-component exports out of component files.
16. Frontend tests: Vitest + Testing Library for `AuthContext`, role guards, checkout and cart reconciliation; Playwright smoke for login → listing → order on the web app; manual QA matrix for the mobile PWA offline flows (airplane mode, queue replay, conflict).
17. Decide the fate of `packages/api-client`: adopt it in web and mobile, or delete it.
18. Cleanup: remove the `//Test` comment, committed binaries and logs; document env vars in the README.
19. Load test the list endpoints (pagination caps, indexes on `status`, `farmer_id`, `created_at`) with k6 before launch traffic.

### Exit criteria for "release-ready"
- Phase 0 and 1 done; no Critical/High items open.
- Authz test for every protected route green in CI.
- One full manual pass of each role (farmer, buyer, supplier, LGU staff, super admin) on web and mobile.

## 4. Caveats
- API tests ran against a local build with a throwaway database. The deployed Render instance was not touched, so check whether the default admin and the `super_admin` registration hole exist there; assume they do.
- Findings come from targeted probes and reading the auth, router, middleware, upload and config code. Handlers and services outside those files were not audited line by line.

## 5. Execution status (2026-10-26)

Done and re-verified live (original attacks re-run against a fresh build):
- Findings 1–3: `super_admin` self-registration rejected; seed admin only from `SEED_ADMIN_EMAIL`/`SEED_ADMIN_PASSWORD` (old default login now 401); server refuses to start unless `JWT_SECRET` ≥ 32 chars.
- Finding 4: `JWTAuth` rejects non-approved users (15 s cache; suspended token → 401).
- Finding 5: CORS allow-list via `CORS_ORIGINS` (empty = localhost/private LAN only); credentials header removed.
- Finding 6: 20 requests/min/IP on `/api/auth/*` (429 beyond).
- Finding 7: uploads reject unknown extensions and mismatched content; images ≤ 10 MB; `nosniff` globally.
- Findings 8–10, 12, 13, 15: email validated, lower-cased and checked case-insensitively; security headers; ownership failures return 403; `.gitignore` added; stray comment removed.
- Extra: Dockerfile used Go 1.24 while `go.mod` needs 1.26.5 — now `golang:1.26-alpine`.
- Tests: new `middleware`, `handler` (upload) and `service` (register) suites pass. CI at `.github/workflows/ci.yml`.

Not done: per-user upload quota; handler/service tests for produce, supply, finance flows; smoke script; web lint warnings (finding 14); frontend tests; `api-client` decision; load testing. Rate limiter is per-process and trusts `RealIP`.

### Update 2
Done: `backend/scripts/smoke.sh` (9 security regression checks, passes against a fresh build); all `no-unused-vars` lint warnings fixed; docs corrected — `packages/api-client` is unused by web and mobile (decision still open).
Left: 17 `exhaustive-deps` and 11 `only-export-components` warnings (fixing deps blindly can cause render loops — needs per-page review with UI testing); per-user upload quota; produce/supply/finance tests (need a Mongo test fixture); frontend tests; load testing.
