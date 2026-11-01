# Plan: security hardening, executing Prompts 0 to 9 in order

Status: **proposed, for review. Nothing is changed yet.**

Written for: you (the owner), to approve or change before any prompt is run.

## 1. What this plan covers
Ten prompts, run one after another: 0 audit (read-only), 1 authentication, 2 sessions and tokens, 3 tenant isolation, 4 input and API, 5 account lifecycle, 6 data protection (Data Privacy Act), 7 secrets, infrastructure and CI, 8 audit log and alerts, 9 final verification. Each prompt becomes one or more feature commits on `develop` (no push, as always). Between prompts I stop, report, and wait for your go.

## 2. What the code already has (checked just now)
This changes the size of several prompts, and where a prompt's wording clashes with what exists I follow the repo's conventions in CLAUDE.md.

| Area | Today | Effect on the plan |
|---|---|---|
| Passwords | `bcrypt.DefaultCost` (10), `auth_service.go:384`; reset token expires 30 min | P1 raises to 12 and adds the rehash |
| JWT | HS256, `auth_service.go:378`; lifetime from `jwtExpiryHrs`; no tokenVersion, no refresh, no MFA | P1 and P2 are mostly new work |
| Client IP | chi `RealIP` applied to every request (`router.go:18`), so `X-Forwarded-For` is trusted from anyone; the rate limiter is in memory per process | P1 trusted-proxy fix is a real gap |
| Body limits | `MaxBytesReader` on a few handlers only; no `DisallowUnknownFields` anywhere | P4 needs one shared decoder and a pass over every handler |
| Tokens in clients | web and mobile both keep the JWT in `localStorage` (`agriconnect_token`) | P2 changes both apps and the e2e login setup |
| Tenant checks | `authorize(actor, record.TenantID, perm)` already exists; 23 repository files call `Collection(` | P3 builds on it and adds the Scope type and the guard tests, not a rewrite |
| Audit | `AuditService.Log`, insert-only collection, viewer, CSV export, request id and IP stored | P8 adds the hash chain, the event enum, alerts and monitoring; keep the name `Log` |
| Jobs | `X-Jobs-Secret` header, route is 404 when unset, 5 per minute limit | P7 moves to a signed, replay-safe request |
| Hosting | Render (`render.yaml`, `backend/Dockerfile`), mobile has `wrangler.json` (Cloudflare), Capacitor Android in `mobile/android` | decides the cookie design (see 4) |
| CI | `ci.yml` (backend, web, mobile, e2e) and `jobs.yml`; no scanners, no pinned SHAs | P7 |

Test MongoDB is a single node, so multi-document transactions are unavailable; every "atomic" rule below uses a conditional single-document update, as the prompts allow.

## 3. Order and why (one change from your list)
Your order is right. Dependencies I will respect:

```
P0 audit  ->  P1 auth  ->  P2 sessions  ->  P3 tenant isolation  ->  P4 input/API
                              |                                          |
                              +-> P5 lifecycle (uses RevokeUserSessions)  +-> P6 data protection
                                                                         P7 infra/CI  -> P8 audit/alerts -> P9 verify
```
- P0 decides the real priorities. After it I show you the ranked list; if it finds a Critical the prompts do not cover, I add it before P1.
- P1 creates `tokenVersion`; P2 and P5 depend on it.
- P3 moves before P4 on purpose (as you ordered): it is the highest impact, and P4's typed-request work touches the same handlers.
- P8 is placed last of the builders because P1, P2, P5 and P6 each emit audit events; I define the event enum early (inside P1) and P8 completes it, so nothing is wired twice.

