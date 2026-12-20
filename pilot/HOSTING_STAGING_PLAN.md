# Hosting and staging: runbook for the pilot

*For the owner, who sets up the accounts. It sits on top of `SECURITY_SETUP.md` (sections 1 to 5 hold the detail and the full variable list) and `SCALING_PLAN.md` (Phase 3 and the pilot sizing). Nothing here has been done on any outside service. The code was checked only locally.*

## 1. Gaps found in the repository before any account is created
| # | Finding | Why it matters | Proposed fix |
|---|---|---|---|
| 1 | `render.yaml` has `plan: free` | A free Render web service sleeps after idle and has no persistent disk (also `SCALING_PLAN.md`, row 8). Sign-in, the live event stream and the daily jobs all suffer | Use a paid plan, always on (about 1 instance for 1,000 users per the plan) |
| 2 | **Uploads fall back to local disk** when Cloudinary (or R2) is not configured, and `config.Problems` does not require either | On Render the disk is wiped at every deploy: profile photos, listing and post pictures and videos would vanish. (Farm evidence, payment pictures and beneficiary PDFs live in MongoDB and are safe.) | Set the three `CLOUDINARY_*` variables. **Done in code:** production now refuses to start with local-only storage unless `ALLOW_LOCAL_UPLOADS=true` is set on purpose (`config.Problems`, tested) |
| 3 | No ClamAV service in `render.yaml` | `VIRUS_SCAN_ADDR` is required in production; videos, beneficiary PDFs and the new farm-evidence PDFs go through it, and fail closed (503) if it is down | Add a private service for `clamav/clamav` (about 1 GB memory) and point `VIRUS_SCAN_ADDR` at it; test with the EICAR file (`SECURITY_SETUP.md` 2a). It has only been tested against a fake daemon |
| 4 | No staging definition at all | There is nowhere to run the load test or rehearse a deploy against production settings | Section 2 below |
| 5 | Demo data cannot be loaded into a production-mode API (`cmd/seed` and `cmd/loadseed` both refuse `APP_ENV=production`) | Staging should run with `APP_ENV=production` so it refuses unsafe settings exactly like the real one | Staging gets its accounts through the real flow (a platform admin, then invites), and load data goes into a separate throwaway API run on your laptop or a second non-production service (section 2) |
| 6 | Go version and image digest | `go.mod` and `backend/Dockerfile` both say 1.26.12, and CI reads `go.mod`, so they agree today | Nothing to do now; keep Dependabot's pull requests flowing |

## 2. Two environments, not one
| | Staging | Production (the pilot) |
|---|---|---|
| Purpose | rehearse deploys, run the load test, try the Android build | real members |
| Render service | `agriconnect-api-staging` | `agriconnect-api` |
| MongoDB Atlas | its own cluster or at least its own database name (`agriconnect_staging`), its own app user | dedicated cluster, `agriconnect`, continuous backup |
| `APP_ENV` | `production` (so it proves the settings) | `production` |
| Secrets | new values for everything (`JWT_SECRET`, `AI_KEY_ENCRYPTION_KEY`, `JOBS_SECRET`, ...) | separate values, backed up separately |
| E-mail | Brevo with a test sender, or leave `BREVO_API_KEY` empty (the inviter gets the link to share) | the verified sender |
| Data | made-up people only | real people |
| Domain | `staging-api.<domain>` etc. | `api.<domain>` etc. |

Never point staging at the production database, and never copy production data into staging.

For the load test (`loadtest/README.md`), use a **third**, throwaway API with `APP_ENV` unset and a database whose name contains `loadtest`, because the seeders refuse production mode on purpose. The numbers still come from production-sized hardware only if you run it against the staging Render plan, so run the seeder against the staging cluster's `loadtest` database from your laptop and start a temporary API copy for it. Record results in `SCALING_STATUS.md`.

## 3. Order of work
1. **Decide:** domain name, Render plan size, Atlas tier (an M10 or larger for continuous backup; the free M0 tier has no continuous backup), the Brevo sender address.
2. **Atlas:** staging and production clusters, application users (`readWrite` on one database only), network access limited to Render's outbound addresses, TLS, backups (`SECURITY_SETUP.md` 3).
3. **Render, staging first:** create a Blueprint from `render.staging.yaml` (it defines the API and its ClamAV scanner), set every variable from `SECURITY_SETUP.md` section 2 with new values (including the Cloudinary ones). Confirm the API starts: `APP_ENV=production` lists every unsafe setting if one is wrong.
4. **First start:** set `SEED_ADMIN_EMAIL` and `SEED_ADMIN_PASSWORD` for the first start only, sign in as Platform Admin, change the password, set up two-step sign-in, then delete both variables.
5. **Smoke test on staging** (about 30 minutes): create a municipality and a municipal admin, invite a farmer, sign in on a phone, mark a farm, attach a PDF (proves ClamAV), send it, verify it as staff, apply to a program with it, upload a profile photo and **redeploy to prove the photo survives** (proves finding 2).
6. **Daily jobs:** add the GitHub secrets `API_URL` and `JOBS_SECRET`, run the workflow by hand once and confirm `job_runs` shows it.
7. **Backup and restore drill** on staging: `scripts/backup.sh` then `RESTORE_TEST.md`, into a scratch database. Back up `AI_KEY_ENCRYPTION_KEY` separately.
8. **Alerts:** set `ALERT_EMAIL_TO` and, if used, `SENTRY_DSN`; trigger one alert on purpose (a Platform Admin sign-in) and confirm the e-mail arrives.
9. **Load test** at pilot size (about 1,000 users) with the k6 scripts; write the numbers in `SCALING_STATUS.md`. Pass: under 1 % failures, p95 under 300 ms.
10. **Production:** repeat steps 3 to 8 with the production values. Do not start the pilot before the privacy review is done (`PRIVACY_REVIEW_BRIEF.md`).

## 4. How we will know staging is right
Run `node scripts/check-staging.mjs https://staging-api.<domain>` (set `STAGING_ORIGIN`, `METRICS_TOKEN` and `STAGING_TOKEN` to unlock the CORS, metrics and malware-scanner checks; `STAGING_TOKEN` is a signed-in member's access token, which expires in minutes). It checks the first six points below from the outside. The rest are by hand.

- The API starts with `APP_ENV=production` and a clean log, `GET /healthz` answers `ok`, `/readyz` answers 200.
- The EICAR file is refused (422) and a normal PDF is accepted.
- A redeploy keeps uploaded pictures and farm evidence.
- The daily jobs run from GitHub and appear in `job_runs`.
- The restore drill brings back a copy where a member can sign in and a verified farm opens.
- The alert e-mail arrives.
- The k6 run passes the thresholds above.

## 5. What I can do from here, without touching any account

## 6. What only you can do
Buy the domain, create the Cloudflare, Render, Atlas, Brevo and Cloudinary accounts, set the secrets, schedule the penetration test, and decide the plan sizes (these cost money every month).
