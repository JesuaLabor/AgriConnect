# Pilot readiness: implementation plan for the recommendations

## Context
AgriConnect is feature-rich (web, phone PWA, farms, programs, marketplace, AgriBot) and well tested in code (backend suite, 84 phone e2e, about 460 web e2e), but nothing has run with real people, on real phones, or on real hosting. The QA verdict (TEST_REPORT.md) was "PASS WITH CONDITIONS". The recommendation was: stop adding features, clear the pilot blockers, test with people, measure, then decide what to build. This plan turns that into ordered work with owners, the existing files to reuse, and a "done" check for each step. Phases A and B run in parallel; C needs A done; D runs during the pilot; E and F follow from what the pilot shows.

Owner legend: **You** = the project owner (hand steps, legal, accounts). **Dev** = Claude/the team, in code.

---

## Phase A: Pilot blockers (weeks 1 to 3)

| # | Step | Owner | Reuse | Done when |
|---|---|---|---|---|
| A1 | Rotate `AI_KEY_ENCRYPTION_KEY` (the leaked one): add the new key to the key ring, run `go run ./cmd/admin reencrypt` (AI keys, TOTP secrets, beneficiary PDFs), then remove the old key; back the new key up apart from database backups | You (Dev writes the exact command sheet) | `internal/secret` key ring, `cmd/admin reencrypt`, `INCIDENT_RESPONSE.md` | `reencrypt` reports 0 records still sealed with the old key; a sign-in with two-step and an AgriBot answer still work |
| A2 | Legal: counsel reviews the privacy notice (v6 draft) and the proposed changes; NPC registration, privacy impact assessment, named DPO | You | `pilot/PRIVACY_REVIEW_BRIEF.md`, `pilot/PRIVACY_NOTICE_PROPOSED_CHANGES.md`, `DATA_INVENTORY.md` | Signed-off text; Dev then updates `internal/privacy/notice.txt` and bumps `privacy.Version` (both apps show the consent page again) |
| A3 | Staging: Render service from `render.staging.yaml`, managed MongoDB (Atlas), Redis optional (one copy), R2 or Cloudinary uploads, ClamAV reachable (`VIRUS_SCAN_ADDR`), `ALERT_EMAIL_TO`, `SENTRY_DSN`, `METRICS_TOKEN`, `JOBS_SECRET` + the jobs workflow pointed at staging | You (Dev fixes anything `config.Problems` or the check script reports) | `pilot/HOSTING_STAGING_PLAN.md`, `SECURITY_SETUP.md`, `render.staging.yaml` | `node scripts/check-staging.mjs <staging url>` all green; API starts with `APP_ENV=production` |
| A4 | Real ClamAV check on staging: upload the EICAR test file as a farm evidence PDF and as a beneficiary list | You + Dev | `internal/scan`, SECURITY_SETUP.md 2a | Infected = 422, scanner stopped = 503, clean PDF accepted |
| A5 | Backup and restore drill on staging data | You | `scripts/backup.sh`, `scripts/restore.sh`, `RESTORE_TEST.md` | Restore into a fresh DB; `go run ./cmd/admin verify-audit` clean; a farm outline and a beneficiary PDF open after restore; time taken written in RESTORE_TEST.md |
| A6 | Mapbox: add the PWA and web addresses to the `pk.` token restriction; set `VITE_MAPBOX_TOKEN` for both builds; confirm no payment card on the account | You | `components/field/mapConfig.ts`, `mobile/src/components/farms/mapConfig.ts` | Satellite tiles and place search work on staging on a phone |
| A7 | Load test on staging with pilot-sized data (seed two municipalities) | Dev | `cmd/seed`, `cmd/loadseed`, `loadtest/` (browse.js, polling.js, streams.mjs), SCALING_STATUS.md numbers | p95 under the targets in SCALING_STATUS.md at 3x the expected pilot users; result row added there |
| A8 | Penetration test by a third party on staging | You (Dev prepares scope: AUTHZ_MATRIX.md, routes.golden, test accounts) | `SECURITY_STATUS.md`, `AUTHZ_MATRIX.md` | Report received; every High/Medium fixed with a test (Dev) and the SECURITY_STATUS.md row updated |
| A9 | CI: confirm the last pushes are green on GitHub Actions | You | `.github/workflows/ci.yml` | Green run on `main` at `3278236` or later |

## Phase B: Small code items before the pilot (Dev, parallel to A, about 1 week)

