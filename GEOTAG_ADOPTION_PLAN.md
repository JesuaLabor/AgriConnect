# Farm geotag adoption: implementation plan

Goal: more farmers manage to mark their farm, from the phone, in the field, and verifiers keep up. Six items, built together in one round, each with tests and a UI quality bar. Status: BUILT (not committed). All six items are in: staff-assisted marking, turnaround target and ordered waiting list, web walkthrough (`HowToDialog`), phone walkthrough (`HowToSheet`), Walk the edge and offline drafts; specs 61 and m28. Deviations from this plan: the farmer search needs 3 characters; the farmer's first edit (not only a send) ends staff access to an assisted draft; assist edits carry `version` (409 on a change); the banner wording was corrected; the assist list shows drafts only (a sent farm leaves it).

Rules that still apply: the outline privacy invariant (a ring or centroid never in logs, errors, metrics, audit, notifications, e-mail, or any answer except to the owner and that municipality's `farms.verify` holders); new personal data goes to `DATA_INVENTORY.md`, `my_export.go`, the anonymizer and the privacy notice; new routes in `routes.golden` + an `AUTHZ_MATRIX.md` row + a cross-tenant test; new audited action in `models/audit_events.go` + a web label; no emoji in UI (`<Icon>`); every close button is `CloseButton`; no commit or push without the owner's go-ahead.

---

## The six items

### G1. "How to mark your farm" walkthrough (phone + web)
- First visit to My Farms "Mark a farm" shows a 3-step sheet: 1) find your place (search or "Use my location"), 2) tap each corner (or walk the edge, G2), 3) check the size and send. Picture per step (simple SVG drawn in the app's colours, no photos), one sentence each, "Next" / "Skip", a "Show me again" link on My Farms.
- Seen-state in `localStorage` per device (not personal data; no server field).
- Files: `mobile/src/screens/farms/HowToSheet.tsx`, `strings.ts`; web `components/farms/HowToDialog.tsx` (shared `Modal`). Words live in the strings files so the Bisaya pass later is one file.

### G2. Walk the boundary with GPS (phone only)
- In the phone editor a second mode next to "Tap corners": **Walk the edge**. Start -> the phone records a point when it moved 5 m or more and the reported accuracy is 15 m or better; poorer fixes are skipped and the screen says "Waiting for a better GPS signal (now about N m)". Pause / Resume / Finish. Finish closes the ring, simplifies it (Douglas-Peucker 2 m, at most 100 corners, the server's limit) and drops the farmer into the normal edit view to fix corners.
- Before starting: a plain explanation of why location is asked and that the path stays on the phone until they save. Denied permission -> message with how to allow it, and tap mode still works.
- Screen stays on during a walk (`navigator.wakeLock`, ignored if refused). Works without signal (GPS needs none); map tiles may be blank, the path is still drawn on a plain background.
- Pure helpers in `mobile/src/utils/walkPath.ts` (accept/reject a fix, distance, simplify, close the ring) with unit tests; the result goes through the existing `fieldGeometry` checks (crossing, size, Philippines).
- Capacitor shell: add the location permission to the Android manifest via the Capacitor config (no hand edit of generated files).

### G3. Save a draft on the phone when offline
- If saving fails for lack of connection, the outline, name and crops are kept on the phone as ONE pending draft per farm being edited (Dexie table `farmDrafts`, new Dexie version), with a banner "Saved on this phone. It will be sent when you are online." and a Send now button when online. Nothing is sent automatically to the team: going online only saves the farm as a draft on the server; sending to the municipality still needs the farmer's own press and consent.
- The phone already erases Dexie at sign-out and on a different person signing in (`db/userData.ts`): add the table there. A kept draft is the farmer's own data on their own phone; it is never put in the API cache, logs or the service worker.
- `DATA_INVENTORY.md`: one row ("farm draft outline, on the farmer's phone only, until saved or sign-out").

### G4. Staff-assisted marking (web, verifiers)
- A verifier (`farms.verify`, own municipality) opens **Help a farmer mark a farm** on `/lgu/farms`, picks an approved farmer of their municipality (search by name, uses the admin user list with `q`), draws the outline with the farmer present, and saves. The farm is created as a **draft owned by the farmer**, with `assistedBy` (staff id) and `assistedAt`.
- Consent stays with the farmer: staff can never send it to the team. The farmer sees it in My Farms with a "Marked with help from your municipality" note and sends it themselves (the existing consent checkbox). Staff can edit or delete only an assisted draft they made, until the farmer sends it.
- Backend: `POST /api/lgu/farms/assist` (`teamActor` + `farms.verify`; farmer must be approved, role farmer, same tenant: otherwise 404 like an unknown id; the farmer's 20-farm cap applies), `PUT/DELETE /api/lgu/farms/assist/{id}` (only `assistedBy == actor` and status draft). Audited `farm.assist_create|assist_update|assist_delete` (ids and counts only, never the outline). Farmer is notified in-app ("Your municipality marked a farm with you. Check it and send it when ready."), no outline in it.
- A draft created this way IS visible to the staff member who made it (an exception to "a draft is never listed for the team"), and only to them: a separate list `GET /api/lgu/farms/assist` (their own assisted drafts). The team list, counts and funnel stay drafts-free.
- Data: `assisted_by`, `assisted_at` on farms -> `DATA_INVENTORY.md`, `my-farms.csv` gets an "assisted" column (yes/no, never the staff name), anonymizer unchanged (the farm is deleted with the account).

### G5. Verifier turnaround target
- Tenant setting `farmTargetDays` (default 5, 1 to 30; tenant admin, Settings) shown on `/lgu/farms`: the waiting list sorts oldest first and marks farms past the target ("Waiting 7 days, target 5"); the funnel box shows the median against the target; `approvers.remind` uses the target instead of the fixed 3 days (still at most once per 3 days). Audited `tenant.settings` like the other tenant settings.

### G6. Municipal boundary check: prepare only
- No code: a one-page request the owner sends the municipality (`pilot/BOUNDARY_DATA_REQUEST.md`: what format, the licence wording we need, how it will be used and that it stays inside the app). When a licensed file arrives, `go run ./cmd/boundaryimport` loads it and the existing check switches on.

---

## UI/UX quality bar (every screen in this round)

Reviewed by the frontend dev against this list, then by a separate UX pass before code review:
- **Phone first:** 360 px wide with no sideways scroll; tap targets at least 44 px; primary action reachable by the thumb (bottom of the screen, sticky); one primary action per screen.
- **Plain words:** short sentences a farmer understands; no jargon ("outline", "polygon", "GPS accuracy" become "edge of your farm", "signal"); every error says what to do next; numbers in hectares with one decimal.
- **States:** every screen has loading, empty, error, offline and success states designed, not defaulted. Offline is a calm notice, never a red error.
- **Feedback:** GPS walk shows live distance walked, corners recorded and signal quality as words (good / fair / weak) plus a number; never colour alone.
- **Accessibility:** labels on every control, `aria-live` for the walk status and save results, focus moved into sheets and back, the same names in the accessible tree as on screen (WCAG 2.5.3), contrast 4.5:1, works in dark mode. The walkthrough and the walk mode are added to the axe scans (`25-accessibility`, mobile `m9`).
- **Consistency:** existing components only (`Sheet`, `ConfirmSheet`, `Modal`, `CloseButton`, `Icon`, `StatusPill`, `.manage-*` / `pf.css` patterns); no new colours outside the tokens.
- **Honesty:** "verified is not proof of ownership" stays visible where the farm is sent and in the assisted note.

---

## Tests (how errors and bugs are kept out)

| Item | Unit | Backend (Mongo, `TEST_MONGO_URI`) | e2e |
|---|---|---|---|
| G1 | strings present, seen-state helper | none | phone + web: shown once, Skip, "Show me again", axe |
| G2 | `walkPath.ts`: reject poor fixes, 5 m spacing, simplify to <= 100, ring closes, crossing walk refused | none | phone: a stand-in for `navigator.geolocation` walks a square -> farm saved with the right area; permission denied -> tap mode offered |
| G3 | draft store/clear helpers | none | phone: go offline, save -> banner + kept draft; online -> Send now saves a server draft (not sent to the team); sign-out erases it; another person signing in never sees it |
| G4 | none | create for own-tenant farmer; other tenant's farmer = 404; pending/rejected/buyer = 404; staff without `farms.verify` = 403; Platform Admin = 403; staff cannot submit; edit/delete only own assisted drafts and only while draft; cap of 20; audit entries carry no outline (marshal test); notification text has no outline; team list/counts/funnel never include it | web: verifier marks for a farmer, farmer sees the note and sends with consent; `30-tenant-isolation` case; `routes.golden` |
| G5 | target label helper | setting bounds, reminder uses the target, audit | web: past-target marker shown |

Each new guard gets a mutation check (break it on a `.bak` copy, see the test fail, restore). Then the full gate: backend `go build/vet/test` with no SKIP, `govulncheck`, web and mobile lint/tsc/unit/build, CI guards (`check-emoji`, `check-close-buttons`, `check-no-danger`, `check-bundles`), full e2e (`cd e2e && npm test`) and `E2E_COPIES=2`. Finally a browser pass in Chrome at phone width on the throwaway stack (walkthrough, walk mode with a simulated path, offline draft, assisted marking).

---

## Order and team

| Step | Who | What |
|---|---|---|
| 1 | product-analyst + UX pass | acceptance criteria per item, final wording of every string, the walkthrough pictures' content |
| 2 | backend-dev | G4 API + G5 setting, tests, audit keys, golden, AUTHZ row, DATA_INVENTORY/export |
| 2 (parallel) | frontend-dev (phone) | G1 phone, G2, G3 |
| 2 (parallel) | frontend-dev (web) | G1 web, G4 screens, G5 display |
| 2 (parallel) | tech-writer | G6 request page, CLAUDE.md paragraph, privacy notice wording proposal (assisted marking, phone drafts) for counsel |
| 3 | test-engineer | e2e specs above, mutation checks |
| 4 | code-reviewer + security-reviewer + UX review | in parallel; findings back to the owner role; at most 3 loops |
| 5 | qa-lead | full gate + browser pass, PASS/FAIL verdict, `TEST_REPORT.md` section |
| 6 | owner | decide commit/push |

## Decisions taken in this plan (change any before building)
1. Assisted farms are drafts the **farmer** sends; staff never send on a farmer's behalf.
2. Offline drafts stay on the phone and are saved to the server only when the farmer presses Send now (not automatically).
3. GPS walk is phone only; the web keeps tap-to-draw.
4. Walk thresholds (5 m spacing, 15 m accuracy, 2 m simplify) are first guesses, tuned in the farmer sessions.
5. The privacy notice change (assisted marking, phone drafts) is a proposal for counsel; `privacy.Version` is bumped only when counsel signs off, as before.

## Not in this round
Bisaya translation (after the pilot), boundary check code (waits for a licensed file), photos of the farm in the walkthrough, a staff-side delete of sent farms.