## 4. Decisions I need from you before P2
1. **Cookies need the web app and the API on one site.** The refresh cookie (P2) is `SameSite=Lax`, so the web app and API must share a registrable domain (for example `app.example.ph` and `api.example.ph`). On two different `*.onrender.com` / `*.pages.dev` hosts the cookie is not sent. Do you have, or will you buy, one domain? **Recommendation: yes, one domain behind Cloudflare** (P7 wants Cloudflare anyway). Without it the fallback is the refresh token in the response body held in memory only (weaker, loses the session on reload).
2. **Capacitor Android runs on origin `https://localhost`**, which is cross-site to your API, so it cannot use the cookie. It uses a Keystore-backed secure-storage plugin for the refresh token (as the prompt says). The installed PWA on a phone browser uses the cookie. This means two refresh paths on the server (cookie and body); I keep both behind one service.
3. **MFA for staff makes every staff test login need a TOTP code.** The e2e setup will generate codes with a TOTP library (dev dependency in `e2e`). OK?
4. **Unknown JSON fields get rejected (P4).** Any client that sends an extra field will start failing. I sweep both apps and the e2e helpers first and fix them in the same commit.
5. **HaveIBeenPwned check (P1)** sends the first 5 characters of a hash to an outside service. Allowed by the prompt and privacy-safe; confirm you accept the outside call.
6. **Sentry (P8) and an outside penetration test (P9):** both are optional and cost money. Default: I build the hooks off by default and leave the pentest as your business step.
7. **Branch protection and Dependabot (P7)** change GitHub settings, which is outward-facing. I write the files and a checklist; I do not touch repository settings unless you say so.

### 4a. Your answers (recorded, they override the text above where they differ)
1. **One domain: yes.** Preferred shape: serve the API on the same origin under `/api` through Cloudflare (no CORS, first-party cookie everywhere); otherwise `app.<domain>` plus `api.<domain>` with the phone PWA on the same domain. The body-token fallback exists for local development only and is never enabled in production (the production startup check refuses it). You buy the domain and set up Cloudflare; I write the steps in `SECURITY_SETUP.md`.
2. **Android: approved.** Keystore-backed storage for the refresh token, access token in memory, same rotation and reuse detection, excluded from Android backups.
3. **MFA in tests: approved, no production bypass.** E2E fixtures seed test staff with known TOTP secrets and Playwright generates codes (otplib). No bypass flag in production code; if a test-only shortcut proves unavoidable it exists only in test builds and the production startup check refuses to run with it. At least one spec walks real enrollment and login. Because a TOTP code cannot be reused inside its window, each test uses its own user or waits for the next 30 s window.
4. **Strict JSON: approved with a staged rollout.** First release: unknown fields are **logged** (field names only, no values), not rejected. Queued Dexie entries get a migration that rewrites old payloads, and the service worker prompts users to update. Strict rejection ships one release later. Prompt 4's "reject unknown fields" test is written for both modes (config switch `STRICT_JSON`, default off until that release).
5. **Breached-password check: approved.** 3 s timeout, fail open, stubbed in tests; production egress must allow `api.pwnedpasswords.com` (added to `SECURITY_SETUP.md`).
6. **Extras:** Sentry hooks built switched off with personal-data scrubbing already configured; structured `slog` with request ids is the minimum until then. The penetration test is yours, scheduled before the first real LGU; until then the ZAP scan and the Prompt 9 cross-tenant suite are the floor.
7. **GitHub settings (branch protection, Dependabot):** not answered, so the default stands: I write the files and a checklist and change no repository settings.

Next step: say "go P0" (read-only audit, writes only `SECURITY_AUDIT.md`).

## 5. Phase plans

### P0. Audit (read-only), about half a day
- Read-only pass over the repo; the only file written is `SECURITY_AUDIT.md`. Route table from `chi.Walk` run in a throwaway test or script (not committed), plus the 14 review topics (a to n) with `file:line`.
- Run `govulncheck ./...` and `npm audit` in `web`, `mobile`, `e2e` (needs network; if a tool is not installed I install it in the scratchpad, not in the repo).
- Items I cannot check (hosting settings, GitHub settings, git history of secrets until gitleaks runs) go under "Not verified".
- Gate: you read the ranking. Exit: `SECURITY_AUDIT.md` committed.

