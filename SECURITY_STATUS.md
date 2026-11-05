# Security status (final verification, P9)

Written 2026-11-05 at the end of the security hardening plan (`SECURITY_HARDENING_PLAN.md`, prompts P0 to P9). **Rule used throughout: nothing is marked Pass or Fixed without a command output or a test that passed in the run saved for this document.** Where I could not show that, the row says Partial, Open or Not verified and why. Anything that only a person can do (hosting, DNS, GitHub settings, legal steps) is in section 8, not claimed here.

How to read the evidence: "Go: `TestName`" is a Go test that printed `--- PASS` in `go test ./... -v` against a real MongoDB (419 tests passed, 0 failed, 0 skipped). "e2e: `spec`" is a Playwright spec of the full browser run (all specs passed, see section 1). Tool names are the versions CI runs.

## 1. Commands run at the final commit, and what they showed

| Command | Result |
|---|---|
| `go build ./... && go vet ./...` | clean |
| `go test ./... -v` (MongoDB 7, no `SKIP`) | 419 passed, 0 failed, 0 skipped |
| `go test -race ./...` | clean (no data race) |
| `govulncheck v1.9.0 ./...` | 0 vulnerabilities affect the code (1 advisory in the `x/crypto` module has no released fix and is not called) |
| `staticcheck v0.8.2 ./...` (config: only ST1005 off, see `backend/staticcheck.conf`) | clean |
| `gosec v2.30.0 ./...` | 0 issues; 15 findings are annotated in code with the reason |
| `npm audit --omit=dev` in `web/`, `mobile/`, `e2e/` | 0 vulnerabilities in what ships (details in finding 12 for the rest) |
| `tsc`, `oxlint --deny-warnings`, `npm run build` (web, phone) | clean |
| `check-emoji`, `check-close-buttons`, `check-no-danger`, `check-bundles` | all clean |
| `gitleaks 8.30.1` over all 116 commits (`.gitleaks.toml`, `.gitleaksignore`) | no leaks (two reviewed historic findings are listed in `.gitleaksignore`; see section 8) |
| `Semgrep 1.140.0` (golang, typescript, react, owasp-top-ten, secrets; the CI command) | 172 rules on 467 files: 0 findings |
| `Trivy 0.70.0` (the version CI's action installs), files (vuln, secret, misconfig) and the API image built from `backend/Dockerfile`, HIGH and CRITICAL, unfixed ignored, run at the final commit | both exit 0: nothing to report |
| Full Playwright run (`cd e2e && npm test`, web and phone projects, axe accessibility scans), at the final commit | **308 passed, 0 failed, 0 skipped** (9.2 minutes) |
| `go run ./cmd/admin verify-audit` on the e2e database after a full run (run during P9; not repeated after the later work, which added only two audit actions, `program.draft_delete` and the draft note on `program.create`) | all 8 chains intact, 624 of 624 entries chained (written under real traffic by the browser tests) |
| OWASP ZAP 2.17.0 baseline + active scans against the throwaway stack | see section 3 |
| Docker image: `docker image inspect` and a file listing | user 65532, no source or git files in it |


## 2. The 22 findings of the first audit (`SECURITY_AUDIT.md`), re-checked

Status words: **Fixed** = the cause is removed and a test or command above shows it; **Partially fixed** = part is done and shown, the rest is named in the note. Each row names the test that printed PASS in the saved run, or the browser spec that passed.

| # | Severity | Finding | Status | Where | Evidence | Note |
|---|---|---|---|---|---|---|
| 1 | High | Client IP spoofable, rate limits bypassable | **Fixed** | `middleware/clientip.go`, `middleware/ratelimit.go` | Go: `TestClientIPTrustsHeadersOnlyFromTrustedProxies`, `TestRateLimitCountsInTheSharedStore`, `TestProductionRefusesEveryBadSetting` | Forwarded headers are believed only from `TRUSTED_PROXIES`; production refuses to start without it. |
| 2 | High | No per-account brute-force protection or MFA | **Fixed** | `service/auth_service.go`, `service/mfa.go` | Go: `TestLoginLockout`, `TestLoginLockoutPerAddress`, `TestMFARequiredRoles`, `TestMFAEnrollmentAndSignIn`, `TestMFAVerifyIsRateLimitedAndTokensAreTyped`, `TestTOTPCodeWorksOnceEvenWhenUsedAtOnce`; e2e: `28-two-step` |  |
| 3 | High | 24-hour tokens, no revocation | **Fixed** | `middleware/auth.go`, `service/auth_sessions.go` | Go: `TestAccessTokenClaimsAreEnforced`, `TestTokenVersionAndSessionAreChecked`, `TestRefreshRotatesAndDetectsReuse`, `TestRevokingEndsEverySession`, `TestEveryAccountChangeEndsTheSessions`; e2e: `29-sessions` | 10-minute access tokens; a revoked session stops working within the 15-second per-process check cache (documented). |
| 4 | High | Reset and invite tokens not single-use under concurrency | **Fixed** | `repository/reset_token_repository.go` (`Claim`) | Go: `TestInviteLinkWorksOnceEvenWhenUsedTwiceAtOnce`, `TestResetLinkWorksOnceEvenWhenUsedTwiceAtOnce` |  |
| 5 | High | Phone app keeps data and caches API answers after sign-out | **Fixed** | `mobile/src/db/userData.ts`, `mobile/vite.config.ts` | e2e: `mobile/m6-sessions`; e2e: `mobile/m7-local-data` | No runtime cache of `/api/`; Dexie, saved feeds, cart and cached answers are cleared on sign-out and on a different person signing in. |
| 6 | Medium | Tokens in localStorage | **Fixed** | `web/src/api/index.ts`, `mobile/src/api/index.ts` | e2e: `29-sessions` | Access token in memory only; refresh token in an httpOnly cookie (web) or Keystore (Android). The spec asserts nothing is in local/session storage or IndexedDB. |
| 7 | Medium | `/uploads` public by URL | **Fixed** | `handler/private_file_handler.go`, `service/private_file.go`, `internal/privatefile` | Go: `TestPaymentPicturesAreSealedOwnedAndOfTheRightKind`, `TestPaymentPicturesAreUploadedPrivatelyAndOpenedOnlyWithAFreshSignedLink`, `TestProfileQRCodesMustBePrivatePicturesAndLeaveSigned`, `TestOrdersShowProofsOnlyAsSignedLinks`, `TestUploadsAreServedWithoutListing`, `TestUploadStoresACleanPictureUnderARandomName`; e2e: `17-payment-details` | Payment proofs and QR codes (the sensitive ones) are private pictures: sealed, opened only with a link that expires. Profile photos, listing and post pictures remain public by their random 128-bit address on purpose (no listing, re-encoded, SVG refused). |
| 8 | Medium | No body limits on auth endpoints, no server timeouts | **Fixed** | `handler/decode.go`, `cmd/api/main.go` | Go: `TestDecodeBodyIsTypedBoundedAndSingleValue`, `TestWriteTimeoutCanBeExtendedThroughTheMiddleware` | Bodies are size-capped (16 KB on sign-in routes); the server has header/read/write/idle timeouts (set in `main.go`; the AI stream extends its own). |
| 9 | Medium | E-mail enumeration (login timing, sign-up message) | **Fixed** | `service/auth_service.go` | Go: `TestUnknownEmailCostsAsMuchAsAWrongPassword`, `TestLoginLockout`, `TestSigningUpWithAnExistingAddressLooksLikeAnyOtherSignUp` | Sign-in and the lockout treat an unknown e-mail like a wrong password (same work, same message); sign-up answers the same for an address that already has an account and e-mails the owner. The password-reset request already answered the same for every address. |
| 10 | Medium | Weak password policy, seeded admin password | **Fixed** | `service/password.go`, `service/auth_service.go` | Go: `TestPasswordPolicy`, `TestWeakPasswordsAreRefusedEverywhere`, `TestHIBPCheckerSendsOnlyThePrefix`, `TestSeededAdminMustChangeItsPassword` |  |
| 11 | Medium | Go standard library vulnerabilities | **Fixed** | `backend/go.mod`, `backend/Dockerfile` | govulncheck v1.9.0 | Go 1.26.10; govulncheck: 0 vulnerabilities affect the code. |
| 12 | Medium | npm dependency vulnerabilities | **Partially fixed** | `web/`, `mobile/`, `e2e/` lock files | npm audit | Everything that ships to browsers and phones: 0 known vulnerabilities (`npm audit --omit=dev`). **Remaining, build-time only:** `@capacitor/cli` pulls `tar` (critical advisory about unpacking untrusted archives; the CLI only unpacks its own bundled templates), and Vite 5, Workbox and glob chains in the phone project (moderate). Forcing `tar` 7 breaks `cap sync` (tested and reverted); moving to Capacitor 7 and Vite 8 on the phone app is a separate piece of work. |
| 13 | Medium | Beneficiary-list downloads not audited | **Fixed** | `service/program_list.go` (`OpenList`) | Go: `TestListUploadReplaceRemove`, `TestAlertsForRepeatedReadingAndProbing` | Every opening is audited as `program.list_view`; 20 in an hour alerts the operator. |
| 14 | Medium | Android: backup, cleartext, minify | **Partially fixed** | `mobile/capacitor.config.ts`, `AndroidManifest.xml`, `data_extraction_rules.xml` | - | Backup and device transfer are excluded; plain http, mixed content and WebView debugging exist only in a `CAP_DEV=1` build. **Still open:** code shrinking (`minifyEnabled`) is off, and no APK was built here (no Android SDK), so the release settings are untested. |
| 15 | Medium | Container runs as root on alpine:latest | **Fixed** | `backend/Dockerfile` | Trivy 0.70.0 image scan; `docker image inspect` (user 65532) | Distroless, non-root (65532), pinned by digest, `-trimpath`; Trivy: 0 HIGH/CRITICAL. |
| 16 | Low | Security headers minimal | **Partially fixed** | `middleware/ratelimit.go` (`SecurityHeaders`), `web/public/_headers`, `mobile/public/_headers` | Go: `TestSecurityAndExposedHeaders`; OWASP ZAP 2.17.0 | The API sends HSTS, nosniff, frame denial, no-referrer, a restrictive CSP and `no-store`. The apps' CSP is **report-only** (inline styles remain) and the static headers are applied by the host, not by the local test server. |
| 17 | Low | Jobs endpoint: static secret, no replay protection | **Fixed** | `handler/jobs_handler.go` | Go: `TestSignedJobsRequests`; e2e: `12-billing` |  |
| 18 | Low | Cross-tenant staff update answers 403 | **Fixed** | `service/access.go` (`authorizeRecord`), `handler/chat_handler.go` | Go: `TestCrossTenantGovernanceIsDenied`, `TestConversationIdsThatAreNotYoursAllAnswerNotFound`; e2e: `30-tenant-isolation` | Another tenant's record answers 404; ZAP also found a conversation id answering 500 and confirming existence by 403, now 404. |
| 19 | Low | Search regex unanchored, no length cap | **Fixed** | `repository/search.go` | Go: `TestSearchTextIsLiteralAndShort`, `TestMarketSearchIsLiteralText` |  |
| 20 | Low | E-mail in logs, request URIs in logs | **Fixed** | `internal/logmask`, `middleware/requestlog.go` | Go: `TestMask`, `TestWriterMasksTheStandardLogger`, `TestRequestLogHidesAddressesAndKeepsFlush` |  |
| 21 | Low | CORS permissive when unset | **Fixed** | `config/production.go` | Go: `TestProductionRefusesEveryBadSetting`, `TestCORS` |  |
| 22 | Low | Only JWT_SECRET length checked at startup | **Fixed** | `config/production.go` | Go: `TestProductionRefusesEveryBadSetting`, `TestAGoodProductionConfigHasNoProblems` |  |

Summary: **19 Fixed, 3 Partially fixed (12, 14, 16), 0 Open.** The three partial ones are build-time npm advisories (12), the never-built Android release settings (14) and the report-only CSP plus host-applied headers (16).

## 3. OWASP ZAP (throwaway stack, Docker, then removed)

Targets: the API on :8091, the web app on :4181 and the phone app on :4182, started by `e2e/run-stack.mjs` with `E2E_HOLD` (kept up after the full browser run, stopped afterwards). ZAP 2.17.0 (`ghcr.io/zaproxy/zaproxy:stable`) ran as a daemon with `--network host`. The two apps were spidered (traditional and AJAX) with passive rules. The API has no OpenAPI file, so the 206 routes of `routes.golden` were requested through ZAP once per identity (a farmer, a municipal admin, the Platform Admin; real ids were substituted where the API could supply them), with the identity's bearer token added by a replacer rule, and each identity was **actively scanned** (default policy, 14 minutes each) on the first pass. Rate limits answered some requests with 429: that is the limits working.

**First pass (before the fixes below): 1,860 alerts, 0 High.**

| Risk | Alert | Where | Verdict |
|---|---|---|---|
| Medium | Content Security Policy header not set | static apps | Host configuration. The local `vite preview` server does not apply `_headers`; `web/dist/_headers` and `mobile/dist/_headers` exist in the build and carry a CSP (report-only, see finding 16), nosniff, frame denial and HSTS for Cloudflare Pages/Netlify. **Not verified on a real host.** |
| Medium | Missing anti-clickjacking header | static apps | Same: `X-Frame-Options: DENY` and `frame-ancestors 'none'` are in `_headers`. |
| Medium | Sub-resource integrity attribute missing | phone app | **Fixed:** the Google Fonts stylesheet was a third-party resource that cannot carry an integrity hash. Fonts are now bundled with both apps (no request to Google), and the CSP no longer allows Google hosts. |
| Low | X-Content-Type-Options missing | static apps | Same host-configuration verdict (`nosniff` is in `_headers`). |
| Low | Application error disclosure | API | **Fixed (real bug):** `GET /api/chat/conversations/<missing id>/messages` answered 500. Missing, invalid and other people's conversation ids now all answer 404 (also for send and mark-read, which silently answered 200). Tests: `TestConversationIdsThatAreNotYoursAllAnswerNotFound`, e2e `33`. |
| Low | Timestamp disclosure (Unix) | API and bundles | False positive: numeric codes and constants in the place data and minified code, not times. |
| Informational | User agent fuzzer (1,774), suspicious comments, modern web application | all | Noise; the one HTML comment that mentioned Google Fonts was removed. |

No SQL/NoSQL injection, cross-site scripting, path traversal, command injection, SSRF or authentication bypass was reported by the active scans for any of the three identities.

**Second pass (after the fixes, fresh stack, same method; a farmer and a tenant admin were actively scanned for 8 minutes each, the Platform Admin identity was not re-scanned): 1,448 alerts, 0 High.** The SRI alert and the 500 are gone and nothing new appeared. What remains is the static-host header group (CSP, anti-clickjacking, nosniff on the local preview server that ignores `_headers`), timestamp false positives and noise. Full alert lists were saved with the evidence (not in the repository).

## 4. Decisions you made in P9
| Question | Your answer | What was built |
|---|---|---|
| Payment proofs and QR codes were reachable by anyone holding the picture's address | Serve only to the two sides | They are private pictures now: sealed in the database (`private_files`), opened through `/api/files/<id>` only with a link that expires in 30 minutes and that every answer carries only to people who may see the record; only the person who uploaded a picture can attach it, and only for its purpose; staff cannot upload them; deletion removes them (`internal/privatefile`, `service/private_file.go`). Finding 7. |
| Sign-up said "email already registered" | Same answer for everyone | A sign-up with an existing address now looks like any other (pending approval, same work done) and e-mails the owner once a day. Finding 9. |

## 5. What was fixed or added during P9
- Refresh cookie is `Secure` always in production (it was `Secure` only when the request looked https, which behind a proxy that does not forward the header it would not). Test `TestRefreshCookieIsAlwaysHttpOnlyAndSecureInProduction`.
- API answers carry a Content-Security-Policy of `default-src 'none'; frame-ancestors 'none'`, and `Cache-Control: no-store` on `/api/` (`TestSecurityAndExposedHeaders`).
- Conversation ids: 404 for missing, invalid or other people's (the ZAP finding above).
- The two private-picture and sign-up changes above; fonts bundled; the audit-index failure is now loud (the unique `(chain, seq)` index protects the hash chain from forks; if it cannot be built the API logs an error).
- Private pictures are served only as PNG, JPEG or GIF (never SVG).
- Phone app: react-router 7 (npm advisories in what ships), and the committed Android Gradle files now include the Keystore secure-storage plugin (they had been generated before it was added; `cap sync` regenerates them).
- New attack tests: an RS256 header on a token signed with the shared secret (algorithm confusion), timing of an unknown e-mail against a wrong password, cookie flags behind a proxy, private-picture ownership/kind/expiry, conversation ids, duplicate sign-up.
- `scripts/check-bundles.mjs`, scanners and the other P7/P8 items were re-run at this commit (section 1).

## 6. Residual risk accepted in P9, and why
- **Build-time npm advisories** (finding 12): the Capacitor CLI's `tar` (critical, but only unpacks the CLI's own templates; forcing `tar` 7 breaks `cap sync`, which I tested and reverted) and the Vite 5/Workbox chain in the phone project. Nothing from them ships. Fix: checked after P9 (`npm view`): only `@capacitor/cli` 8 depends on a patched `tar` (^7.5.3; CLI 6 and 7 use tar 6). Capacitor 8 needs Node 22 or newer, a migrated Android project and a version of the secure-storage plugin built for it, and none of that can be built or tried here (no Android SDK), so it was not attempted. Do it on a machine with the Android SDK together with the first real Android build, then re-run `npx cap sync android` and `npm audit`. The advisory stays an accepted build-time risk until then; `npm audit --omit=dev` (what ships) is clean.
- **CSP of the apps is report-only** until real use shows what it would block (inline styles remain).
- **Android release build never run here** (no Android SDK); `minifyEnabled` is off.
- **ASVS row marked Fail (1):** V3.3.3 (the refresh cookie has no `__Host-` name prefix; its `/api/auth` path scope rules that out). Decided after P9 not to change it (see the row). V5.4.3 (virus scanning) was a Fail in P9 and is Partial since the ClamAV integration (tested against a fake daemon only).
- **Private picture links work for 30 minutes** for whoever holds them (like any signed link). A person who photographs a screen showing a QR code shows the QR code; that is the point of a QR code.


