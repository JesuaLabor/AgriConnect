# Security audit (read-only)

Date: 2026-11-01. Scope: `backend/`, `web/`, `mobile/`, `e2e/`, `render.yaml`, `.github/`. No application code was changed; this file is the only output.
Method: reading the code with `file:line`, and running `govulncheck` (installed outside the repo) and `npm audit`. Anything not read or run is under "Not verified".

## 1. Summary, ranked

| # | Severity | Finding | Fix |
|---|---|---|---|
| 1 | **High** | Client IP is spoofable, so every rate limit (login included) can be bypassed. chi `RealIP` is applied to all requests (`router/router.go:18`) and `RateLimit` keys on `r.RemoteAddr` (`middleware/ratelimit.go:24`), which `RealIP` overwrites from `X-Forwarded-For`. | Trust forwarded headers only from configured proxies; key limits on the real peer. |
| 2 | **High** | No brute-force protection per account, no lockout, no MFA. Login is limited only by IP, 20 requests a minute for all of `/api/auth` (`router.go:51`). Combined with #1 it is unlimited. | Per-account and per-IP counters with lockout; MFA for admins and staff. |
| 3 | **High** | Tokens are valid for 24 h and cannot be revoked. There is no logout on the server, no `tokenVersion`, and a password reset or change does not end existing sessions (`auth_service.go:378`, `447-483`; `config.go` `JWT_EXPIRY_HOURS` default 24). Status checks are cached 15 s (`middleware/auth.go:23`), but only cover suspend/reject/delete. | Short access token, refresh with rotation, `tokenVersion` bumped on reset/change/role change. |
| 4 | **High** | Reset and invite tokens are not single-use under concurrency. `FindByToken` then `UpdateByID(used)` are separate steps (`reset_token_repository.go:63-90`, `auth_service.go:297-301`, `463-478`), so two simultaneous requests can both pass. | One `FindOneAndUpdate` filtered on `used:false` and unexpired. |
| 5 | **High** | The mobile app keeps no per-user wipe on logout and its service worker caches authenticated API responses. `logout` only removes the token (`mobile/src/contexts/AuthContext.tsx:82-87`); Dexie tables stay; `api-cache` (NetworkFirst, every `/api/` GET, 5 min) is never cleared (`mobile/vite.config.ts:50-58`). On a shared phone the next user can see the previous user's data offline. | Clear Dexie and Cache Storage on logout and account switch; do not cache authenticated responses. |
| 6 | **Medium** | Tokens live in `localStorage` in both apps (`web/src/contexts/AuthContext.tsx:21,49,57,65`, `web/src/api/index.ts:17`, `web/src/api/ai.ts:55`, `mobile/src/contexts/AuthContext.tsx:6`). Any XSS reads them. | httpOnly cookie plus in-memory access token (planned in P2). |
| 7 | **Medium** | `/uploads/*` is served by `http.FileServer` with no authentication (`router.go:428-429`). It includes directory listing (no index file), and names are `<unixnano>_<userId>.<ext>` (`upload_handler.go:107`). Payment proofs and QR codes uploaded through the same endpoint are public by URL, on local disk and on Cloudinary (`secure_url`, `storage/cloudinary.go`). | Authorized serving or signed URLs; no listing; unguessable names. |
| 8 | **Medium** | Body size is unlimited on the auth endpoints. `Login`, `Register`, `ForgotPassword`, `ResetPassword` decode `r.Body` directly (`auth_handler.go:26,59,110,131`); only some other handlers use `MaxBytesReader` (e.g. `auth_handler.go:88`, `profile_handler.go`, `tenant_handler.go:39`). The server itself has no timeouts: `http.ListenAndServe` (`cmd/api/main.go:247`), so slow-client attacks are possible. govulncheck also reports this call. | Shared decoder with `MaxBytesReader`; `http.Server` timeouts. |
| 9 | **Medium** | Unknown email returns before bcrypt (`auth_service.go:221-226`), so login timing tells whether an email exists. Register answers `409 email already registered` (`auth_handler.go:46`). | Dummy hash compare on unknown email. The registration message is a product trade-off; consider an email-based flow. |
| 10 | **Medium** | Password policy is only "8 characters" in register, accept-invite and reset (`auth_service.go:130,276,445`), no breached-password check, and the seeded Platform Admin password has no policy and no forced change (`SeedSuperAdmin`, `auth_service.go:326-354`). | One shared validator (P1); seeded admin must change password and enroll MFA (P5). |
| 11 | **Medium** | Go standard library 1.26.5 has 17 reachable vulnerabilities (fixed in 1.26.6), e.g. in `net/http`, `encoding/xml`, `encoding/asn1`; traces include `main.go:247`, `storage.go:83`, `database/mongo.go:18`, `email_service.go:151`. No third-party Go module vulnerability is called by the code. | Move to Go 1.26.6 (`go.mod`, Dockerfile image tag). |
| 12 | **Medium** | npm dependencies: web 8 high (axios, react-router, vite, follow-redirects, ...), mobile 6 high + 1 critical (`tar` via `@capacitor/cli`, a build-time tool), e2e 2 high (Playwright). Fixes exist for all. The critical one is a dev/build tool, not shipped to browsers. | `npm audit fix`, bump axios, react-router, vite, Playwright. |
| 13 | **Medium** | Beneficiary-list PDF downloads are not audited. Only upload, replace and remove produce audit entries (`program_list.go:152-221,261`); `DownloadList` (`program_handler.go:223`) logs nothing. | Audit every download (P6/P8). |
| 14 | **Medium** | Android build: `allowBackup="true"` (`AndroidManifest.xml:5`), cleartext and mixed content enabled (`capacitor.config.ts:8,12`), `minifyEnabled false` (`app/build.gradle:21`). | Turn all four off for release. |
| 15 | **Medium** | Container runs as root on `alpine:latest`, no `-trimpath`, no read-only filesystem (`backend/Dockerfile:16-37`). | Distroless/non-root, pinned base. |
| 16 | **Low** | Security headers are minimal: no `Strict-Transport-Security`, no CSP, no Permissions-Policy (`middleware/ratelimit.go:68-76`). Fine for a JSON API but the static apps need them at the host. | Set at Cloudflare/host; CSP report-only first. |
| 17 | **Low** | The jobs endpoint authenticates with a static header secret, constant-time compare (good: `jobs_handler.go:26-31`), but no timestamp, no replay protection. The route is rate limited 5/min and 404 when unset. Jobs are idempotent by design (CLAUDE.md), not re-verified here. | HMAC with timestamp and replay table (P7). |
| 18 | **Low** | Cross-tenant staff update answers 403, not 404 (`tenant_service.go:606-608`), confirming the id exists. | Return not-found. |
| 19 | **Low** | Search regexes are escaped (`QuoteMeta`) but unanchored, case-insensitive and have no length cap (`produce_repository.go:104,110`, `supply_repository.go:89`, `price_repository.go:76`). | Cap input length. |
| 20 | **Low** | `ForgotPassword` writes the requested email to the log when no user exists (`auth_service.go:399`); chi `Logger` logs full request URIs. | Mask personal data in logs (P6). |
| 21 | **Low** | CORS: with `CORS_ORIGINS` empty the API accepts localhost and private-LAN origins (`middleware/cors.go:21-33`); `render.yaml` leaves it `sync: false`, so a missing value in production would stay permissive. | Production startup check requires it. |
| 22 | **Low** | Startup check for secrets only requires `JWT_SECRET` ≥ 32 characters (`cmd/api/main.go:27`); placeholder values such as the `.env.example` text would pass, and the AI key and other secrets are not checked. | Production startup checks (P7). |