### P1. Authentication, about 2 to 3 days
Backend commits, each with tests on `scripts/test-mongo.sh`:
1. Password validator in the service layer (min 12, max 72 bytes, not containing email local part or name, HIBP range check with a 3 s timeout and a fake client in tests); applied in register, accept-invite, reset, change.
2. Bcrypt cost 12 from config, rehash on login; dummy-hash compare for unknown users.
3. `login_attempts` collection (TTL, atomic `$inc` upsert), per account and per IP, 429 with `Retry-After`; replaces nothing else. Client IP: new trusted-proxy middleware (env `TRUSTED_PROXIES`), and `RealIP` removed from the global chain.
4. MFA with `pquerna/otp`: secret sealed with the existing `internal/secret` helper, 10 recovery codes (SHA-256), two-step login with a 5 minute challenge token that no other route accepts, enrollment-only token for roles that must have MFA but have not enrolled, replay protection by storing the last used counter. Required for Platform Admin, tenant admin, and staff holding the sensitive permissions (list fixed from `models/permissions.go` after P0).
5. Reset and invite tokens: SHA-256 stored, atomic single use, resend invalidates, revoke-invite endpoint, `tokenVersion` bump after reset. CI guard that fails if `math/rand` is imported in auth code (extend the existing guard scripts).
6. Web and mobile screens: MFA enrollment (QR from the otpauth URL, which needs a small QR library, or a text secret fallback) and the challenge step.
7. Playwright: MFA enroll and login on `web` and `mobile` projects; e2e global setup generates TOTP codes.
Exit: all Go tests, both app builds, lint, e2e green. Output lists changed files and new env vars (`BCRYPT_COST`, `TRUSTED_PROXIES`, login limits, `HIBP_ENABLED`).

### P2. Sessions and tokens, about 3 to 4 days (largest client change)
1. Report of the current flow in all three clients first (as the prompt asks).
2. Backend: pinned HS256 with `WithValidMethods`, exp/nbf/iat/iss/aud, 10 minute access token, `sessions` collection with families and rotation (atomic `FindOneAndUpdate`), reuse detection revokes the family, `RevokeUserSessions` called on password change, MFA disable, suspension, role or permission change. Middleware checks tokenVersion, user active, tenant state, with a 60 second in-memory cache (comment notes the multi-instance caveat).
3. Web: access token in memory, refresh cookie, one shared in-flight refresh in the Axios interceptor, `X-Requested-With` plus Origin check, 30 minute idle timeout for staff and admins, "my sessions" screen.
4. Mobile PWA: same cookie model. Offline queue stores request intent only, token attached at send time; replay waits for sign-in. Logout and account switch clear Dexie, API caches in Cache Storage, memory. Capacitor: secure-storage plugin for the refresh token.
5. AgriBot SSE: single-use 60 second stream ticket (the web uses `localStorage` token in `web/src/api/ai.ts:55` today); stream closes on revoke.
6. Playwright: no token in localStorage or IndexedDB; logout empties Dexie; queued action replays after re-login; second user sees nothing of the first.
Migration: there is no real user data, so everyone signs in again once; I state this in the summary.
Risk: this touches every request path. I land it in two commits (server first, behind both token styles accepted for one commit; then the clients, then remove the old style) so each step is green.

