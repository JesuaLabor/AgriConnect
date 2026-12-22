# Test report

- Date: 2026-12-20
- Commit: `dbfa8cd` (working tree had two pre-existing changes, `pilot/HOSTING_STAGING_PLAN.md` modified and `scripts/check-staging.mjs` untracked; no source or test file was changed by this run)
- Environment: Linux 7.0.3 (CachyOS), 8 CPUs, 13 GB RAM; Go 1.26.2; Node 25.9.0; MongoDB 7.0 in Docker, in-memory (`scripts/test-mongo.sh start`, `mongodb://127.0.0.1:27099`); Redis in a throwaway Docker container for the two-copy e2e run (started and removed by `run-stack.mjs`). Suites ran one at a time.

## Results

| Suite | Command | Passed / failed / skipped | Duration | Result |
|---|---|---|---|---|
| Backend build | `go build ./...` | n/a | - | pass |
| Backend vet | `go vet ./...` | n/a | - | pass |
| Backend gofmt | `gofmt -l .` | lists `internal/events/hub.go` | - | **FAIL (1 file not formatted)** |
| Backend tests (with `TEST_MONGO_URI`) | `go test -count=1 -v ./...` | 29 packages `ok`, 11 `[no test files]`, 0 FAIL; 719 test runs (incl. subtests) pass, 0 fail, 0 `--- SKIP` | about 61 s | pass |
| Backend race | `go test -count=1 -race ./internal/service/...` | `ok` (one package) | 53 s | pass |
| Web lint | `npm run lint` (oxlint) | no findings | 1 s | pass |
| Web typecheck | `npx tsc -b --noEmit` | no errors | 10 s | pass |
| Web unit | `npm run test:unit` | 53 pass, 0 fail, 0 skipped | under 1 s | pass |
| Web build | `npm run build` | built (PWA, 117 precache entries) | 14 s | pass |
| Mobile PWA build | `npm run build` (`tsc && vite build`; no lint script exists) | built | 7 s | pass |
| Expo app typecheck | `npx tsc --noEmit` | no errors | 2 s | pass |
| Expo app unit | `npm run test:unit` (`npm test` does not exist) | 6 pass, 0 fail, 0 skipped | under 1 s | pass |
| Expo app lint | `npx eslint src` | no findings | 3 s | pass |
| Guard | `node scripts/check-emoji.mjs` | "no stray emoji" | under 1 s | pass |
| Guard | `node scripts/check-close-buttons.mjs` | "close buttons ok" | under 1 s | pass |
| Guard | `node scripts/check-no-danger.mjs` | "no raw HTML sinks" | under 1 s | pass |
| Guard | `node scripts/gen-tokens.mjs --check` | "design tokens are up to date" | under 1 s | pass |
| Guard | `node scripts/check-bundles.mjs` (after builds) | "bundles clean (114 files)" | under 1 s | pass |
| Full e2e (one API copy) | `cd e2e && MONGO_URI=mongodb://127.0.0.1:27099 npm test` | 457 passed, 0 failed, 3 skipped (50 lines of the log are mobile specs) | 14.7 min (about 15 min wall) | pass |
| Two-copy e2e | `E2E_COPIES=2 MONGO_URI=... npm test -- tests/30-tenant-isolation.spec.ts tests/39-two-copies.spec.ts tests/60-farm-geotag.spec.ts` | 41 passed, 0 failed, 0 skipped | 46 s tests (71 s with setup) | pass |
| govulncheck | `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` | 0 vulnerabilities affect the code; 0 in imported packages; 1 in a required module that the code does not call: GO-2026-5932 in `golang.org/x/crypto@v0.56.0` | - | pass (informational finding) |
| npm audit web | `npm audit --omit=dev --audit-level=high` | 0 vulnerabilities | - | pass |
| npm audit mobile | same | 0 vulnerabilities | - | pass |
| npm audit app | same | exit 0 at the high threshold; 6 vulnerabilities (1 low, 5 moderate) reported; the packages flagged are `glob <=14.0.5` and `node-forge <=1.4.3` | - | pass at `high`; moderates present |

## Failures

No test failed, so no reruns were needed.

- gofmt: `gofmt -l .` in `backend` prints `internal/events/hub.go`. It was not run with `-d`, so the exact difference was not inspected. CI's gofmt requirement was not checked here; this is a formatting finding, not a test failure. It was not fixed because the task forbids changing files.

## Skipped tests

- Backend: none. No `--- SKIP` lines in the verbose log; Mongo-backed tests ran because `TEST_MONGO_URI` was set. (Matches for "skip" in the log are test names such as `TestPicturesSkipTheScannerAndVideosWorkWithoutOne` and a `BREVO_API_KEY not set` log line.)
- e2e: 3 skipped in the single-copy run, all in `tests/39-two-copies.spec.ts` (revocation across copies, an event across copies, a shared rate limit). These are designed to skip unless `E2E_COPIES=2`, and they passed in the two-copy run.