## 6b. Work added after P9, and how each part was checked
Everything here was built after the verification above and is covered by the commands in section 1 (run at the final commit). A row in section 10 changed only where a named test shows it.
- **Malware scanning of videos and beneficiary-list PDFs** (`internal/scan`, ClamAV `zINSTREAM`): fail closed (infected 422, scanner down or slow 503), production refuses to start without `VIRUS_SCAN_ADDR` (an address, or `off` on purpose). Evidence: Go `TestVideoGoesThroughTheScannerBeforeItIsKept`, `TestListUploadGoesThroughTheMalwareScanner`, `TestProductionRefusesEveryBadSetting`, and the `internal/scan` tests against a fake daemon (clean, infected, error reply, unreachable, slow); three mutations of the guards each made a test fail. **Not done: a run against a real ClamAV.** ASVS V5.4.3 is therefore Partial. V3.3.3 (cookie name prefix) was decided, not changed (see its row).
- **Program drafts** (`draft` status, `GET /api/programs/drafts`, publish through the status route, `DELETE /api/programs/{id}` for drafts only, `propose_program_draft` in AgriBot): a draft is invisible to every public route, to applicants, to members and to other municipalities. Evidence: Go `TestADraftIsInvisibleOutsideTheOwningTeam`, `TestADraftBeneficiaryListIsNotOpenToMembers`, `TestOnlyTheOwningTeamPublishesADraftAndItHasOneMove`, `TestPublishDraftIsConditionalAndScoped`, `TestDeletingADraft`, `TestDraftsNeedTheProgramsPermission`, `TestAProposedProgramDraftSavesNothingUntilConfirmedAndIsOnlyADraft` and the other `ai_program_draft_test.go` tests; e2e `34-program-drafts`. Seven mutations (public list, public fetch, list access, conditional publish, conditional delete, the draft's single move, confirm-publishes) each made a test fail.
- **Notifications on phones (Web Push)** (`service/push_service.go`, `/api/push/*`, phone switch, service worker): generic text only, known push services only, private networks refused, 5 devices a person, an address belongs to one person, sign-out removes the device. Evidence: Go `TestSubscribingValidatesTheDeviceAddressAndKeys`, `TestOnlyChatOrderAndPaymentNotificationsPushAndTheWordsAreGeneric`, `TestAPersonKeepsFiveDevicesAndAnAddressBelongsToOnePerson`, `TestPushGoesOnlyToApprovedAccountsAndBurstsSendOnce`, `TestADeviceThePushServiceForgotIsRemoved`, `TestTheRealSenderEncryptsToTheDeviceAndSignsWithVAPID` (decrypts the real payload as a device would), the export and deletion tests; e2e `35-push` and `mobile/m17-push`. Nine mutations each made a test fail. **Not done: a push through a real browser vendor's push service** (not reachable from a test); the phone spec replaces the browser's push API with a stand-in. The privacy notice is version 2 (draft, for counsel).
- **Phone marketplace and member AgriBot on the phone**: e2e `mobile/m8` to `m17`, including axe scans of the touched screens (they found and led to fixes of contrast and unnamed controls).
- **Flaky tests fixed by making them wait for what they read** (`15-sidebar-active`, the phone sign-out race in `m6-sessions`, the chat "earlier messages" step): the sign-out race was a real ordering bug in the app (the sign-in screen appeared before local data was erased) and is fixed in the app.

## 7. Known flaky tests
Two UI tests depend on timing and failed once each under load, then passed on re-run and in repeated runs: `21-community-ux` "a skeleton shows while the profile loads" (it needs to catch a 1.2-second loading state) and `26-screen-reader-tree` "a wrong password is announced" (once in three full runs; 15 of 15 repeats passed afterwards). One Go test failed once while Docker scanners were hammering the machine; I could not reproduce it in six clean runs and in two runs under artificial CPU load, and I did not capture its name. The final full run (308 tests) and the Go suite (419 tests) are green.

## 8. Open items that only you can do (nothing here was changed on any outside system)
1. **Rotate the leaked key.** `backend/.env.example` once held a real-looking `AI_KEY_ENCRYPTION_KEY` (commit `cc538d56`). Any environment that used that value must move to a new key (steps in `SECURITY_SETUP.md` section 0). gitleaks reports it as the only real historic finding (`.gitleaksignore`).
2. **Do the hosting, Cloudflare, MongoDB and GitHub setup** in `SECURITY_SETUP.md` (branch protection, secret scanning, the repository secrets, `ALERT_EMAIL_TO`, `JOBS_SECRET`, `TRUSTED_PROXIES`, MongoDB user without update/delete on `audit_logs`).
3. **Check the first CI run.** `.github/workflows/ci.yml` and `android.yml` were written and each step's command was run locally, but the workflows themselves have never run on GitHub (and the Android one needs the SDK and the signing secrets).
4. **Enforce the CSP** on the static host after watching its reports (finding 16), and confirm the `_headers` files are applied there (HSTS, nosniff, frame denial). I could only show they are in the built output.
5. **An outside penetration test**, scheduled before the first real municipality. This document is not a substitute: ZAP found no High issue, but it is an automated scanner.
6. **Legal and organisational:** appoint a Data Protection Officer, register with the National Privacy Commission, have counsel review `backend/internal/privacy/notice.txt` (a draft) and fill in the operator's name and the DPO's contact in it and in `INCIDENT_RESPONSE.md`.
7. **Android:** build a signed release once on a machine with the SDK and check `usesCleartextTraffic` is false; decide about code shrinking (`minifyEnabled`).

## 9. Not verified here (stated plainly)
TLS versions and certificates, HTTP-to-HTTPS redirects, request smuggling, hosting and database settings (they belong to Cloudflare, the host and MongoDB Atlas); the real Brevo e-mail delivery path (alerts, invitations, notices are tested up to the call); the Android release build; prototype pollution and hostile-value tests of client-side links; ZAP against a real deployment; the Platform Admin identity in the second ZAP pass. The 20 ASVS rows marked "Not verified" below say the same row by row.

## 10. ASVS 5.0.0, Level 1 and 2

Source of the requirement list: the official `OWASP/ASVS` repository, `5.0/docs_en/OWASP_Application_Security_Verification_Standard_5.0.0_en.csv` (release 5.0.0; 253 requirements at level 1 or 2; level 3 is not assessed). Statuses: Pass, Partial, Fail, N/A (the feature does not exist here), Not verified. **Every Pass names a Go test that passed in the saved run, a browser spec, or a command output.** A generator checked that each cited test name exists and printed PASS before this table was written; a Pass without evidence made it stop.

| Status | Count |
|---|---|
| Pass | 133 |
| Partial | 38 |
| Fail | 1 |
| N/A | 61 |
| Not verified | 20 |
| **Total (Level 1 and 2)** | **253** |

| Chapter | Pass | Partial | Fail | N/A | Not verified |
|---|---|---|---|---|---|
| V1 Encoding and Sanitization | 11 | 0 | 0 | 10 | 6 |
| V2 Validation and Business Logic | 5 | 6 | 0 | 0 | 0 |
| V3 Web Frontend Security | 10 | 6 | 1 | 1 | 1 |
| V4 API and Web Service | 2 | 0 | 0 | 6 | 2 |
| V5 File Handling | 5 | 3 | 0 | 1 | 0 |
| V6 Authentication | 26 | 3 | 0 | 4 | 2 |
| V7 Session Management | 11 | 4 | 0 | 2 | 1 |
| V8 Authorization | 6 | 1 | 0 | 0 | 0 |
| V9 Self-contained Tokens | 7 | 0 | 0 | 0 | 0 |
| V10 OAuth and OIDC | 0 | 0 | 0 | 29 | 0 |
| V11 Cryptography | 11 | 3 | 0 | 0 | 0 |
| V12 Secure Communication | 1 | 1 | 0 | 1 | 6 |
| V13 Configuration | 7 | 5 | 0 | 0 | 1 |
| V14 Data Protection | 9 | 0 | 0 | 0 | 0 |
| V15 Secure Coding and Architecture | 9 | 3 | 0 | 0 | 1 |
| V16 Security Logging and Error Handling | 13 | 3 | 0 | 0 | 0 |
| V17 WebRTC | 0 | 0 | 0 | 7 | 0 |


### V1 Encoding and Sanitization

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V1.1.1 | 2 | Verify that input is decoded or unescaped into a canonical form only once, it is only decoded when encoded dat… | Not verified | - | No review of where input is decoded or where output is encoded was done beyond the checks cited below. |
| V1.1.2 | 2 | Verify that the application performs output encoding and escaping either as a final step before being used by … | Not verified | - | No review of where input is decoded or where output is encoded was done beyond the checks cited below. |
| V1.2.1 | 1 | Verify that output encoding for an HTTP response, HTML document, or XML document is relevant for the context r… | Pass | scripts/check-no-danger.mjs; Semgrep 1.140.0; grep checks (greps.txt) | The UI renders text only: no dangerouslySetInnerHTML, innerHTML, eval or new Function in web/ or mobile/ source (grep) and the guard script runs in CI. |
| V1.2.2 | 1 | Verify that when dynamically building URLs, untrusted data is encoded according to its context (e.g., URL enco… | Not verified | - | URLs built from user data (tel: links, picture addresses) were not tested with hostile values; picture addresses are checked by TestOnlyOwnUploadsAreAcceptedAsPictureAddresses. |
| V1.2.3 | 1 | Verify that output encoding or escaping is used when dynamically building JavaScript content (including JSON),… | Pass | scripts/check-no-danger.mjs; Semgrep 1.140.0; grep checks (greps.txt) | The UI renders text only: no dangerouslySetInnerHTML, innerHTML, eval or new Function in web/ or mobile/ source (grep) and the guard script runs in CI. |
| V1.2.4 | 1 | Verify that data selection or database queries (e.g., SQL, HQL, NoSQL, Cypher) use parameterized queries, ORMs… | Pass | Go: `TestMarketSearchIsLiteralText`, `TestSearchTextIsLiteralAndShort`, `TestPriceListFiltersAreEscapedAndScoped`, `TestDecodeBodyIsTypedBoundedAndSingleValue`; e2e: `31-input-hardening`; gosec v2.30.0; Semgrep 1.140.0 | Filters are typed bson values; request bodies decode into typed structs, so an operator object is a 400; text search is escaped. |
| V1.2.5 | 1 | Verify that the application protects against OS command injection and that operating system calls use paramete… | N/A | grep checks (greps.txt) | The backend does not import os/exec (grep). |
| V1.2.6 | 2 | Verify that the application protects against LDAP injection vulnerabilities, or that specific security control… | N/A | - | No LDAP, XPath, LaTeX, JNDI or memcache in this system. |
| V1.2.7 | 2 | Verify that the application is protected against XPath injection attacks by using query parameterization or pr… | N/A | - | No LDAP, XPath, LaTeX, JNDI or memcache in this system. |
| V1.2.8 | 2 | Verify that LaTeX processors are configured securely (such as not using the "--shell-escape" flag) and an allo… | N/A | - | No LDAP, XPath, LaTeX, JNDI or memcache in this system. |
| V1.2.9 | 2 | Verify that the application escapes special characters in regular expressions (typically using a backslash) to… | Pass | Go: `TestSearchTextIsLiteralAndShort`, `TestMarketSearchIsLiteralText` | Search text goes through regexp.QuoteMeta (repository.QuoteSearch). |
| V1.3.1 | 1 | Verify that all untrusted HTML input from WYSIWYG editors or similar is sanitized using a well-known and secur… | N/A | scripts/check-no-danger.mjs | There is no rich-text, Markdown, CSS or XSL input from users: posts and comments are plain text. |
| V1.3.2 | 1 | Verify that the application avoids the use of eval() or other dynamic code execution features such as Spring E… | Pass | grep checks (greps.txt); Semgrep 1.140.0 | No eval or new Function in web/ or mobile/ source (grep). |
| V1.3.3 | 2 | Verify that data being passed to a potentially dangerous context is sanitized beforehand to enforce safety mea… | Not verified | - |  |
| V1.3.4 | 2 | Verify that user-supplied Scalable Vector Graphics (SVG) scriptable content is validated or sanitized to conta… | Pass | Go: `TestBombsAndImpostorsAreRefused` | An SVG upload is refused (media.Clean accepts only JPEG, PNG, GIF, WebP and re-encodes them); the case list in that test includes svg. |
| V1.3.5 | 2 | Verify that the application sanitizes or disables user-supplied scriptable or expression template language con… | N/A | scripts/check-no-danger.mjs | There is no rich-text, Markdown, CSS or XSL input from users: posts and comments are plain text. |
| V1.3.6 | 2 | Verify that the application protects against Server-side Request Forgery (SSRF) attacks, by validating untrust… | Pass | Go: `TestClientDoesNotFollowRedirectsOrUseAProxy`, `TestCustomAddressesAreGuardedAgainstInternalTargets`, `TestClientRefusesPrivateTargetsAtConnectTime`, `TestTheGuardedClientBlocksALoopbackProvider` (+1) | Outbound calls to AI providers go through internal/netguard: https only, no proxy, no redirects, private and metadata addresses refused at save and at connect. |
| V1.3.7 | 2 | Verify that the application protects against template injection attacks by not allowing templates to be built … | Not verified | - | E-mail bodies insert user values with html.EscapeString by reading, but no test covers it. |
| V1.3.8 | 2 | Verify that the application appropriately sanitizes untrusted input before use in Java Naming and Directory In… | N/A | - | No LDAP, XPath, LaTeX, JNDI or memcache in this system. |
| V1.3.9 | 2 | Verify that the application sanitizes content before it is sent to memcache to prevent injection attacks. | N/A | - | No LDAP, XPath, LaTeX, JNDI or memcache in this system. |
| V1.3.10 | 2 | Verify that format strings which might resolve in an unexpected or malicious way when used are sanitized befor… | Not verified | - |  |
| V1.3.11 | 2 | Verify that the application sanitizes user input before passing to mail systems to protect against SMTP or IMA… | N/A | - | Mail goes out through the Brevo HTTPS API as JSON, not through SMTP or IMAP commands built from input. |
| V1.4.1 | 2 | Verify that the application uses memory-safe string, safer memory copy and pointer arithmetic to detect or pre… | Pass | go test -race ./...; go build + go vet | Go is memory-safe, no unsafe or cgo in the backend (grep); go vet and the race detector are clean. |
| V1.4.2 | 2 | Verify that sign, range, and input validation techniques are used to prevent integer overflows. | Pass | gosec v2.30.0 | gosec G115 (integer conversion overflow) reports 0 issues; the places it flagged were fixed or clamped. |
| V1.4.3 | 2 | Verify that dynamically allocated memory and resources are released, and that references or pointers to freed … | Pass | go test -race ./...; go build + go vet | Go is memory-safe, no unsafe or cgo in the backend (grep); go vet and the race detector are clean. |
| V1.5.1 | 1 | Verify that the application configures XML parsers to use a restrictive configuration and that unsafe features… | N/A | grep checks (greps.txt) | No XML parsing in the backend (grep for encoding/xml). |
| V1.5.2 | 2 | Verify that deserialization of untrusted data enforces safe input handling, such as using an allowlist of obje… | Pass | Go: `TestDecodeBodyIsTypedBoundedAndSingleValue`, `TestUnknownFieldsAreLoggedThenRefusedWhenStrict`; e2e: `31-input-hardening` | Only typed JSON; one value; size-capped; unknown fields refused when STRICT_JSON is on (log-only in the first release, by decision). |

### V2 Validation and Business Logic

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V2.1.1 | 1 | Verify that the application's documentation defines input validation rules for how to check the validity of da… | Partial | - | Limits and rules are written down in CLAUDE.md and the plan files, not in one input-validation document. |
| V2.1.2 | 2 | Verify that the application's documentation defines how to validate the logical and contextual consistency of … | Partial | - | Limits and rules are written down in CLAUDE.md and the plan files, not in one input-validation document. |
| V2.1.3 | 2 | Verify that expectations for business logic limits and validations are documented, including both per-user and… | Partial | - | Limits and rules are written down in CLAUDE.md and the plan files, not in one input-validation document. |
| V2.2.1 | 1 | Verify that input is validated to enforce business or functional expectations for that input. This should eith… | Pass | Go: `TestRegisterRejectsBadInput`, `TestNormalizePhone`, `TestWeakPasswordsAreRefusedEverywhere`, `TestOrdersRejectBadPaymentMethodsAndNegativeQuantities` (+3) | Validation is in the service layer, on the server, by allow-list (enums, PSGC codes, E.164 numbers). |
| V2.2.2 | 1 | Verify that the application is designed to enforce input validation at a trusted service layer. While client-s… | Pass | Go: `TestRegisterRejectsBadInput`, `TestNormalizePhone`, `TestWeakPasswordsAreRefusedEverywhere`, `TestOrdersRejectBadPaymentMethodsAndNegativeQuantities` (+3) | Validation is in the service layer, on the server, by allow-list (enums, PSGC codes, E.164 numbers). |
| V2.2.3 | 2 | Verify that the application ensures that combinations of related data items are reasonable according to the pr… | Partial | Go: `TestInvitedBarangayMustBelongToTheMunicipality`, `TestProfilePlaceChangesOnlyByCode` | Some combined checks exist (barangay inside the municipality); there is no list of all of them. |
| V2.3.1 | 1 | Verify that the application will only process business logic flows for the same user in the expected sequentia… | Pass | Go: `TestSupplyOrderStatusFollowsTheMachine`, `TestTransitionTable`, `TestEveryTransitionIsAppliedAuditedAndTold`, `TestProducePaymentStatusRules` | Orders and accounts follow one transition table each. |
| V2.3.2 | 2 | Verify that business logic limits are implemented per the application's documentation to avoid business logic … | Partial | Go: `TestLimits`, `TestFollowLimitAndOwnership`, `TestCropRequestDailyLimitIsPerMunicipality`, `TestOnlyThreeActionsWaitAtOnce` | Many per-user and per-municipality limits exist and are tested; a complete list against a document was not made. |
| V2.3.3 | 2 | Verify that transactions are being used at the business logic level such that either a business logic operatio… | Partial | - | MongoDB is used without multi-document transactions; steps are ordered and use conditional updates, so a failure between two writes can leave a half-finished business operation (for example an account anonymized in steps; it is re-run by the daily job). |
| V2.3.4 | 2 | Verify that business logic level locking mechanisms are used to ensure that limited quantity resources (such a… | Pass | Go: `TestSeatsAreReservedAtomically`, `TestUnlimitedSeatsStillCount`, `TestSupplyOrderCancelRulesAndStock`, `TestInvoiceNumbersAreUniqueUnderConcurrency` (+1) | Seats, stock, invoice numbers and account decisions use atomic conditional updates. |
| V2.4.1 | 2 | Verify that anti-automation controls are in place to protect against excessive calls to application functions … | Pass | Go: `TestRateLimit`, `TestRateLimitCountsInTheSharedStore`, `TestLoginLockout`, `TestLoginLockoutPerAddress` (+2) | Rate limits on sign-in, reset e-mails, uploads, orders, chat, exports; counted in the database so they hold across instances. |

### V3 Web Frontend Security

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V3.2.1 | 1 | Verify that security controls are in place to prevent browsers from rendering content or functionality in HTTP… | Pass | Go: `TestSecurityAndExposedHeaders`, `TestUploadsAreServedWithoutListing` | nosniff and a restrictive CSP on every API response; uploads are re-encoded pictures with their own type. |
| V3.2.2 | 1 | Verify that content intended to be displayed as text, rather than rendered as HTML, is handled using safe rend… | Pass | scripts/check-no-danger.mjs; grep checks (greps.txt) | Text is rendered by React as text; the guard script and a grep find no raw HTML sinks. |
| V3.3.1 | 1 | Verify that cookies have the 'Secure' attribute set, and if the '\__Host-' prefix is not used for the cookie n… | Partial | Go: `TestRefreshCookieIsAlwaysHttpOnlyAndSecureInProduction` | The refresh cookie is Secure (always in production) but has no __Secure- or __Host- name prefix. |
| V3.3.2 | 2 | Verify that each cookie's 'SameSite' attribute value is set according to the purpose of the cookie, to limit e… | Pass | Go: `TestRefreshCookieIsAlwaysHttpOnlyAndSecureInProduction` | SameSite=Lax for the refresh cookie, which is only sent to /api/auth. |
| V3.3.3 | 2 | Verify that cookies have the '__Host-' prefix for the cookie name unless they are explicitly designed to be sh… | Fail | - | No __Host- prefix: the cookie is scoped to the path /api/auth, which __Host- forbids. Decision (after P9): not changed. A `__Secure-` or `__Host-` name makes browsers refuse the cookie over plain http, which the local and test setups use, and the narrow path is the stronger control. Accepted, not fixed. |
| V3.3.4 | 2 | Verify that if the value of a cookie is not meant to be accessible to client-side scripts (such as a session t… | Pass | Go: `TestRefreshCookieIsAlwaysHttpOnlyAndSecureInProduction` | HttpOnly; the access token lives in memory only. |
| V3.4.1 | 1 | Verify that a Strict-Transport-Security header field is included on all responses to enforce an HTTP Strict Tr… | Partial | Go: `TestSecurityAndExposedHeaders`; OWASP ZAP 2.17.0 | The API sends Strict-Transport-Security on every response; the static apps get it from web/public/_headers and mobile/public/_headers on the host, which the local test server does not apply. |
| V3.4.2 | 1 | Verify that the Cross-Origin Resource Sharing (CORS) Access-Control-Allow-Origin header field is a fixed value… | Pass | Go: `TestCORS`, `TestCredentialsOnlyForListedOrigins` | Allow-list of origins; credentials only for listed ones; production refuses an empty list or a wildcard (TestProductionRefusesEveryBadSetting). |
| V3.4.3 | 2 | Verify that HTTP responses include a Content-Security-Policy response header field which defines directives to… | Partial | Go: `TestSecurityAndExposedHeaders` | The API sends default-src 'none'. The apps' CSP is report-only (inline styles remain) until it is enforced on the host. |
| V3.4.4 | 2 | Verify that all HTTP responses contain an 'X-Content-Type-Options: nosniff' header field. This instructs brows… | Pass | Go: `TestSecurityAndExposedHeaders` |  |
| V3.4.5 | 2 | Verify that the application sets a referrer policy to prevent leakage of technically sensitive data to third-p… | Pass | Go: `TestSecurityAndExposedHeaders` | API: no-referrer. Static apps: strict-origin-when-cross-origin in _headers. |
| V3.4.6 | 2 | Verify that the web application uses the frame-ancestors directive of the Content-Security-Policy header field… | Partial | Go: `TestSecurityAndExposedHeaders` | API: frame-ancestors 'none' and X-Frame-Options DENY. The apps' CSP (with frame-ancestors) is report-only; X-Frame-Options DENY is enforced in _headers. |
| V3.5.1 | 1 | Verify that, if the application does not rely on the CORS preflight mechanism to prevent disallowed cross-orig… | Pass | Go: `TestRequireIntent`, `TestCredentialsOnlyForListedOrigins`, `TestCORS` | The API authenticates with an Authorization header; the only cookie-authenticated routes (refresh, logout) require a custom header and an allowed Origin. |
| V3.5.2 | 1 | Verify that, if the application relies on the CORS preflight mechanism to prevent disallowed cross-origin use … | Pass | Go: `TestRequireIntent`, `TestCredentialsOnlyForListedOrigins`, `TestCORS` | The API authenticates with an Authorization header; the only cookie-authenticated routes (refresh, logout) require a custom header and an allowed Origin. |
| V3.5.3 | 1 | Verify that HTTP requests to sensitive functionality use appropriate HTTP methods such as POST, PUT, PATCH, or… | Partial | - | State-changing routes use POST, PUT or DELETE (routes.golden); GET handlers were not each checked for side effects. |
| V3.5.4 | 2 | Verify that separate applications are hosted on different hostnames to leverage the restrictions provided by s… | Not verified | - | Planned as separate hostnames (app., m., api.) in SECURITY_SETUP.md; not deployed. |
| V3.5.5 | 2 | Verify that messages received by the postMessage interface are discarded if the origin of the message is not t… | N/A | grep checks (greps.txt) | No postMessage handlers in web/ or mobile/ source (grep). |
| V3.7.1 | 2 | Verify that the application only uses client-side technologies which are still supported and considered secure… | Pass | npm audit (3 projects) | Current frameworks only; no known vulnerability in the dependencies that ship to browsers (npm audit --omit=dev). |
| V3.7.2 | 2 | Verify that the application will only automatically redirect the user to a different hostname or domain (which… | Partial | grep checks (greps.txt) | The API never redirects (no http.Redirect). One client-side redirect to /login exists on the same origin; others use the router. |

### V4 API and Web Service

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V4.1.1 | 1 | Verify that every HTTP response with a message body contains a Content-Type header field that matches the actu… | Pass | Go: `TestUploadsAreServedWithoutListing`, `TestSecurityAndExposedHeaders` | JSON answers set application/json; pictures, PDFs and exports set their types; uploads are served as files only. |
| V4.1.2 | 2 | Verify that only user-facing endpoints (intended for manual web-browser access) automatically redirect from HT… | Not verified | - | HTTP to HTTPS redirection is done at Cloudflare/the host (SECURITY_SETUP.md), not by the API. |
| V4.1.3 | 2 | Verify that any HTTP header field used by the application and set by an intermediary layer, such as a load bal… | Pass | Go: `TestClientIPTrustsHeadersOnlyFromTrustedProxies`, `TestRequestIDIsEchoedAndNeverTakenFromAHostileHeader` | Forwarded headers are believed only from TRUSTED_PROXIES (required in production); the request id from the client is kept only if it is a plain token. |
| V4.2.1 | 2 | Verify that all application components (including load balancers, firewalls, and application servers) determin… | Not verified | - | Request smuggling depends on the proxy chain (Cloudflare and the host); not tested. |
| V4.3.1 | 2 | Verify that a query allowlist, depth limiting, amount limiting, or query cost analysis is used to prevent Grap… | N/A | - | No GraphQL. |
| V4.3.2 | 2 | Verify that GraphQL introspection queries are disabled in the production environment unless the GraphQL API is… | N/A | - | No GraphQL. |
| V4.4.1 | 1 | Verify that WebSocket over TLS (WSS) is used for all WebSocket connections. | N/A | - | No WebSockets; the AI chat uses server-sent events over the same authenticated HTTP request. |
| V4.4.2 | 2 | Verify that, during the initial HTTP WebSocket handshake, the Origin header field is checked against a list of… | N/A | - | No WebSockets; the AI chat uses server-sent events over the same authenticated HTTP request. |
| V4.4.3 | 2 | Verify that, if the application's standard session management cannot be used, dedicated tokens are being used … | N/A | - | No WebSockets; the AI chat uses server-sent events over the same authenticated HTTP request. |
| V4.4.4 | 2 | Verify that dedicated WebSocket session management tokens are initially obtained or validated through the prev… | N/A | - | No WebSockets; the AI chat uses server-sent events over the same authenticated HTTP request. |

### V5 File Handling

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V5.1.1 | 2 | Verify that the documentation defines the permitted file types, expected file extensions, and maximum size (in… | Partial | - | Types and sizes are in code and CLAUDE.md (PROGRAM_LIST_MAX_MB, 40-megapixel cap, 60 MB video); no separate document. |
| V5.2.1 | 1 | Verify that the application will only accept files of a size which it can process without causing a loss of pe… | Pass | Go: `TestListUploadValidation`, `TestUploadValidation`, `TestBombsAndImpostorsAreRefused` | Size limits on pictures, videos and beneficiary PDFs; decompression bombs refused. |
| V5.2.2 | 1 | Verify that when the application accepts a file, either on its own or within an archive such as a zip file, it… | Pass | Go: `TestUploadValidation`, `TestBombsAndImpostorsAreRefused`, `TestListUploadValidation` | The type is checked from the bytes, not the name or Content-Type. |
| V5.2.3 | 2 | Verify that the application checks compressed files (e.g., zip, gz, docx, odt) against maximum allowed uncompr… | N/A | - | No archives are accepted from users. |
| V5.3.1 | 1 | Verify that files uploaded or generated by untrusted input and stored in a public folder, are not executed as … | Pass | Go: `TestUploadsAreServedWithoutListing`, `TestUploadStoresACleanPictureUnderARandomName` | Only re-encoded pictures and videos are stored; /uploads is served as files by Go (nothing executes). |
| V5.3.2 | 1 | Verify that when the application creates file paths for file operations, instead of user-submitted filenames, … | Pass | Go: `TestUploadStoresACleanPictureUnderARandomName`, `TestLocalStorageOnlyWritesPlainFileNamesAndNeverOverwrites` | Stored names are 128 random bits; plain file names only. |
| V5.4.1 | 2 | Verify that the application validates or ignores user-submitted filenames, including in a JSON, JSONP, or URL … | Pass | Go: `TestUploadStoresACleanPictureUnderARandomName`, `TestLocalStorageOnlyWritesPlainFileNamesAndNeverOverwrites` | The user's file name is ignored for storage. |
| V5.4.2 | 2 | Verify that file names served (e.g., in HTTP response header fields or email attachments) are encoded or sanit… | Partial | Go: `TestListUploadReplaceRemove` | The beneficiary PDF's name is cleaned and sent through mime.FormatMediaType; other file names are not user-chosen. |
| V5.4.3 | 2 | Verify that files obtained from untrusted sources are scanned by antivirus scanners to prevent serving of know… | Partial | Go: `TestVideoGoesThroughTheScannerBeforeItIsKept`, `TestListUploadGoesThroughTheMalwareScanner`, `TestProductionRefusesEveryBadSetting`; scan package tests against a fake clamd (`internal/scan`) | Videos and beneficiary-list PDFs go through a ClamAV daemon (`VIRUS_SCAN_ADDR`), fail closed, and production refuses to start without a choice. Partial because it has only been run against a fake daemon here, never a real ClamAV, and a deployment may choose `off`. Pictures are re-encoded. |

### V6 Authentication

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V6.1.1 | 1 | Verify that application documentation defines how controls such as rate limiting, anti-automation, and adaptiv… | Pass | Go: `TestLoginLockout`, `TestLoginLockoutPerAddress`, `TestRateLimit` | Lockout and rate limits are documented in CLAUDE.md and SECURITY_HARDENING_PLAN.md. |
| V6.1.2 | 2 | Verify that a list of context-specific words is documented in order to prevent their use in passwords. The lis… | Pass | Go: `TestPasswordPolicy` | A password may not contain the person's e-mail part or name. |
| V6.1.3 | 2 | Verify that, if the application includes multiple authentication pathways, these are all documented together w… | Partial | - | Pathways: password, invitation link, reset link, two-step code, recovery code, refresh cookie. They are described in CLAUDE.md; there is no single document. |
| V6.2.1 | 1 | Verify that user set passwords are at least 8 characters in length although a minimum of 15 characters is stro… | Pass | Go: `TestPasswordPolicy` | At least 12 characters (the standard asks for 8, recommends 15). |
| V6.2.2 | 1 | Verify that users can change their password. | Pass | Go: `TestEveryAccountChangeEndsTheSessions`, `TestMustChangePasswordLimitsWhatCanBeDone` | Change needs the current password; e2e covers it. |
| V6.2.3 | 1 | Verify that password change functionality requires the user's current and new password. | Pass | Go: `TestEveryAccountChangeEndsTheSessions`, `TestMustChangePasswordLimitsWhatCanBeDone` | Change needs the current password; e2e covers it. |
| V6.2.4 | 1 | Verify that passwords submitted during account registration or password change are checked against an availabl… | Pass | Go: `TestHIBPCheckerSendsOnlyThePrefix`, `TestPasswordPolicyFailsOpen`, `TestWeakPasswordsAreRefusedEverywhere` | Pwned Passwords range check (5-character prefix only). It fails open if the service is down, by decision. |
| V6.2.5 | 1 | Verify that passwords of any composition can be used, without rules limiting the type of characters permitted.… | Pass | Go: `TestPasswordPolicy` | No composition rules; length, breached list and context words only. |
| V6.2.6 | 1 | Verify that password input fields use type=password to mask the entry. Applications may allow the user to temp… | Not verified | - | Password inputs are type=password and paste is not blocked by reading the code; not tested. |
| V6.2.7 | 1 | Verify that "paste" functionality, browser password helpers, and external password managers are permitted. | Not verified | - | Password inputs are type=password and paste is not blocked by reading the code; not tested. |
| V6.2.8 | 1 | Verify that the application verifies the user's password exactly as received from the user, without any modifi… | Pass | Go: `TestPasswordPolicy` | Passwords up to 72 bytes (bcrypt's limit) are accepted and verified as received; longer ones are refused with a clear message instead of being silently truncated. 64 characters of ASCII are allowed. |
| V6.2.9 | 2 | Verify that passwords of at least 64 characters are permitted. | Pass | Go: `TestPasswordPolicy` | Passwords up to 72 bytes (bcrypt's limit) are accepted and verified as received; longer ones are refused with a clear message instead of being silently truncated. 64 characters of ASCII are allowed. |
| V6.2.10 | 2 | Verify that a user's password stays valid until it is discovered to be compromised or the user rotates it. The… | Pass | Go: `TestSeededAdminMustChangeItsPassword` | No expiry rule exists for passwords except the first Platform Admin's forced change; see TestSeededAdminMustChangeItsPassword. |
| V6.2.11 | 2 | Verify that the documented list of context specific words is used to prevent easy to guess passwords being cre… | Pass | Go: `TestPasswordPolicy` | A password may not contain the person's e-mail part or name. |
| V6.2.12 | 2 | Verify that passwords submitted during account registration or password changes are checked against a set of b… | Pass | Go: `TestHIBPCheckerSendsOnlyThePrefix`, `TestPasswordPolicyFailsOpen`, `TestWeakPasswordsAreRefusedEverywhere` | Pwned Passwords range check (5-character prefix only). It fails open if the service is down, by decision. |
| V6.3.1 | 1 | Verify that controls to prevent attacks such as credential stuffing and password brute force are implemented a… | Pass | Go: `TestLoginLockout`, `TestLoginLockoutPerAddress`, `TestSuccessfulLoginClearsAccountFailures`, `TestMFAVerifyIsRateLimitedAndTokensAreTyped` | Per account and per address lockout; unknown e-mails lock the same way. |
| V6.3.2 | 1 | Verify that default user accounts (e.g., "root", "admin", or "sa") are not present in the application or are d… | Pass | Go: `TestSeededAdminMustChangeItsPassword`, `TestSeedSuperAdminSkipsWithoutCredentials` | No default account: the first Platform Admin comes from the environment, must change the password at first sign-in, and the seed refuses to run when one exists. |
| V6.3.3 | 2 | Verify that either a multi-factor authentication mechanism or a combination of single-factor authentication me… | Pass | Go: `TestMFARequiredRoles`, `TestMFAEnrollmentAndSignIn`, `TestPrivilegedAccountsFailClosedWithoutTheKey`; e2e: `28-two-step` | Two-step sign-in is required for the Platform Admin, municipal admins and staff with sensitive permissions; optional for members. |
| V6.3.4 | 2 | Verify that, if the application includes multiple authentication pathways, there are no undocumented pathways … | Partial | - | Pathways: password, invitation link, reset link, two-step code, recovery code, refresh cookie. They are described in CLAUDE.md; there is no single document. |
| V6.4.1 | 1 | Verify that system generated initial passwords or activation codes are securely randomly generated, follow the… | Pass | Go: `TestInviteLinkWorksOnceEvenWhenUsedTwiceAtOnce`, `TestExpiredAndResentLinksAreRefused` | Invitation links are 32 random bytes, stored hashed, single-use, expiring. |
| V6.4.2 | 1 | Verify that password hints or knowledge-based authentication (so-called "secret questions") are not present. | Pass | grep checks (greps.txt) | No password hint or secret-question field exists in the models (grep). |
| V6.4.3 | 2 | Verify that a secure process for resetting a forgotten password is implemented, that does not bypass any enabl… | Pass | Go: `TestResetLinkWorksOnceEvenWhenUsedTwiceAtOnce`, `TestEveryAccountChangeEndsTheSessions`, `TestPasswordResetEmailsAreLimitedPerAddress` | A reset does not remove two-step sign-in; it ends all sessions. |
| V6.4.4 | 2 | Verify that if a multi-factor authentication factor is lost, evidence of identity proofing is performed at the… | Partial | Go: `TestBreakGlass` | A lost second factor for a Platform Admin is reset from the server shell (audited); for others a recovery code is used or an administrator resets; there is no documented identity-proofing procedure. |
| V6.5.1 | 2 | Verify that lookup secrets, out-of-band authentication requests or codes, and time-based one-time passwords (T… | Pass | Go: `TestTOTPCodeWorksOnceEvenWhenUsedAtOnce`, `TestRecoveryCodesWorkOnce`, `TestResetLinkWorksOnceEvenWhenUsedTwiceAtOnce` | Codes and links work once. |
| V6.5.2 | 2 | Verify that, when being stored in the application's backend, lookup secrets with less than 112 bits of entropy… | Pass | Go: `TestRecoveryCodesWorkOnce`, `TestSealOpenRoundTripAndBinding` | Recovery codes are stored as SHA-256 hashes; TOTP seeds are AES-GCM sealed. |
| V6.5.3 | 2 | Verify that lookup secrets, out-of-band authentication code, and time-based one-time password seeds, are gener… | Pass | go build + go vet | CI refuses math/rand in non-test code; seeds and tokens use crypto/rand. |
| V6.5.4 | 2 | Verify that lookup secrets and out-of-band authentication codes have a minimum of 20 bits of entropy (typicall… | Pass | Go: `TestRecoveryCodesWorkOnce` | Recovery codes and links carry well over 20 bits. |
| V6.5.5 | 2 | Verify that out-of-band authentication requests, codes, or tokens, as well as time-based one-time passwords (T… | Pass | Go: `TestExpiredAndResentLinksAreRefused`, `TestTOTPCodeWorksOnceEvenWhenUsedAtOnce` | Links expire (72 hours for invitations, 30 minutes for reset); TOTP codes accept one 30-second step. |
| V6.6.1 | 2 | Verify that authentication mechanisms using the Public Switched Telephone Network (PSTN) to deliver One-time P… | N/A | - | No SMS or voice one-time passwords. |
| V6.6.2 | 2 | Verify that out-of-band authentication requests, codes, or tokens are bound to the original authentication req… | Pass | Go: `TestMFAVerifyIsRateLimitedAndTokensAreTyped`, `TestTwoStepTokensDoNotOpenOrdinaryRoutes` | The code is accepted only with the challenge token from the password step. |
| V6.6.3 | 2 | Verify that a code based out-of-band authentication mechanism is protected against brute force attacks by usin… | Pass | Go: `TestMFAVerifyIsRateLimitedAndTokensAreTyped` | The code step shares the lockout counters. |
| V6.8.1 | 2 | Verify that, if the application supports multiple identity providers (IdPs), the user's identity cannot be spo… | N/A | - | No external identity providers or SAML. |
| V6.8.2 | 2 | Verify that the presence and integrity of digital signatures on authentication assertions (for example on JWTs… | Pass | Go: `TestAccessTokenClaimsAreEnforced` | Token signature, algorithm, issuer, audience and times are verified on every request. |
| V6.8.3 | 2 | Verify that SAML assertions are uniquely processed and used only once within the validity period to prevent re… | N/A | - | No external identity providers or SAML. |
| V6.8.4 | 2 | Verify that, if an application uses a separate Identity Provider (IdP) and expects specific authentication str… | N/A | - | No external identity providers or SAML. |

### V7 Session Management

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V7.1.1 | 2 | Verify that the user's session inactivity timeout and absolute maximum session lifetime are documented, are ap… | Partial | - | Lifetimes are in CLAUDE.md (10-minute access token; 14-day member and 12-hour staff refresh sessions; staff signed out after 30 minutes idle in the web app). There is no rule limiting parallel sessions, and none is documented. |
| V7.1.2 | 2 | Verify that the documentation defines how many concurrent (parallel) sessions are allowed for one account as w… | Partial | - | Lifetimes are in CLAUDE.md (10-minute access token; 14-day member and 12-hour staff refresh sessions; staff signed out after 30 minutes idle in the web app). There is no rule limiting parallel sessions, and none is documented. |
| V7.1.3 | 2 | Verify that all systems that create and manage user sessions as part of a federated identity management ecosys… | N/A | - | No federated identity or single sign-on. |
| V7.2.1 | 1 | Verify that the application performs all session token verification using a trusted, backend service. | Pass | Go: `TestAccessTokenClaimsAreEnforced`, `TestTokenVersionAndSessionAreChecked`, `TestJWTAuth` | Every request is verified by the backend, including the account state and the session. |
| V7.2.2 | 1 | Verify that the application uses either self-contained or reference tokens that are dynamically generated for … | Pass | Go: `TestAccessTokenClaimsAreEnforced`, `TestRefreshRotatesAndDetectsReuse` | Short self-contained access token plus a database-backed refresh session. |
| V7.2.3 | 1 | Verify that if reference tokens are used to represent user sessions, they are unique and generated using a cry… | Pass | Go: `TestRefreshRotatesAndDetectsReuse`; go build + go vet | Refresh tokens are 32 random bytes from crypto/rand, stored hashed. |
| V7.2.4 | 1 | Verify that the application generates a new session token on user authentication, including re-authentication,… | Pass | Go: `TestRefreshRotatesAndDetectsReuse`, `TestEveryAccountChangeEndsTheSessions` | Each sign-in creates a new session; refresh rotates the token; a password change ends the old sessions and issues a new one. |
| V7.3.1 | 2 | Verify that there is an inactivity timeout such that re-authentication is enforced according to risk analysis … | Partial | - | The web app signs staff and admins out after 30 minutes without activity; members have no idle timeout (their session is absolute at 14 days). Browser behavior is checked in the browser only, not by a recorded test. |
| V7.3.2 | 2 | Verify that there is an absolute maximum session lifetime such that re-authentication is enforced according to… | Pass | Go: `TestSessionsExpireByRoleAndAreChecked`, `TestSessionsAreGoneAfterTTLAndTokenVersionMismatchIsRefused` | Absolute lifetimes: 14 days for members, 12 hours for staff and admins. |
| V7.4.1 | 1 | Verify that when session termination is triggered (such as logout or expiration), the application disallows an… | Pass | Go: `TestLogoutEndsOnlyTheNamedSession`, `TestTokenVersionAndSessionAreChecked`; e2e: `29-sessions` | After logout the session is revoked; the access token stops working within the 15-second check cache. |
| V7.4.2 | 1 | Verify that the application terminates all active sessions when a user account is disabled or deleted (such as… | Pass | Go: `TestEveryAccountChangeEndsTheSessions`, `TestRevokingEndsEverySession`, `TestAccountDeletion` | Suspension, rejection, deactivation, deletion and permission changes revoke every session. |
| V7.4.3 | 2 | Verify that the application gives the option to terminate all other active sessions after a successful change … | Pass | Go: `TestMySessions`, `TestEveryAccountChangeEndsTheSessions` | After a password change other sessions end; 'Sign out everywhere else' exists in Settings. |
| V7.4.4 | 2 | Verify that all pages that require authentication have easy and visible access to logout functionality. | Not verified | - | A sign-out control exists in both apps, but no test asserts that every authenticated page offers it. |
| V7.4.5 | 2 | Verify that application administrators are able to terminate active sessions for an individual user or for all… | Pass | Go: `TestRevokeSessionsFromTheShell`, `TestEveryAccountChangeEndsTheSessions` | Suspending an account ends its sessions; the server shell command revokes one person, a municipality or everyone. |
| V7.5.1 | 2 | Verify that the application requires full re-authentication before allowing modifications to sensitive account… | Partial | Go: `TestMustChangePasswordLimitsWhatCanBeDone` | Changing the password needs the current password; changing the e-mail address is not offered; two-step disable needs the password (TestOptionalMFAAndWhoMayTurnItOff). Phone number changes do not ask again. |
| V7.5.2 | 2 | Verify that users are able to view and (having authenticated again with at least one factor) terminate any or … | Pass | Go: `TestMySessions`, `TestLogoutEndsOnlyTheNamedSession`; e2e: `29-sessions` | The person lists their devices and signs one or all others out. |
| V7.6.1 | 2 | Verify that session lifetime and termination between Relying Parties (RPs) and Identity Providers (IdPs) behav… | N/A | - | No federated identity or single sign-on. |
| V7.6.2 | 2 | Verify that creation of a session requires either the user's consent or an explicit action, preventing the cre… | Pass | e2e: `29-sessions` | A session is created only by an explicit sign-in or accepting an invitation. |

### V8 Authorization

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V8.1.1 | 1 | Verify that authorization documentation defines rules for restricting function-level and data-specific access … | Pass | AUTHZ_MATRIX.md | AUTHZ_MATRIX.md defines function- and data-level rules per route; routes.golden pins every route's guard. |
| V8.1.2 | 2 | Verify that authorization documentation defines rules for field-level access restrictions (both read and write… | Partial | Go: `TestPublicProfileHasNoPrivateFields`, `TestListPublicJSONHidesInternals` | Field-level rules exist for the public profile and public user view and are tested; there is no complete field-level document. |
| V8.2.1 | 1 | Verify that the application ensures that function-level access is restricted to consumers with explicit permis… | Pass | Go: `TestRouteGuardsAreReviewed`, `TestRequireRole`, `TestNoOneGrantsPowerTheyDoNotHold`, `TestPermissions` | Every route's guard is pinned; staff permissions are explicit. |
| V8.2.2 | 1 | Verify that the application ensures that data-specific access is restricted to consumers with explicit permiss… | Pass | Go: `TestCrossTenantGovernanceIsDenied`, `TestSingleOrdersAreForTheirParticipants`, `TestPaymentAndContactDetailsFollowTheOrder`, `TestChatAccessIsParticipantOrTenantTeam` (+2); e2e: `30-tenant-isolation` | Record-level checks: another tenant's or another person's record answers 404. |
| V8.2.3 | 2 | Verify that the application ensures that field-level access is restricted to consumers with explicit permissio… | Pass | Go: `TestPublicProfileHasNoPrivateFields`, `TestProfileUpdateCannotChangeRoleStatusOrTenant`, `TestRequestTypesCannotCarryPowerFields`; e2e: `31-input-hardening` | Fields a person may write are limited by the request types; read views are allow-lists. |
| V8.3.1 | 1 | Verify that the application enforces authorization rules at a trusted service layer and doesn't rely on contro… | Pass | Go: `TestDatabaseCollectionsAreOnlyUsedInRepositories`, `TestScopeOf` | Authorization is in the service layer; collections are touched only inside repositories; governed writes take a Scope. |
| V8.4.1 | 2 | Verify that multi-tenant applications use cross-tenant controls to ensure consumer operations will never affec… | Pass | Go: `TestCrossTenantGovernanceIsDenied`, `TestAuditIsTenantScoped`, `TestListUsersIsTenantScoped`, `TestProgramsAreScoped` (+3); e2e: `30-tenant-isolation` | Cross-tenant tests for every governed collection. |

### V9 Self-contained Tokens

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V9.1.1 | 1 | Verify that self-contained tokens are validated using their digital signature or MAC to protect against tamper… | Pass | Go: `TestAccessTokenClaimsAreEnforced` |  |
| V9.1.2 | 1 | Verify that only algorithms on an allowlist can be used to create and verify self-contained tokens, for a give… | Pass | Go: `TestAccessTokenClaimsAreEnforced` | Only HS256; none, HS512 and an RS256 header are refused. |
| V9.1.3 | 1 | Verify that key material that is used to validate self-contained tokens is from trusted pre-configured sources… | Pass | Go: `TestAccessTokenClaimsAreEnforced` | The key is JWT_SECRET from the environment; no key ids or remote key sources. |
| V9.2.1 | 1 | Verify that, if a validity time span is present in the token data, the token and its content are accepted only… | Pass | Go: `TestAccessTokenClaimsAreEnforced` | exp, nbf and iat are required and checked. |
| V9.2.2 | 2 | Verify that the service receiving a token validates the token to be the correct type and is meant for the inte… | Pass | Go: `TestTwoStepTokensDoNotOpenOrdinaryRoutes`, `TestMFAVerifyIsRateLimitedAndTokensAreTyped` | Challenge and enrollment tokens are signed with a different derived key and are refused as access tokens (and the reverse). |
| V9.2.3 | 2 | Verify that the service only accepts tokens which are intended for use with that service (audience). For JWTs,… | Pass | Go: `TestAccessTokenClaimsAreEnforced` | Issuer and audience are required and checked. |
| V9.2.4 | 2 | Verify that, if a token issuer uses the same private key for issuing tokens to different audiences, the issued… | Pass | Go: `TestAccessTokenClaimsAreEnforced` | Issuer and audience are required and checked. |

### V10 OAuth and OIDC

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V10.1.1 | 2 | Verify that tokens are only sent to components that strictly need them. For example, when using a backend-for-… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.1.2 | 2 | Verify that the client only accepts values from the authorization server (such as the authorization code or ID… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.2.1 | 2 | Verify that, if the code flow is used, the OAuth client has protection against browser-based request forgery a… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.2.2 | 2 | Verify that, if the OAuth client can interact with more than one authorization server, it has a defense agains… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.3.1 | 2 | Verify that the resource server only accepts access tokens that are intended for use with that service (audien… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.3.2 | 2 | Verify that the resource server enforces authorization decisions based on claims from the access token that de… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.3.3 | 2 | Verify that if an access control decision requires identifying a unique user from an access token (JWT or rela… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.3.4 | 2 | Verify that, if the resource server requires specific authentication strength, methods, or recentness, it veri… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.4.1 | 1 | Verify that the authorization server validates redirect URIs based on a client-specific allowlist of pre-regis… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.4.2 | 1 | Verify that, if the authorization server returns the authorization code in the authorization response, it can … | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.4.3 | 1 | Verify that the authorization code is short-lived. The maximum lifetime can be up to 10 minutes for L1 and L2 … | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.4.4 | 1 | Verify that for a given client, the authorization server only allows the usage of grants that this client need… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.4.5 | 1 | Verify that the authorization server mitigates refresh token replay attacks for public clients, preferably usi… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.4.6 | 2 | Verify that, if the code grant is used, the authorization server mitigates authorization code interception att… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.4.7 | 2 | Verify that if the authorization server supports unauthenticated dynamic client registration, it mitigates the… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.4.8 | 2 | Verify that refresh tokens have an absolute expiration, including if sliding refresh token expiration is appli… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.4.9 | 2 | Verify that refresh tokens and reference access tokens can be revoked by an authorized user using the authoriz… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.4.10 | 2 | Verify that confidential client is authenticated for client-to-authorized server backchannel requests such as … | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.4.11 | 2 | Verify that the authorization server configuration only assigns the required scopes to the OAuth client. | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.5.1 | 2 | Verify that the client (as the relying party) mitigates ID Token replay attacks. For example, by ensuring that… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.5.2 | 2 | Verify that the client uniquely identifies the user from ID Token claims, usually the 'sub' claim, which canno… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.5.3 | 2 | Verify that the client rejects attempts by a malicious authorization server to impersonate another authorizati… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.5.4 | 2 | Verify that the client validates that the ID Token is intended to be used for that client (audience) by checki… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.5.5 | 2 | Verify that, when using OIDC back-channel logout, the relying party mitigates denial of service through forced… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.6.1 | 2 | Verify that the OpenID Provider only allows values 'code', 'ciba', 'id_token', or 'id_token code' for response… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.6.2 | 2 | Verify that the OpenID Provider mitigates denial of service through forced logout. By obtaining explicit confi… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.7.1 | 2 | Verify that the authorization server ensures that the user consents to each authorization request. If the iden… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.7.2 | 2 | Verify that when the authorization server prompts for user consent, it presents sufficient and clear informati… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |
| V10.7.3 | 2 | Verify that the user can review, modify, and revoke consents which the user has granted through the authorizat… | N/A | - | AgriConnect is neither an OAuth/OIDC client, authorization server nor resource server. |

### V11 Cryptography

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V11.1.1 | 2 | Verify that there is a documented policy for management of cryptographic keys and a cryptographic key lifecycl… | Partial | DATA_INVENTORY.md / SECURITY_SETUP.md | DATA_INVENTORY.md and SECURITY_SETUP.md describe the keys (AI_KEY_ENCRYPTION_KEY, JWT_SECRET, JOBS_SECRET, BACKUP_PASSPHRASE) and their rotation (`admin reencrypt`); there is no formal key-lifecycle policy or algorithm inventory. |
| V11.1.2 | 2 | Verify that a cryptographic inventory is performed, maintained, regularly updated, and includes all cryptograp… | Partial | DATA_INVENTORY.md / SECURITY_SETUP.md | DATA_INVENTORY.md and SECURITY_SETUP.md describe the keys (AI_KEY_ENCRYPTION_KEY, JWT_SECRET, JOBS_SECRET, BACKUP_PASSPHRASE) and their rotation (`admin reencrypt`); there is no formal key-lifecycle policy or algorithm inventory. |
| V11.2.1 | 2 | Verify that industry-validated implementations (including libraries and hardware-accelerated implementations) … | Pass | go build + go vet | Go standard library crypto, golang.org/x/crypto/bcrypt and golang-jwt; no custom primitives. |
| V11.2.2 | 2 | Verify that the application is designed with crypto agility such that random number, authenticated encryption,… | Partial | Go: `TestKeyRotationReSealsAndKeepsWorking`, `TestListsFollowAKeyRotation`, `TestTwoStepSecretsFollowAKeyRotation` | Master-key rotation is supported and tested; changing the algorithm would need new code. |
| V11.2.3 | 2 | Verify that all cryptographic primitives utilize a minimum of 128-bits of security based on the algorithm, key… | Pass | grep checks (greps.txt) | AES-256-GCM, HMAC-SHA256, SHA-256, bcrypt cost 12; the only SHA-1 uses are protocol-mandated (Pwned Passwords range, Cloudinary signature), annotated in code. |
| V11.3.1 | 1 | Verify that insecure block modes (e.g., ECB) and weak padding schemes (e.g., PKCS#1 v1.5) are not used. | Pass | Go: `TestSealOpenRoundTripAndBinding` | Only AES-GCM; no ECB, CBC or PKCS#1 v1.5 in the backend. |
| V11.3.2 | 1 | Verify that only approved ciphers and modes such as AES with GCM are used. | Pass | Go: `TestSealOpenRoundTripAndBinding` | Only AES-GCM; no ECB, CBC or PKCS#1 v1.5 in the backend. |
| V11.3.3 | 2 | Verify that encrypted data is protected against unauthorized modification preferably by using an approved auth… | Pass | Go: `TestSealOpenRoundTripAndBinding`, `TestBeneficiaryListsAreStoredEncrypted`, `TestAKeyIsNeverUsedForAnotherTenant` | Authenticated encryption with the owner bound as additional data. |
| V11.4.1 | 1 | Verify that only approved hash functions are used for general cryptographic use cases, including digital signa… | Pass | gosec v2.30.0 | SHA-256 and HMAC-SHA256 for hashing and signing; SHA-1 only where the protocol requires it (annotated). |
| V11.4.2 | 2 | Verify that passwords are stored using an approved, computationally intensive, key derivation function (also k… | Pass | Go: `TestLoginUpgradesOldHashes` | bcrypt, cost 12, older hashes upgraded at sign-in. |
| V11.4.3 | 2 | Verify that hash functions used in digital signatures, as part of data authentication or data integrity are co… | Pass | gosec v2.30.0 | SHA-256 and HMAC-SHA256 for hashing and signing; SHA-1 only where the protocol requires it (annotated). |
| V11.4.4 | 2 | Verify that the application uses approved key derivation functions with key stretching parameters when derivin… | Pass | RESTORE_TEST.md | No key is derived from a password except the backup file's AES key, which uses PBKDF2-SHA256 with 600,000 iterations (scripts/backup.sh, proven by the restore test in RESTORE_TEST.md). |
| V11.5.1 | 2 | Verify that all random numbers and strings which are intended to be non-guessable must be generated using a cr… | Pass | go build + go vet | crypto/rand for every token and key; CI refuses math/rand in non-test code. |
| V11.6.1 | 2 | Verify that only approved cryptographic algorithms and modes of operation are used for key generation and seed… | Pass | Go: `TestSealOpenRoundTripAndBinding` | Key generation is by the operator (openssl rand); HMAC and AES-GCM only. |

### V12 Secure Communication

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V12.1.1 | 1 | Verify that only the latest recommended versions of the TLS protocol are enabled, such as TLS 1.2 and TLS 1.3.… | Not verified | - | TLS is terminated by Cloudflare/the host (SECURITY_SETUP.md section 1); protocol versions, cipher suites and certificates are host configuration and were not tested here. |
| V12.1.2 | 2 | Verify that only recommended cipher suites are enabled, with the strongest cipher suites set as preferred. L3 … | Not verified | - | TLS is terminated by Cloudflare/the host (SECURITY_SETUP.md section 1); protocol versions, cipher suites and certificates are host configuration and were not tested here. |
| V12.1.3 | 2 | Verify that the application validates that mTLS client certificates are trusted before using the certificate i… | N/A | - | No mutual TLS. |
| V12.2.1 | 1 | Verify that TLS is used for all connectivity between a client and external facing, HTTP-based services, and do… | Not verified | - | TLS is terminated by Cloudflare/the host (SECURITY_SETUP.md section 1); protocol versions, cipher suites and certificates are host configuration and were not tested here. |
| V12.2.2 | 1 | Verify that external facing services use publicly trusted TLS certificates. | Not verified | - | TLS is terminated by Cloudflare/the host (SECURITY_SETUP.md section 1); protocol versions, cipher suites and certificates are host configuration and were not tested here. |
| V12.3.1 | 2 | Verify that an encrypted protocol such as TLS is used for all inbound and outbound connections to and from the… | Partial | Go: `TestValidateURL`, `TestProductionRefusesEveryBadSetting` | Outbound AI calls are https only; production refuses non-https app addresses and a MongoDB address without credentials. Whether the MongoDB connection uses TLS depends on the Atlas URI (SECURITY_SETUP.md). |
| V12.3.2 | 2 | Verify that TLS clients validate certificates received before communicating with a TLS server. | Pass | Go: `TestTheGuardedClientBlocksALoopbackProvider`, `TestClientRefusesPrivateTargetsAtConnectTime`; gosec v2.30.0 | The Go HTTP client verifies certificates (no InsecureSkipVerify anywhere: gosec G402 is clean). |
| V12.3.3 | 2 | Verify that TLS or another appropriate transport encryption mechanism used for all connectivity between intern… | Not verified | - | API to MongoDB and to Brevo/Cloudinary: depends on the connection strings and hosts; not tested. |
| V12.3.4 | 2 | Verify that TLS connections between internal services use trusted certificates. Where internally generated or … | Not verified | - | API to MongoDB and to Brevo/Cloudinary: depends on the connection strings and hosts; not tested. |

### V13 Configuration

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V13.1.1 | 2 | Verify that all communication needs for the application are documented. This must include external services wh… | Pass | DATA_INVENTORY.md / SECURITY_SETUP.md | DATA_INVENTORY.md section 7 lists external processors; SECURITY_SETUP.md lists egress. |
| V13.2.1 | 2 | Verify that communications between backend application components that don't support the application's standar… | Partial | Go: `TestSignedJobsRequests` | The scheduler is authenticated by a signed request; MongoDB uses a dedicated user (setup step, not verified here). |
| V13.2.2 | 2 | Verify that communications between backend application components, including local or operating system service… | Partial | Go: `TestSignedJobsRequests` | The scheduler is authenticated by a signed request; MongoDB uses a dedicated user (setup step, not verified here). |
| V13.2.3 | 2 | Verify that if a credential has to be used for service authentication, the credential being used by the consum… | Pass | Go: `TestProductionRefusesEveryBadSetting` | Production refuses example secrets and a database address without a user. |
| V13.2.4 | 2 | Verify that an allowlist is used to define the external resources or systems with which the application is per… | Partial | Go: `TestValidateURL`, `TestCustomAddressesAreGuardedAgainstInternalTargets` | Outbound AI calls are restricted by netguard rules (https, no private addresses), not by an allow-list of hosts, because each municipality chooses its provider. Other outbound hosts are fixed in code. |
| V13.2.5 | 2 | Verify that the web or application server is configured with an allowlist of resources or systems to which the… | Partial | Go: `TestValidateURL`, `TestCustomAddressesAreGuardedAgainstInternalTargets` | Outbound AI calls are restricted by netguard rules (https, no private addresses), not by an allow-list of hosts, because each municipality chooses its provider. Other outbound hosts are fixed in code. |
| V13.3.1 | 2 | Verify that a secrets management solution, such as a key vault, is used to securely create, store, control acc… | Partial | - | Secrets come from the environment (Render env vars, GitHub secrets); there is no key vault. The master key's backup is a manual step. |
| V13.3.2 | 2 | Verify that access to secret assets adheres to the principle of least privilege. | Not verified | - | Least-privilege access to the host's secrets is a hosting setting. |
| V13.4.1 | 1 | Verify that the application is deployed either without any source control metadata, including the .git or .svn… | Pass | docker image inspect + file listing; scripts/check-bundles.mjs | A listing of the API image finds no source, .git or .env files (only the binary); the static apps are built bundles that check-bundles.mjs scans. |
| V13.4.2 | 2 | Verify that debug modes are disabled for all components in production environments to prevent exposure of debu… | Pass | Go: `TestProductionRefusesEveryBadSetting` | There is no debug mode; production refuses test-only switches such as AI_ALLOW_PRIVATE_URLS. |
| V13.4.3 | 2 | Verify that web servers do not expose directory listings to clients unless explicitly intended. | Pass | Go: `TestUploadsAreServedWithoutListing` | No directory listings. |
| V13.4.4 | 2 | Verify that using the HTTP TRACE method is not supported in production environments, to avoid potential inform… | Pass | grep checks (greps.txt) | TRACE answers 405 on public and signed-in routes (curl against the running stack, in greps.txt); the backend has no TRACE handler. |
| V13.4.5 | 2 | Verify that documentation (such as for internal APIs) and monitoring endpoints are not exposed unless explicit… | Pass | Go: `TestHealthzAnswersOnlyOk`, `TestRouteGuardsAreReviewed` | No API documentation or metrics endpoint is exposed; /healthz answers only ok. |

### V14 Data Protection

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V14.1.1 | 2 | Verify that all sensitive data created and processed by the application has been identified and classified int… | Pass | DATA_INVENTORY.md / SECURITY_SETUP.md | DATA_INVENTORY.md lists every personal field per collection with protection, retention and rights. |
| V14.1.2 | 2 | Verify that all sensitive data protection levels have a documented set of protection requirements. This must i… | Pass | DATA_INVENTORY.md / SECURITY_SETUP.md | DATA_INVENTORY.md lists every personal field per collection with protection, retention and rights. |
| V14.2.1 | 1 | Verify that sensitive data is only sent to the server in the HTTP message body or header fields, and that the … | Pass | Go: `TestRequestLogHidesAddressesAndKeepsFlush`, `TestWriterMasksTheStandardLogger` | Tokens travel in headers or bodies; reset and invitation links carry a one-time token in a query string by design (single-use, hashed, short-lived) and the logs never print queries. |
| V14.2.2 | 2 | Verify that the application prevents sensitive data from being cached in server components, such as load balan… | Pass | Go: `TestSecurityAndExposedHeaders` | API answers carry Cache-Control: no-store. |
| V14.2.3 | 2 | Verify that defined sensitive data is not sent to untrusted parties (e.g., user trackers) to prevent unwanted … | Pass | grep checks (greps.txt) | No analytics or tracker code in web/ or mobile/ source or index.html (grep); third-party hosts are fonts and picture CDNs named in the CSP. |
| V14.2.4 | 2 | Verify that controls around sensitive data related to encryption, integrity verification, retention, how the d… | Pass | DATA_INVENTORY.md / SECURITY_SETUP.md | Encryption, retention and logging rules per data kind are in DATA_INVENTORY.md and CLAUDE.md. |
| V14.3.1 | 1 | Verify that authenticated data is cleared from client storage, such as the browser DOM, after the client or se… | Pass | e2e: `29-sessions`; e2e: `mobile/m6-sessions` | Sign-out clears the phone's offline database, saved feeds, cart and cached answers; the web app keeps nothing in browser storage. |
| V14.3.2 | 2 | Verify that the application sets sufficient anti-caching HTTP response header fields (i.e., Cache-Control: no-… | Pass | Go: `TestSecurityAndExposedHeaders` | no-store on API answers. |
| V14.3.3 | 2 | Verify that data stored in browser storage (such as localStorage, sessionStorage, IndexedDB, or cookies) does … | Pass | e2e: `29-sessions`; e2e: `mobile/m7-local-data` | Tokens are in memory only; the phone's saved listings are slimmed to the fields the app uses and erased on sign-out. |

### V15 Secure Coding and Architecture

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V15.1.1 | 1 | Verify that application documentation defines risk based remediation time frames for 3rd party component versi… | Pass | DATA_INVENTORY.md / SECURITY_SETUP.md | SECURITY_SETUP.md section 4 and Dependabot (weekly) define the update routine; CI runs govulncheck and npm audit on every push and weekly. |
| V15.1.2 | 2 | Verify that an inventory catalog, such as software bill of materials (SBOM), is maintained of all third-party … | Partial | - | go.mod, go.sum and the npm lock files are the inventory; no SBOM file is generated. |
| V15.1.3 | 2 | Verify that the application documentation identifies functionality which is time-consuming or resource-demandi… | Partial | Go: `TestWriteTimeoutCanBeExtendedThroughTheMiddleware`, `TestDecodeBodyIsTypedBoundedAndSingleValue` | Resource-heavy operations (exports, uploads, AI chat, bulk invites) have caps and timeouts; there is no document listing them. |
| V15.2.1 | 1 | Verify that the application only contains components which have not breached the documented update and remedia… | Pass | govulncheck v1.9.0; npm audit (3 projects); Trivy 0.70.0 fs | No known vulnerability in code or dependencies that ship. Dev-tooling advisories remain (see SECURITY_STATUS.md). |
| V15.2.2 | 2 | Verify that the application has implemented defenses against loss of availability due to functionality which i… | Pass | Go: `TestWriteTimeoutCanBeExtendedThroughTheMiddleware`, `TestDecodeBodyIsTypedBoundedAndSingleValue`, `TestRateLimit`, `TestAuditExportRowCap` (+1) | Server timeouts, body caps, rate limits, row caps on exports. |
| V15.2.3 | 2 | Verify that the production environment only includes functionality that is required for the application to fun… | Pass | docker image inspect + file listing; Trivy 0.70.0 image | Distroless image with only the API binary and uploads folder. |
| V15.3.1 | 1 | Verify that the application only returns the required subset of fields from a data object. For example, it sho… | Pass | Go: `TestPublicProfileHasNoPrivateFields`, `TestListPublicJSONHidesInternals`, `TestListingsCarryNoPhoneNumber`, `TestPublicDetailsAreNotFoundForEveryoneElse` | Public views are allow-lists. |
| V15.3.2 | 2 | Verify that where the application backend makes calls to external URLs, it is configured to not follow redirec… | Pass | Go: `TestClientDoesNotFollowRedirectsOrUseAProxy` | The outbound client does not follow redirects. |
| V15.3.3 | 2 | Verify that the application has countermeasures to protect against mass assignment attacks by limiting allowed… | Pass | Go: `TestRequestTypesCannotCarryPowerFields`, `TestProfileUpdateCannotChangeRoleStatusOrTenant`, `TestDecodeBodyIsTypedBoundedAndSingleValue`; e2e: `31-input-hardening` | Typed request structs; power fields are not in them. |
| V15.3.4 | 2 | Verify that all proxying and middleware components transfer the user's original IP address correctly using tru… | Pass | Go: `TestClientIPTrustsHeadersOnlyFromTrustedProxies` | The client address comes from CF-Connecting-IP or X-Forwarded-For only when the connection is from a listed proxy. |
| V15.3.5 | 2 | Verify that the application explicitly ensures that variables are of the correct type and performs strict equa… | Pass | Go: `TestDecodeBodyIsTypedBoundedAndSingleValue`; go build + go vet | Go is statically typed; JSON decodes into typed structs. |
| V15.3.6 | 2 | Verify that JavaScript code is written in a way that prevents prototype pollution, for example, by using Set()… | Not verified | - | Prototype pollution in the JavaScript apps was not tested. |
| V15.3.7 | 2 | Verify that the application has defenses against HTTP parameter pollution attacks, particularly if the applica… | Partial | - | Go's query parser takes the first value in the places read with Get; not tested for repeated parameters. |

### V16 Security Logging and Error Handling

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V16.1.1 | 2 | Verify that an inventory exists documenting the logging performed at each layer of the application's technolog… | Pass | DATA_INVENTORY.md / SECURITY_SETUP.md | DATA_INVENTORY.md section 4 and the AuditActions list describe what is logged; the server log's content is described in CLAUDE.md. |
| V16.2.1 | 2 | Verify that each log entry includes necessary metadata (such as when, where, who, what) that would allow for a… | Pass | Go: `TestLogFillsMetaAndTruncates`, `TestAuditMetaIP`, `TestAuditChainSurvivesConcurrentWritersAndStaysPerMunicipality` | Each audit entry has when, who (id, role, title), what, target, address, device and request id. |
| V16.2.2 | 2 | Verify that time sources for all logging components are synchronized, and that timestamps in security event me… | Pass | Go: `TestLogFillsMetaAndTruncates` | Entries use UTC timestamps at millisecond precision from the server clock; clock synchronization is the host's. |
| V16.2.3 | 2 | Verify that the application only stores or broadcasts logs to the files and services that are documented in th… | Pass | DATA_INVENTORY.md / SECURITY_SETUP.md | Logs go to stdout/stderr (the host) and the audit trail in MongoDB; no other destination exists in code. |
| V16.2.4 | 2 | Verify that logs can be read and correlated by the log processor that is in use, preferably by using a common … | Pass | Go: `TestRequestLogHidesAddressesAndKeepsFlush` | The request log is one plain line per request that starts with the request id; the audit trail is structured. |
| V16.2.5 | 2 | Verify that when logging sensitive data, the application enforces logging based on the data's protection level… | Pass | Go: `TestMask`, `TestWriterMasksTheStandardLogger`, `TestRedactOnlyTouchesAddressesAndNumbers`, `TestAssistantTextIsStoredWithoutAddressesAndNumbers` | E-mails, phone numbers and tokens are masked in logs; assistant text is redacted before storing. |
| V16.3.1 | 2 | Verify that all authentication operations are logged, including successful and unsuccessful attempts. Addition… | Pass | Go: `TestAuthAudit`, `TestLockoutOfAPrivilegedAccountIsRecordedButAnUnknownE_mailIsNot`, `TestSigningDevicesOutAndConfirmingAnAddressAreRecordedForPrivilegedAccounts` | Sign-ins, failures, lockouts, password and two-step events, refresh reuse are audited for privileged accounts; failures for unknown e-mails are not written (to keep the trail from filling). |
| V16.3.2 | 2 | Verify that failed authorization attempts are logged. For L3, this must include logging all authorization deci… | Pass | Go: `TestCrossTenantGovernanceIsDenied`, `TestAlertsForRepeatedReadingAndProbing` | Denied attempts on governed records are audited and alert when repeated. |
| V16.3.3 | 2 | Verify that the application logs the security events that are defined in the documentation and also logs attem… | Pass | Go: `TestAlertsFireForTheEventsThatNeedAPerson`, `TestEveryAuditActionUsedIsDeclared` | Defined security events are audited and the important ones alert the operator. |
| V16.3.4 | 2 | Verify that the application logs unexpected errors and security control failures such as backend TLS failures. | Partial | Go: `TestInternalErrorsAreGenericAndCarryTheRequestID` | Unexpected 500s are logged with a request id (TestInternalErrorsAreGenericAndCarryTheRequestID); backend TLS failures to MongoDB are reported by the driver's log only. |
| V16.4.1 | 2 | Verify that all logging components appropriately encode data to prevent log injection. | Pass | Go: `TestMask`, `TestRequestLogHidesAddressesAndKeepsFlush`; gosec v2.30.0 | The request log prints only the route pattern and validated tokens; gosec G706 findings were fixed or annotated with the reason. |
| V16.4.2 | 2 | Verify that logs are protected from unauthorized access and cannot be modified. | Partial | Go: `TestAuditChainDetectsChangedAndRemovedEntries`, `TestAuditChainSurvivesConcurrentWritersAndStaysPerMunicipality`; admin verify-audit on the e2e database | The audit trail has no update or delete in code and is hash-chained (tampering is detected by verify-audit); the application's database user can still technically modify it unless a per-collection role removes that right (SECURITY_SETUP.md section 8). |
| V16.4.3 | 2 | Verify that logs are securely transmitted to a logically separate system for analysis, detection, alerting, an… | Partial | Go: `TestAlertsFireForTheEventsThatNeedAPerson` | Alerts e-mail the operator; logs themselves stay on the host's log service, not a separate analysis system. |
| V16.5.1 | 2 | Verify that a generic message is returned to the consumer when an unexpected or security-sensitive error occur… | Pass | Go: `TestInternalErrorsAreGenericAndCarryTheRequestID`, `TestErrorsAreClassifiedAndNeverEchoTheProviderBody` | A 500 answers with a generic sentence and a request id; provider bodies are never echoed. |
| V16.5.2 | 2 | Verify that the application continues to operate securely when external resource access fails, for example, by… | Pass | Go: `TestRateLimitFallsBackToItsOwnCountWhenTheStoreFails`, `TestPasswordPolicyFailsOpen`, `TestProviderFailuresAreShownAsTheirClassAndStillChargeTokens`, `TestAProviderThatStallsIsCutOff` | Documented fail-open and fail-closed choices are tested. |
| V16.5.3 | 2 | Verify that the application fails gracefully and securely, including when an exception occurs, preventing fail… | Pass | Go: `TestPrivilegedAccountsFailClosedWithoutTheKey`, `TestJWTAuthRejectsInactiveAccount` | Privileged sign-in fails closed without the key; an unverifiable account is refused. |

### V17 WebRTC

| ID | L | Requirement (short) | Status | Evidence | Note |
|---|---|---|---|---|---|
| V17.1.1 | 2 | Verify that the Traversal Using Relays around NAT (TURN) service only allows access to IP addresses that are n… | N/A | - | No WebRTC. |
| V17.2.1 | 2 | Verify that the key for the Datagram Transport Layer Security (DTLS) certificate is managed and protected base… | N/A | - | No WebRTC. |
| V17.2.2 | 2 | Verify that the media server is configured to use and support approved Datagram Transport Layer Security (DTLS… | N/A | - | No WebRTC. |
| V17.2.3 | 2 | Verify that Secure Real-time Transport Protocol (SRTP) authentication is checked at the media server to preven… | N/A | - | No WebRTC. |
| V17.2.4 | 2 | Verify that the media server is able to continue processing incoming media traffic when encountering malformed… | N/A | - | No WebRTC. |
| V17.3.1 | 2 | Verify that the signaling server is able to continue processing legitimate incoming signaling messages during … | N/A | - | No WebRTC. |
| V17.3.2 | 2 | Verify that the signaling server is able to continue processing legitimate signaling messages when encounterin… | N/A | - | No WebRTC. |