### P3. Authorization and tenant isolation, about 4 to 5 days (highest impact)
1. Inventory table (collections, `tenant_id` present, tenant-leading index, repository functions and whether they filter by tenant) as a committed document.
2. `Principal` in context built by auth middleware; services take the tenant only from it (this matches the existing "tenant from the stored actor" rule).
3. `Scope` type as the first argument of every tenant repository method plus the `scopedFilter` helper. Done repository by repository (23 files), each commit green. Platform-wide scope only from a Platform Admin principal or a named system scope for jobs and migrations.
4. Analyzer test (`go/ast`) failing when `mongo.Collection` is used outside repository packages (`internal/database` is the one allowed exception, for indexes).
5. `chi.Walk` deny-by-default test with an explicit public allowlist; routes without a requirement are fixed or listed with a reason.
6. Special resources: GridFS tenant metadata check, uploads access, AI key per tenant test, SSE binding, PSGC place validation for invited users, no self-granted permissions, no staff creating tenant admins, presets copied not referenced.
7. Table-driven cross-tenant test over every tenant-scoped route (A attacks B, expects 404, B unchanged), repository tests, Playwright cross-tenant URL spec.
Gate: final table (route, permission, tenant-scoped, covering test) delivered as `AUTHZ_MATRIX.md`. Mutation checks on the central helpers (remove the tenant clause, tests must fail).

### P4. Input and API hardening, about 3 days
Shared decoder (`MaxBytesReader`, unknown fields rejected, trailing data rejected, typed structs, validator), regex escaping and field whitelists (the marketplace part is already done), mass-assignment audit with separate request structs, PSGC hierarchy validation, upload pipeline (magic bytes, JPEG/PNG/WebP/PDF only, re-encode images to strip EXIF, pixel cap, server-made file names, authorized serving; this changes what `/api/upload` returns for private files, so the web and mobile pages that show uploads are checked), netguard strengthening (pin the checked IP in the dialer, CGNAT, mapped IPv6, size and time caps, per-tenant AI rate), AgriBot tool checks re-verified, AI output rendering (web `Markdown.tsx` checked for raw HTML), Mongo-backed rate limiter replacing the in-memory one, CORS allowlist, security headers, generic error bodies with request id, CSP report-only for both apps, grep guard against `dangerouslySetInnerHTML` in CI. Tests as listed in the prompt.
Note: CSP will start in report-only mode because the apps use many inline styles (see CLAUDE.md accessibility notes); enforcing it is a separate later step.

### P5. Account lifecycle, about 3 days
`accountstate.go` state machine with conditional updates and audit; Platform Admin seed only when none exists, `mustChangePassword`, break-glass CLI command; demo seed refuses `APP_ENV=production` (it already refuses non-local APIs); invite fields and link-reveal records; bulk-invite job document with the daily job picking up unfinished work; `seatsUsed` counter with conditional reserve and daily reconciliation; pending registrations move on tenant creation, pause on suspension, expire after warning; duplicate checks and partial unique indexes (email, phone, RSBSA); cancelled-tenant behavior. Updates `CLAUDE.md` and the account workflow document. Concurrency tests with 20 parallel invites.
Existing behavior to keep: farmers invited are approved immediately; self-registered wait for `users.approve`.

### P6. Data protection, about 4 days (code part)
`DATA_INVENTORY.md`; the `internal/secret` package gets key ids and a re-encrypt CLI (reuse, extend, do not rewrite); TOTP secrets use it; beneficiary PDFs: encrypt in GridFS or document the decision (I recommend encrypting, with download logging); AgriBot redaction step and per-tenant retention; consent version, time and IP in register and invite acceptance on both apps with re-consent on version change; data export (`GET /api/me/export`) and deletion-request flow with anonymization; service worker and Dexie minimization; Capacitor `allowBackup=false`, cleartext off, no WebView debugging in release; `slog` masking handler and removing chi's default `Logger` (it logs paths and query strings); retention inside the daily job; backup and restore scripts with `RESTORE_TEST.md`; `INCIDENT_RESPONSE.md` and `revoke-sessions` CLI.
**Business steps for you, not code:** appoint a Data Protection Officer, register with the National Privacy Commission, have counsel review the privacy notice text I draft.