## Not tested

- Real devices (Android phones, iPhone Home Screen app) and real push services.
- Real ClamAV: the malware scan is covered only against the fake daemon in tests.
- Render staging and any hosted environment; `scripts/check-staging.mjs` and the pilot hosting plan were not exercised.
- Android release build (no Android SDK use in this run) and the Expo app on a device or emulator; Expo and the Capacitor shell were only typechecked, linted or built as web.
- Manual accessibility / screen-reader pass (`ACCESSIBILITY_CHECKLIST.md`); only the automated axe specs ran inside the e2e suite.
- Real Mapbox, Sentinel-2 / STAC imagery and the municipal boundary dataset (e2e uses the fake imagery host; the boundary dataset is empty in the repository).
- Real e-mail provider, Cloudinary/R2 storage, production configuration (`APP_ENV=production`) end to end.
- Load tests, ZAP, gitleaks, semgrep, trivy, staticcheck, gosec (CI-only scanners; not run).
- Killing an API copy mid-request (not covered by any test per project notes).

## QA verdict

Basis: this report (run at `dbfa8cd`, nothing re-run), `CLAUDE.md`, `SECURITY_STATUS.md` (section 8 open items, ASVS table: 133 Pass, 38 Partial, 1 Fail, 20 Not verified) and `pilot/*`. I looked at the gofmt difference only with `gofmt -d`; no file was changed.

**Verdict: PASS WITH CONDITIONS.** Staging deployment may start now. The one-municipality pilot with real members may start only after the conditions below are met. There is no code-level blocker.

### Why it is not a FAIL
- Code is green: build, vet, 719 Go test runs with Mongo and 0 skips, race on services, web/mobile/app typecheck, lint, unit, builds, all 5 guards, 457 e2e passed, 41 two-copy e2e passed. No defect was found, so none is Critical or Major.
- Security record is evidence-backed: 19 of 22 audit findings Fixed, 3 Partial, 0 Open; ZAP found no High.

### Weighing the findings
| Finding | Severity | Reasoning |
|---|---|---|
| gofmt: `internal/events/hub.go` | Trivial | The diff is struct-field alignment whitespace only (checked with `gofmt -d`). Not a behaviour risk. It will fail a CI gofmt step if one exists, so run `gofmt -w` before tagging (owner: backend dev). |
| govulncheck GO-2026-5932 (`x/crypto@v0.56.0`) | Minor | Not called by the code, and govulncheck reports 0 affecting the code. Bump the module when a fixed version exists (Dependabot). Not a blocker. |
| 6 npm advisories in `app/` (1 low, 5 moderate; `glob`, `node-forge`) | Minor for the pilot | They are below the CI `high` threshold. The Expo app is not part of the pilot (the pilot uses the web app and the phone PWA), and the report says the advisories are build-time/dev tooling only in the hot path. Confirm they are not in the production bundle before the Expo app ships. |
| Real devices, real ClamAV, Render staging, Android release build, manual accessibility, real Mapbox/imagery, CI-only scanners | Major as a group (unverified, not failing) | These are the real risk. Each is a path the pilot depends on that has only been tested against stand-ins. The staging step exists to close most of them, which is why staging is allowed first. |

### Blocking items
None for staging. For production/real members, the "conditions" below are blocking.

### Conditions before the pilot (in order)
1. Run `gofmt -w backend/internal/events/hub.go` and confirm the first real GitHub CI run is green (it has never run; `SECURITY_STATUS.md` section 8 item 3). Owner: backend dev / owner.
2. Stand up staging on Render with `APP_ENV=production`; run `node scripts/check-staging.mjs`; pass the smoke list in `pilot/HOSTING_STAGING_PLAN.md` section 3 step 5 and section 4. In particular: EICAR refused (422) and a normal PDF accepted through a REAL ClamAV; uploaded pictures survive a redeploy (Cloudinary/R2 configured); daily jobs appear in `job_runs`; an alert e-mail arrives. Owner: owner + devops.
3. Backup and restore drill on staging (`RESTORE_TEST.md`), with `AI_KEY_ENCRYPTION_KEY` backed up apart from the database. Owner: owner.
4. Load test at pilot size (about 1,000 users; pass: under 1 % failures, p95 under 300 ms), numbers written to `SCALING_STATUS.md`. Owner: devops.
5. Rotate the leaked `AI_KEY_ENCRYPTION_KEY` for any environment that ever used it (`SECURITY_STATUS.md` section 8 item 1). Owner: owner.
6. Legal: counsel reviews the DRAFT notice (`backend/internal/privacy/notice.txt`, version 6), DPO appointed, NPC registration, a written operator/LGU agreement, operator and DPO names filled in. `pilot/HOSTING_STAGING_PLAN.md` already says not to start before this. Owner: owner.
7. Outside penetration test before the first real municipality (ZAP is automated only). If this cannot be scheduled, record it as an accepted risk with a date. Owner: owner.
8. Manual screen-reader pass (`ACCESSIBILITY_CHECKLIST.md`) on at least the sign-in, programs and farm screens, and a pass on 2 or 3 real Android phones and one iPhone Home Screen install (sign-in, session renewal after background, push, offline banner). Owner: QA + owner.
9. Keep the pilot to what was tested: leave the Expo app, Android release build and the municipal boundary check out of scope (boundary dataset is empty by design), and keep the pilot disclaimer on Field Report (thresholds are unvalidated guesses). Owner: product.