No Critical finding. Nothing found that lets one municipality read another's data through the code paths reviewed (see 2c), but that review was not exhaustive for every repository function (see "Not verified").

## 2. Findings by topic (a to n)

### a. Authentication
- bcrypt `DefaultCost` (10): `auth_service.go:384`. No cost upgrade on login.
- Password length: minimum 8 only; no maximum. Behavior for passwords over 72 bytes was not tested (x/crypto v0.54.0 is used).
- Login rate limiting: per IP only, see #1/#2. No account lockout, no `login_attempts`.
- Enumeration: see #9. Forgot-password returns a generic 200 (`auth_handler.go:99-121`) and ignores service errors, good.
- Reset: token is 32 random bytes from `crypto/rand`, hex, stored as SHA-256, 30 min expiry, TTL index (`auth_service.go:407-418`, `reset_token_repository.go`); not atomic (#4); sessions not revoked (#3); no "password changed" email.
- MFA: none (grep of the backend for totp/mfa finds nothing).

### b. JWT
- HS256 signing (`auth_service.go:378`). Verification accepts any `*jwt.SigningMethodHMAC` (`middleware/auth.go:56-59`), so alg `none` and non-HMAC algorithms are rejected; HS384/HS512 with the same secret would also be accepted (low risk).
- Secret ≥ 32 characters is enforced (`main.go:27`), from env. No `iss`/`aud`/`nbf` claims or checks. `exp`/`iat` set; lifetime 24 h default (`config.go`, `render.yaml:JWT_EXPIRY_HOURS 24`).
- Claims: `sub`, `role`, `exp`, `iat` only. Role in the token is trusted for its life; account status is rechecked with a 15 s cache.
- No refresh tokens, no revocation (#3).
- Storage: `localStorage` in web and mobile (#6); the AI stream also reads it from `localStorage` and sends it in a header (`web/src/api/ai.ts:55`), not in a query string (good).

### c. Tenant isolation
- Authorization pattern: handlers read the user id from the JWT context, services load the stored actor and call `authorize(actor, record.TenantID, perm)` (CLAUDE.md; seen in `tenant_service.go:593,606`, `program_list.go`, `chat_service.go`). The tenant is not taken from the request body in the code paths read (tenant, staff, programs, price, guide, profile services sampled).
- Repositories take no tenant/scope argument; scoping is the service's job. The collection access sits in 23 repository files plus `database/` (`grep Collection(`), so a missing check would be a service-level mistake. There is no automated test that every route is permission-guarded or that every query is tenant-scoped (P3).
- Public by design (no JWT): produce listings, supply products, programs list/detail, community posts (optional JWT), market prices, crops, locations, health. Reviewed as intended by CLAUDE.md.
- Chat: staff can read conversations that include any member of their tenant's team (shared inbox) by design (`chat_service.go:246-`).
- GridFS list download: checked per program through `canViewList` before streaming (`program_list.go:237-253`); GridFS object ids are not exposed directly.
- SSE: `/api/ai/chat` is behind `JWTAuth` and the service uses the stored actor; not exercised here.

### d. MongoDB injection
- No handler decodes request JSON into `bson.M`, `map[string]any` or `interface{}` for filters. The `map[string]interface{}` in `handler/` are response bodies only (`grep`). Service-built `bson.M` filters/updates use typed or validated values (`tenant_service.go:609`, `price_service.go:261`, `audit_service.go`).
- Regex: every `$regex` uses `regexp.QuoteMeta` (list in `grep`); see #19 for the missing length cap. No `$where`.
- `UserRepository.Update(ctx, id, map[string]interface{})` is called with fixed keys from services (`auth_service.go:297,463`).

### e. Input handling
- `json.NewDecoder(...).Decode` with no `DisallowUnknownFields` anywhere in the backend; `MaxBytesReader` only on some handlers (#8).
- Mass assignment: `RegisterRequest` has role (restricted to farmer/buyer/supplier in the service, `auth_service.go:135`) and no status/tenant fields; `UpdateProfileRequest` has no role/status/tenant fields (`models/user.go:128-152`). Tenant and approval status are set by the server. `staff.manage` cannot be given to staff: `NormalizePermissions` rejects it (`models/permissions.go:61-81`), so staff cannot hand out admin power.

### f. Invite and reset tokens
- `crypto/rand` is used (`auth_service.go:408`); `math/rand` is not imported in `backend/` (grep). Stored hashed (SHA-256); invite uses 72 h (CLAUDE.md); purpose separation invite vs reset in `FindByToken`.
- Single use is not atomic (#4). Resend deletes older tokens (`DeleteByUserID`). No revoke-invite endpoint was found.
- When Brevo fails the link is returned to the inviter (CLAUDE.md, `InviteResult`); this is not recorded anywhere.

### g. AI integration
- Keys: AES-256-GCM in `internal/secret`, key from `AI_KEY_ENCRYPTION_KEY`, ring with a previous key for rotation (`main.go:131-139`), write-only per CLAUDE.md. The cipher code itself was not re-read line by line (Not verified).
- Guarded client (`internal/netguard/netguard.go`): https only, no proxy, redirects disabled (`CheckRedirect`), resolved IP checked in the dialer `Control` (so DNS rebinding cannot swap the address), blocks loopback, private, link-local, CGNAT, multicast, ULA and IPv4-mapped forms; unit tests list these (including `::ffff:169.254.169.254`). No overall request timeout; response bodies are limited (4 MB decode, 64 KB drain: `internal/ai/provider.go:57,65`); there is a per-tenant daily token budget (`config.go AIMaxDailyTokens`).
- Rendering: `web/src/components/ai/Markdown.tsx` builds React elements, never HTML; links must be `http(s)`; images are not loaded. No `dangerouslySetInnerHTML` in `web/src` or `mobile/src` (grep).
- Tool permissions are enforced in Go per CLAUDE.md; not re-tested in this session.

### h. Daily jobs endpoint
See #17. Authentication is the `X-Jobs-Secret` header compared in constant time after hashing (`jobs_handler.go:26-31`). The GitHub workflow passes it from a repository secret (`.github/workflows/jobs.yml`).

### i. Seeding
- Platform Admin: created only if that email does not exist, never changes an existing password (`auth_service.go:326-354`); no forced password change, no MFA, no check on the password. Render keeps `SEED_ADMIN_PASSWORD` as a long-lived env var (`render.yaml`).
- Demo seed command: HTTP-only, refuses non-local APIs unless `-force` (CLAUDE.md "Demo data"); there is no `APP_ENV` production check.

### j. Uploads
- `/api/upload` (`upload_handler.go`): requires login, extension allow-list (jpg, jpeg, png, webp, gif, mp4, webm, mov, m4v, ogg), content sniffing must match the extension (`matchesExt`), SVG/HTML rejected, server-generated names (no client file name used in the path), 60 MB request cap and 10 MB for images. Images are not re-encoded, so EXIF/GPS and embedded data stay; no pixel limit. Public serving (#7). The PDF route is separate and checked (`program_handler.go:190`).
- Local path traversal: names are server-made, and `http.FileServer` cleans paths; no traversal found.

### k. Secrets and config
- `.env`/`.env.*` are git-ignored; only `*.env.example` files are tracked (`git ls-files`). A regex scan of the whole history for common key formats (MongoDB URIs with passwords, `xkeysib-`, `AKIA...`, `sk-...`, private-key headers) found no real secret; only placeholder lines and a dry-run script that generates a random secret. This is a partial check; gitleaks was not available (Not verified).
- A debug APK exists locally (`mobile/AgriConnect-debug.apk`) and is git-ignored (`mobile/*.apk`).
- Errors: handlers return the service error text to clients (`writeError(... err.Error())` in `auth_handler.go`), which is intentional for user messages; internal errors may leak wrapped text such as `fmt.Errorf("find programs: %w")` in some 500s (not exhaustively checked).

### l. Logging
chi `Logger` logs method and URI (query strings included) (`router.go:18`); `ForgotPassword` logs email (#20); reset links are not logged; no password or token logging found in the files read. No structured/masked logging.

### m. Client storage
- Phone app: Dexie tables `offlineQueue`, `financialCache`, `produceCache`, `pricesCache` hold request intent and cached lists; only the produce and financial caches are cleared by their own screens, not on logout (#5). Service worker caching: see #5. Web app stores the token in `localStorage`.
- Capacitor Android: see #14.

### n. Dependencies
- `govulncheck ./...` (backend): 17 standard-library vulnerabilities reachable (fixed in Go 1.26.6); 3 in imported packages and 8 in required modules that the code does not call.
- `npm audit`: web 21 (8 high), mobile 22 (6 high, 1 critical in `tar` through the Capacitor CLI), e2e 2 (high, Playwright). Direct packages affected: axios, react-router-dom, vite (web); @capacitor/cli, vite (mobile); @playwright/test (e2e). Fixes are available.

## 3. Route map (from `router/router.go`)

All routes also pass the global chain: `Logger, Recoverer, RequestID, RealIP, AuditMeta, SecurityHeaders, CORS`. "Scope" says where tenant/ownership is enforced; it is in the service layer for every governed route, not in a repository signature. JWT = `JWTAuth` (checks signature and that the account is active; the role comes from the token).

| Method and path | Auth / role middleware | Rate limit | Scope |
|---|---|---|---|
| GET `/api/health` | none | none | no data |
| POST `/api/auth/register, login, forgot-password, reset-password, accept-invite` | none | 20/min per IP (spoofable, #1) | n/a |
| `/api/platform/*` (overview, reports, tenants, tenants/{id}/*, invites/{id}/resend, ai/*, billing/plans/invoices, crops) | JWT + role `super_admin` | export 10/h, ai/test 10/min | platform-wide by design |
| `/api/tenant/*` (me, export, staff, invites, bulk invites) | JWT + `tenant_admin`/`lgu_staff`; `/ai/*` `tenant_admin` only | export 4/h, invites 30/min | tenant from stored actor + permission (`teamActor`) |
| `/api/billing/*` | JWT + `tenant_admin` | none | own tenant |
| `/api/ai/*` (status, consent, chat, conversations, actions) | JWT + any signed-in role; service decides staff/member mode | chat 60/min, actions 30/min | actor from storage; own conversations only |
| POST `/api/internal/jobs/run` | `X-Jobs-Secret`, 404 if unset | 5/min | system |
| `/api/admin/users/*` (list, approve, reject, suspend, unsuspend) | JWT + super_admin/staff/tenant_admin | none | `authorize` in service |
| `/api/audit-logs`, `/export` | JWT + super_admin/staff/tenant_admin | export 5/min | tenant filter in service |
| `/api/notifications/*` | JWT | none | own user |
| `/api/users/*` (me, {id}/public, photo, password, support-contacts) | JWT | none | own user; `public` limited by relationship |
| POST `/api/upload` | JWT | 30/min | per user file name |
| GET `/api/produce/listings[/{id}]`, `/api/supply/products[/{id}]` | none | none | marketplace is platform-wide |
| `/api/produce/*`, `/api/supply/*` writes and transactions/orders | JWT + role per route (farmer, buyer, supplier) | create 30/min | ownership/party checks in service |
| `/api/locations/*`, GET `/api/crops`, GET `/api/market-prices*` | none | locations 240/min | public data |
| `/api/crop-requests/*`, `/api/market-prices` writes | JWT + staff/admin roles | some | tenant from actor |
| `/api/price-watches/*` | JWT + member roles | none | own user |
| `/api/finances/*` | JWT + farmer | none | own user |
| `/api/programs` list/detail | none | none | public; list file gated by `canViewList` |
| `/api/programs` writes, applications, list upload/remove | JWT + roles | none | jurisdiction checks in service |
| `/api/guides/*` | JWT | writes 30-60/min | service decides by scope/tenant |
| `/api/community/*` | posts/comments reads optional JWT; rest JWT | some | own/author checks, blocks |
| `/api/lgu/dashboard` | JWT + staff/admin roles | none | tenant/region from actor |
| `/api/chat/*` | JWT | send 120/min | participant check (plus shared inboxes) |
| `/uploads/*` | none | none | no check (#7) |

## 4. Not verified
- Every repository function's filter and every service's `authorize` call (only samples read). The deny-by-default and cross-tenant proofs are planned for P3.
- AES-GCM implementation details and nonce handling in `internal/secret`; AgriBot tool permission checks and prompt-injection behavior (covered by existing tests, not re-run here).
- Behavior with passwords over 72 bytes; concurrency behavior of invite acceptance (read, not executed).
- Complete git history secret scan (gitleaks, gosec, staticcheck, Semgrep not installed; only a regex scan was run).
- Hosting facts: MongoDB authentication/TLS/network exposure, Render and Cloudflare settings, GitHub branch protection and Actions secrets.
- `mobile/dist/sw.js` was read for caching rules only; Dexie schema (`db` module) and offline queue contents were not opened.
- Error responses for every 500 path; JWT `jti`/clock-skew handling; Brevo failure paths beyond what is described above.
- Frontend XSS beyond the greps above (inline `href` values built from user data: `tel:` links and image URLs found; not tested with hostile values).