### P7. Secrets, infrastructure and CI, about 3 days
gitleaks over full history (any hit goes on a rotation list; I cannot rotate for you), `.env.example`, production startup refusal for missing, short or placeholder secrets, bundle grep in CI, signed jobs requests (HMAC over timestamp and body, 5 minute window, replay table; `jobs.yml` updated and `JOBS_SECRET` stays the key), pinned action SHAs, minimal workflow permissions, new CI jobs (govulncheck, gosec, staticcheck, npm audit, Semgrep, Trivy, existing guards), Dependabot file, Dockerfile hardening (distroless, non-root, `-trimpath`), `http.Server` timeouts with SSE exempt, Cloudflare IP trust, Platform Admin route protection, Android signing in CI. Writes `SECURITY_SETUP.md` for the hand steps (hosting, Cloudflare, MongoDB users and TLS, GitHub branch protection).
Risk: new scanners will find existing issues; I fix real ones and annotate false positives with comments, never by disabling rules.

### P8. Audit log, monitoring, alerts, about 3 days
Extend, do not replace, the audit trail: event constants file, `prev_hash` and `hash` per tenant chain, verify CLI, extra indexes, the missing events (auth, accounts, tenants, data, system), logging the act of viewing or exporting the log, `X-Request-ID` echoed and shown in client errors, alert service on Brevo with de-duplication (failed logins, new admins, Platform Admin login, refresh reuse, mass export, cross-tenant probing, AI budget), `/healthz` returning only ok, optional Sentry behind env. A hash chain makes concurrent inserts for one tenant need an atomic "last hash" step; I use one conditional update on a per-tenant chain head document so two writers cannot fork the chain.
The existing rule stays: never add update or delete to the audit repository.

### P9. Final verification, about 2 to 3 days
Re-check every P0 finding (Fixed / Partially / Open, each with a file and test), ASVS Level 2 table with evidence, fill the missing attack tests, OWASP ZAP baseline plus an authenticated scan against the throwaway e2e stack (run in Docker, then stop and remove the container), fix High and Medium, then `SECURITY_STATUS.md`. Nothing is marked Pass without a command or test result.

## 6. How I will run every prompt
- Before starting each prompt: read its area of code, state findings, then build. One feature per commit with the Co-Authored-By line; **no push**.
- Per commit: `go build ./... && go vet ./... && go test ./...` with `TEST_MONGO_URI` (no SKIP lines), `tsc` and `npm run build` in `web` and `mobile`, `oxlint --deny-warnings`, `node scripts/check-emoji.mjs`, `node scripts/check-close-buttons.mjs`.
- Per prompt: the full Playwright suite once (about 10 to 17 minutes; one run at a time), `go test -race` on the touched packages, and a mutation check for each new guard (break the guard, confirm a test fails, restore it).
- Cleanup after each prompt: stop the test Mongo (`scripts/test-mongo.sh stop`), free ports 8091, 4181, 4182, 8099, 27099, remove scratch files.
- Docs: CLAUDE.md gets one short bullet per new rule, as before; new plan-style documents are the ones named above.

## 7. Total and ordering of effort
About 5 to 6 working weeks of focused work if every prompt is built in full. If you want a smaller first release, the minimum worth doing before real municipalities: P0, P1 (without bulk niceties), P2, P3, P7 items 1, 2 and 3, then P9 subset. P4, P5, P6, P8 can follow in that order.

## 8. Risks
- P2 and P3 touch nearly every handler, repository and client call; the safeguard is the existing 237-test e2e suite plus new tests per step. Expect some existing specs to need edits for cookies and MFA; each edit is explained in the commit.
- Stronger rules can lock out your own demo accounts (MFA, password length 12). `cmd/seed` and e2e helpers are updated in the same commits.
- Findings from P0 may change the order or add work; I report before acting.
- Some goals are outside code: Cloudflare, domain, MongoDB Atlas or server settings, GitHub settings, secret rotation, NPC registration, DPO, penetration test. Each is listed in `SECURITY_SETUP.md` or this plan; none is done silently.

## 9. What I need from you to start
Answer section 4 (especially items 1 to 3), then say "go P0". P0 changes no code.