### Recommended next tests, ranked
1. Staging smoke plus `check-staging.mjs` against the real Render/Atlas/Redis setup (closes the most unknowns at once).
2. Real ClamAV (clean file, EICAR, scanner stopped = 503, scanner slow) for videos, beneficiary PDFs and farm-evidence PDFs.
3. First GitHub CI run: gitleaks, semgrep, trivy, staticcheck, gosec, govulncheck, npm audit, bundle check. These have only been run by hand.
4. Load test (k6) at pilot size on staging hardware; also kill one API copy mid-request (listed as untested).
5. Backup/restore drill, then a production-config start (`APP_ENV=production`) with real Cloudinary/R2 and Brevo delivery (invites, alerts, privacy notices).
6. Real-device pass: Android PWA and iPhone Home Screen (session renewal, offline, Web Push through a real push service).
7. Manual accessibility pass with NVDA/TalkBack.
8. Field Report and farm map against real Mapbox and real Sentinel-2 imagery for one known field; confirm Mapbox is on the free tier with no card.
9. Android release build with the SDK (`usesCleartextTraffic` false), only if the app is part of the pilot.
10. Outside penetration test.

### Handoff
- **Verdict:** PASS WITH CONDITIONS (staging: go; real-member pilot: after conditions 1 to 8).
- **Blocking items:** none in code. Gating, non-code: conditions 2 to 8 above (owner: owner/devops, with legal for 6).
- **Open defects:** gofmt whitespace (Trivial, backend dev); GO-2026-5932 (Minor, backend dev, via Dependabot); app/ npm advisories (Minor, mobile dev).
- **Next role:** `code-reviewer` for the review, with the gofmt fix first. Then devops/owner for staging.

## Re-run after UX fixes (2026-12-20)

- Backend (in-memory mongod, no SKIP): `go build`, `go vet`, `gofmt -l` clean, `go test ./...` all packages ok.
- Web: lint clean, `tsc -b` clean, unit 53/53, build ok. Mobile: `tsc` clean, build ok.
- Guards: check-emoji, check-close-buttons, check-no-danger, check-bundles all pass.
- Full e2e (web + mobile): 459 passed, 3 skipped, 4 failed. a11y specs 25, 26, mobile m4 and m9 all passed.
- Failures:
  1. `61-honest-states` failed photo upload: TEST bug (guessed label for the crop name; the form never submitted). Fixed with `getByPlaceholder(/Red Tomato/)`; passes alone (2/2).
  2. `m23` "refused queued item is dropped...", 3. `m23` "queued listing with a local photo syncs", 4. `m6-sessions` "offline work waits for its owner": PRODUCT bug (below), not fixed.
- PRODUCT bug (high, data loss): `mobile/src/utils/offlineQueue.ts` `isRefusal` treats every 4xx except 408/425/429 as a refusal, including 401. On reload the sync in `mobile/src/contexts/OfflineContext.tsx` (triggerSync catch block) runs before the session token is restored; the server answers 401 "authorization header required" (no `invalid_token` marker, so the client does not retry), and every queued item is deleted with the toast "N saved items were refused and removed: authorization header required". Evidence: m23 screenshot shows that toast, queue ends at 0 with nothing saved; m6 finds the queue empty after her session ended. Fix: exclude 401 (and probably 403) from `isRefusal`, or wait for the session before syncing. Owner: frontend (mobile). The 3 specs should pass once fixed.

## Final run after review fixes (2026-12-20)