| # | Step | Files | Done when |
|---|---|---|---|
| B1 | Re-run every suite and refresh `TEST_REPORT.md` (backend with `TEST_MONGO_URI`, race, web/mobile unit, guards, full e2e, `E2E_COPIES=2`, govulncheck, npm audit) | TEST_REPORT.md | New dated section, 0 unexplained failures |
| B2 | Sweep orphan RSBSA card uploads: daily job deletes `rsbsa_card` private files older than 7 days that no application references | `service/private_file.go`, `service/jobs.go` (new job key in the job list), test beside `rsbsa_card_test.go` | Test: orphan deleted, attached card kept, another person's untouched; mutation check |
| B3 | Reminders to approvers: daily job e-mails/notifies a municipality's approvers when registrations or submitted farms have waited over 3 days (counts only, no names) | `service/jobs.go`, `AdminService`, `FarmService` pending counts, `AuditService.Log`, `models/audit_events.go` | Test: sent once per window (conditional update like other reminders); no personal data in the text |
| B4 | Web approvals screens and program application review: send `limit` + `before` and show "Load more" | web approvals page, `ManageGovernmentProgramsPage`; backend `ListApplicationsByProgram` gets `repository.Page` | `TestRepositoryFindsAreBoundedOrExplained` passes with one fewer "unbounded" reason; SCALING_STATUS.md table updated |
| B5 | Fill the "Gaps" table of `pilot/PILOT_METRICS.md` that the funnel needs: farms marked / submitted / verified per municipality, applications with a farm, median verification time | `GET /api/platform/overview` (numbers only) and LGU Monitoring stats; `service/platform_overview*.go`, `FarmService` stats | Numbers only, tenant-scoped, cached; test that no name or outline appears |

Every B item: tests + a mutation check per guard, code and security review before commit, as in earlier rounds.

## Phase C: Real-people test (weeks 3 to 4, needs A3, A6)

| # | Step | Owner | Reuse |
|---|---|---|---|
| C1 | Pilot kit: session script for farmers (register by invite, mark a farm, apply to a program, place an order), verifier script (verify/reject a farm, review an application), consent wording read aloud | Dev drafts, You approve | `pilot/FARMER_GUIDE.md`, `pilot/FEEDBACK_FORM.md`, `pilot/CHECKIN_AGENDA.md`, `FARM_GEOTAG_MANUAL_TEST.md` |
| C2 | Device pass: 3 low-end Android phones (Chrome PWA + the Capacitor APK), weak signal, TalkBack screen-reader pass | You (Dev fixes findings) | `ACCESSIBILITY_CHECKLIST.md`, `.github/workflows/android.yml` (signed APK) |
| C3 | Session with 5 to 10 farmers and 1 verifier on staging | You | stopwatch + FEEDBACK_FORM |
| C4 | Triage: each finding becomes High (blocks pilot) / Medium / Later; Dev fixes High ones with tests | Dev | UX_REVIEW_PHONE.md format |

Done when: no open High findings; time to mark a farm and time per verification written down.

## Phase D: Pilot run and measurement (6 to 8 weeks)

- Weekly check-in using `pilot/CHECKIN_AGENDA.md`; read the numbers from `pilot/PILOT_METRICS.md` (+ B5).
- Funnel per municipality: invited -> signed in -> marked a farm -> verified -> applied -> decided; marketplace orders; weekly active members.
- Watch alerts (`ALERT_EMAIL_TO`), Sentry, metrics (`agriconnect_chat_limited_total`, 5xx), the daily jobs' "last ran".
- End of pilot: update `PROBLEMS_AND_SOLUTIONS.md` (turn "Hypothesis" rows into evidence or remove them); tenant export kept as the record.

## Phase E: Decisions after the pilot (You, with a Dev write-up)

- **One phone client:** keep the PWA (then delete `app/`) or move to Expo (then reach parity per `EXPO_APP_PLAN.md` and delete `mobile/`). Decide on device results from C2/D.
- **Next features** chosen by funnel drop-offs, from: Bisaya translation (already decided: after the pilot), assisted onboarding (staff marks a farm with the farmer present: new permission + audit), GPS walk-the-boundary, municipal boundary check (needs a licensed dataset + `cmd/boundaryimport`).

## Phase F: Engineering cleanup (Dev, after E)

- Remaining unbounded lists in SCALING_STATUS.md (`FindUsers` screens, `ListPrograms` + tenant filter, `FinancialRepository` aggregation, `ListPostsByAuthor`).
- Turn `STRICT_JSON` on (one release after the pilot starts, as planned).
- If the PWA stays: move the copied files (`mobile/unit/copies.test.ts` list) into `packages/shared` and drop the copies.
- Phone leftovers: leave guard for the tab bar, reapply to a program, "application changed" badge.

---

## Verification (overall)
- Phase A: `scripts/check-staging.mjs` green, restore drill and EICAR results written down, pen-test findings closed with tests, CI green.
- Phase B: full suites (`go test ./...` with `TEST_MONGO_URI` and no SKIP, `cd e2e && npm test`, `E2E_COPIES=2`, web/mobile unit, guards) and a refreshed TEST_REPORT.md; mutation check per new guard.
- Phase C/D: written session results, funnel numbers per week, no open High findings at pilot start.

## Rules that still apply
Commit only when asked, never push unless told; no personal data in external requests; Mapbox free tier `pk.` only; never touch LAUNCH_CHECKLIST.md; new personal data goes to DATA_INVENTORY.md, `my_export.go`, the anonymizer and the privacy notice; new privileged action gets `AuditService.Log` + an `AuditActions` key + a test.
