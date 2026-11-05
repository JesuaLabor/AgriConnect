# Launch checklist: the steps only a person can do

Everything here needs your accounts, your decisions or other people. The code side is done and recorded in `SECURITY_STATUS.md`. Detailed how-tos are in `SECURITY_SETUP.md`; this file is the order to do them in and how to know each one is finished. Nothing in this repository changes GitHub or hosting settings for you.

## 1. Rotate the committed key (first, today)
Why: commit `cc538d56` put a real 32-byte `AI_KEY_ENCRYPTION_KEY` in `backend/.env.example`. The file is clean now, the history is not.
1. Did any real environment (your machine, a test host) ever run with that exact value? If **no**: write "never used" in `SECURITY_SETUP.md` section 0 and stop here.
2. If **yes**: `openssl rand -base64 32` for a new key. Set `AI_KEY_ENCRYPTION_KEY` to the new one and `AI_KEY_ENCRYPTION_KEY_PREVIOUS` to the old one. Restart the API.
3. Run `cd backend && go run ./cmd/admin reencrypt` until every count is 0 (it re-seals AI keys, two-step secrets and beneficiary lists).
4. Remove `AI_KEY_ENCRYPTION_KEY_PREVIOUS`. Store the new key somewhere separate from your database backups.
Done when: `reencrypt` reports 0 of everything and the API starts without the old key.

## 2. Hosting, domain and GitHub (`SECURITY_SETUP.md` sections 1 to 6)
Order: domain and Cloudflare, then API host variables, then MongoDB Atlas, then GitHub protections and secrets, then ClamAV (section 2a).
Done when: the API starts with `APP_ENV=production` (it lists every missing or unsafe setting and refuses otherwise), `GET /healthz` answers `ok`, and the daily jobs workflow ran once (the Platform Admin overview shows "last ran").

## 2b. Notifications on phones (optional)
Off until you set the key pair. Make it once with `cd backend && go run ./cmd/admin vapid-keys`, put the three `WEBPUSH_*` values on the API host (`SECURITY_SETUP.md` section 2), and keep the private key with your other secrets. The privacy notice was updated for this (version 2): everyone is asked to accept it again at their next sign-in, so tell counsel the new text is part of the review (section 5). The phone app shows the "Notifications on this phone" switch on the profile page only when the key pair is set.

## 3. First CI run, then enforce the CSP
1. Push to a branch (your decision, not mine) and open a pull request. Every job in `.github/workflows/ci.yml` must be green. Fix or tell me what is red.
2. Use the real apps for a week with the report-only Content-Security-Policy (`web/public/_headers`, `mobile/public/_headers`). Collect the violation reports.
3. If the reports show only things you accept, rename the header from `Content-Security-Policy-Report-Only` to `Content-Security-Policy` in both files. If the API is on its own address, add it to `img-src` and `connect-src` first.
Done when: CI is green and a page of each app loads with the enforced header and nothing blocked.

## 4. Outside penetration test: what to hand the tester
- **Scope:** the API (`https://api.<domain>`), the web app, the phone app and the Android build. Out of scope: Cloudflare, Atlas, the host's own infrastructure, denial of service.
- **Accounts:** make them with the demo seed on a staging copy: `cd backend && go run ./cmd/seed -admin-email <SEED_ADMIN_EMAIL> -admin-password <SEED_ADMIN_PASSWORD> -api <staging url> -i-know-this-is-not-production`. It creates two municipalities, their admins, staff of every preset, farmers, buyers, suppliers and sample data (all fake). Give the tester two municipalities' accounts so cross-municipality attacks can be tried.
- **Where the risk is highest:** cross-municipality access (`AUTHZ_MATRIX.md`, `internal/router/testdata/routes.golden`), sign-in, two-step sign-in and sessions, invitation and reset links, beneficiary lists (encrypted PDFs), private payment pictures and their signed links, the AI assistant (provider calls, tool permissions), file uploads, the jobs endpoint.
- **Give them:** `SECURITY_STATUS.md` (what was already checked and how) and `SECURITY_AUDIT.md`. Ask for findings in the same Fixed / Partial / Open form.
Done when: you have a report; send it to me and I triage it the same way and fix what is High or Medium.

## 5. Privacy: what counsel and the Data Protection Officer need
- Counsel reviews `backend/internal/privacy/notice.txt` (a draft). It needs the operator's legal name and address and the DPO's contact (marked `[DRAFT ...]` in the text). When the text changes, bump `privacy.Version` (I do it; everyone is asked to accept again).
- Give counsel `DATA_INVENTORY.md`: every personal field, who can read it, how long it is kept, and what deletion removes. The notice claims should match it. Points worth checking: chat kept 2 years and notifications 90 days; deletion after a 14-day grace period; orders and the audit trail kept with the name removed; the AI assistant's minimal-data mode; payment pictures kept private; videos and beneficiary lists scanned for malware on the operator's own server (nothing leaves it).
- Register with the National Privacy Commission, and name the DPO. Both are yours.
Done when: counsel has marked up the text and I have published the final version.