- Backend: `go build`, `go vet`, `gofmt -l` clean (no `ErrOneRSBSACard` cycle; it builds). `go test -count=1 ./...` with `TEST_MONGO_URI` set: all packages ok, 721 test runs, 0 SKIP lines.
- Web: lint clean, `tsc -b` clean, unit 53/53 passed, build ok. Mobile: `tsc` clean, build ok.
- Guards: check-emoji, check-close-buttons, check-no-danger, check-bundles (115 files) all clean.
- Full e2e (web + mobile): 459 passed, 3 skipped (the `39-two-copies` specs, one copy), 1 failed + 3 not run: `14-close-buttons` seed.
  - Cause: OUTDATED TEST. `ProduceService.CreateListing` now refuses a picture that is not an upload of this app (the seed posted `data:image/svg+xml` addresses, 400). Fixed in the test file `e2e/tests/14-close-buttons.spec.ts` (the seed uploads a real PNG through `/api/upload` for the listing and the product). Rerun with specs 01 to 14: 54/54 passed (14 alone fails on AgriBot not being set up: it depends on 13-ai, as before).
- Two copies (`E2E_COPIES=2`, specs 30, 39, 60): 41 passed, 0 skipped, 0 failed.
- The earlier m23/m6 offline-queue failures listed above did not occur in this run.
- Test-file edits: only `e2e/tests/14-close-buttons.spec.ts`.

## Run after the pilot-readiness phase B changes (2026-12-21)

Scope: PILOT_READINESS_PLAN.md B2 (orphan RSBSA card sweep), B3 (approver reminders), B4 (paged application review and approvals), B5 (farm funnel numbers), plus the review fixes (card older than 6 days refused, cursor bound to tenant, drafts never counted for the platform, new indexes).

| Check | Result |
|---|---|
| Backend `go build`, `go vet`, `gofmt -l`, `go test ./...` with `TEST_MONGO_URI` (in-memory mongod) | pass, no failures |
| Web lint, tsc, unit (53), build | pass |
| Mobile tsc, unit (26), build | pass after re-syncing `mobile/src/types/farm.ts` with the shared type (the copy test caught the drift) |
| Guards: emoji, close buttons, no-danger, bundles, tokens `--check` | pass |
| Full e2e (`npm test`) | 492 passed, 3 skipped (two-copy only), 1 failed: spec 10 expected a municipality name once; it now also appears in the new farm table. Spec updated (and it now asserts no `drafts`/`ring`/`farmerId` in the overview); 10 + 25 (accessibility) rerun: 132 passed |
| Two copies (`E2E_COPIES=2`, specs 30, 39, 60) | 41 passed |
| Reviews | code review round 2: APPROVE (2 optional nits); security: no Critical/High, the 4 Low findings fixed |

Mutation checks (reported by the developers, each restored afterwards): orphan age, referenced check, kind filter, tenant usable, window claim, permission, tenant and age filters in the reminder counts, card-too-old check, `submitted_docs` index, cursor bound keys, application paging cursor, funnel tenant scope. One planned mutant (flipping `cardMaxAge`) did not apply and is not covered.

Not run: govulncheck and npm audit (no dependency changed), staging, real devices.

## Gate for GEOTAG_ADOPTION_PLAN (G1 to G6) (2026-12-22)

| Check | Result |
|---|---|
| Backend `go build`, `go vet`, `go test ./... -count=1` with `TEST_MONGO_URI` (in-memory mongod) | pass, 751 test runs, 0 FAIL, 0 SKIP lines |
| `govulncheck` v1.9.0 | 0 vulnerabilities affecting the code (1 in a required module, not called) |
| Web oxlint, `tsc -b`, unit (58), build | pass |
| Mobile `tsc -b`, unit (33), build | pass |
| Guards: emoji, close buttons, no-danger, tokens `--check`, bundles (web 104 files, mobile 15 files) | pass |
| Full e2e (`npm test`) | 510 passed, 3 skipped (two-copy only), 2 failed (below) |
| Failed files rerun once | `61-farm-assist` passed (6/6 with its neighbours): flaky. `m7-local-data` failed again: deterministic |
| Two copies (`E2E_COPIES=2`, spec 39) | 3 passed |

Failures:
1. `e2e/tests/mobile/m7-local-data.spec.ts:38` expects the IndexedDB version to be 40; it is 50. Cause: `mobile/src/db/db.ts:93` added `db.version(5)` (`farmDrafts`, G3). OUTDATED TEST, not a product bug. Owner: test-engineer (change to 50).
2. `61-farm-assist.spec.ts:244` (axe, once): `label-content-name-mismatch: .header-chat-btn` on the first run, clean on the rerun. Intermittent; the header chat button is not new code in this plan, so it may be older or timing related (aria-label versus visible text, WCAG 2.5.3). Owner: web frontend-dev to confirm the label contains its visible text; watch for a repeat.

Not run: the browser pass in Chrome at phone width (plan step 5), real devices, staging. Mutation checks were not re-run here (developers' claim).

Verdict: PASS WITH CONDITIONS. All Must gates are green except the one outdated test (fix before commit) and one intermittent axe finding to confirm.
