# Farm geotag: manual test checklist

The automated tests block the Mapbox picture requests, so they never show the real satellite map. This pass covers what only a person can judge. Allow about 45 minutes. Tick a box only when you saw it, and write what you saw next to anything that fails.

## Setup
- [ ] Local stack running (`./run_project.sh`), with a real **public** Mapbox token (`pk.`, never `sk.`) in `web/.env.local` as `VITE_MAPBOX_TOKEN`, and the free tier only.
- [ ] Demo data loaded (`go run ./cmd/seed ...`, see `CLAUDE.md`): it prints one password for all demo accounts.
- [ ] Four browser profiles or windows: a **farmer**, a **verifier** (staff with "Verify farm locations": create one in Team & Invites with the "Farm verifier" preset), the **municipal admin**, and a **staff member without** that permission. Add a farmer of the *other* municipality as a fifth if you can.
- [ ] Test on a real phone as well as a desktop browser (the farmer on the phone, if you can).

## 1. Farmer: marking a farm (desktop)
- [ ] Sidebar shows "My Farms" under MY FARM; the page opens with the empty message.
- [ ] "Mark a farm" opens the editor; Save is disabled until there is a name and a valid outline.
- [ ] The satellite picture loads; place names can be turned on and off.
- [ ] Place search finds your barangay and moves the map to it.
- [ ] Zoom to a real field and tap its corners in order: each corner shows a numbered pin, the outline fills in, the area updates ("about X ha").
- [ ] Drag a corner: the outline and area follow. "Undo last corner" and "Clear" work.
- [ ] "Add a corner at the map centre" adds a corner where the cross-hair of the view is.
- [ ] Draw a bow-tie (crossing lines): the red message says the outline crosses itself, and Save stays disabled.
- [ ] Draw something tiny and something over 50 ha: each gets a clear size message.
- [ ] Type 6 crops: the message says at most 5. Type "rice, Rice, corn": it keeps two.
- [ ] Save as draft: the card shows **Draft**, the area, the barangay, the crops.
- [ ] Tab through the editor with the keyboard only: every button can be reached and has a visible focus ring.

## 2. Farmer: sending, changing, deleting
- [ ] "Send to my municipality" opens the dialog; the button is disabled until the agreement box is ticked.
- [ ] After sending: **Sent for checking**; Change and Delete are gone; the text says the municipality is checking.
- [ ] Open a **draft** and press Change: the map opens already zoomed to the farm. Change the name only and save.
- [ ] Delete a draft: a confirmation appears, then the farm disappears.
- [ ] Create 20 farms (or lower the limit in a dev build): "Mark a farm" is disabled with the message about the limit.

## 3. Verifier: the queue
- [ ] Sidebar shows "Farm Verification" with the number waiting. The staff member **without** the permission does not see it, and typing `/lgu/farms` in the address bar sends them to the dashboard.
- [ ] The Platform Admin does not see it either.
- [ ] Waiting tab: the sent farm appears with the farmer's name, area and barangay.
- [ ] Select a farm: the outline shows on the map, the map is zoomed close enough to see the shape, and the checks are listed in plain words.
- [ ] Draw two farms that overlap by half (as two farmers, or one): the second one shows **Look at this** under "Overlap with other farms", and the message names no person and no place.
- [ ] A farm much bigger or smaller than the size on the farmer's application shows the size flag.
- [ ] "Inside the municipality" says **Not available** (expected in this version).
- [ ] Read the note: it says a desk review does not prove who owns the land. Is the wording right for your municipality?

## 4. Verifier: deciding
- [ ] Verify with no visit date: the farm leaves Waiting and appears under Verified; the badge number drops.
- [ ] Verify another with a visit date: the Verified tab shows "Seen on site <date>".
- [ ] Send back with a one-word reason: an error appears. Send back with a real reason: the farm moves to Sent back and shows the reason.
- [ ] Verified tab with two or more farms: the overview map shows all outlines; clicking one selects it in the list.
- [ ] Download CSV and GeoJSON: open the CSV in a spreadsheet (accents and names look right, no formula runs if a name starts with `=`); open the GeoJSON in a viewer (geojson.io) and check the shapes sit on the right fields.
- [ ] Two verifiers: open the same farm in both, decide in one, then decide in the other: the second sees "This farm changed" and the list reloads.

## 5. Farmer: after the decision
- [ ] The bell shows a notification ("Your farm was verified" / "was sent back") that opens My Farms; the reason is readable.
- [ ] If e-mail is configured: the e-mail arrives and shows the farm name and reason but **no coordinates**.
- [ ] Sent-back farm: Change, Delete and "Send to my municipality" are available again; resend after fixing, and the old reason clears.
- [ ] Verified farm: no Delete button; changing only the name keeps it verified; changing the outline shows the warning, then the card goes back to **Draft**.

## 6. Privacy and isolation
- [ ] A farmer of the other municipality cannot see these farms anywhere. The other municipality's verifier sees an empty queue.
- [ ] In the municipal admin's Audit Trail: farm.submit, farm.verify, farm.reject, farm.list_view and farm.export entries appear with farm names but **no coordinates**.
- [ ] Browser developer tools, Network tab, as the farmer: no farm outline appears in any URL (only in request and response bodies of `/api/farms`).
- [ ] The privacy notice (version 5) shows the "Marked farms" paragraph, and an account that accepted an older version is asked to accept again.
- [ ] Settings or the account export (`GET /api/me/export`) includes `my-farms.csv`, with only that farmer's own farms.

## 7. Phone (about 360 to 400 px wide)
- [ ] My Farms: no sideways scrolling, buttons are easy to hit, the card layout reads well.
- [ ] Drawing with a finger: a tap places a corner, dragging a pin moves it, and the page does not scroll when you drag a pin.
- [ ] The consent dialog and the delete dialog fit the screen and the Send button is reachable.
- [ ] Farm Verification: the list, then the map, then the checks read in a sensible order; Verify and Send back are reachable without hunting.

## 8. Look and feel
- [ ] Dark mode: both pages are readable (chips, check rows, the amber "look at this" rows, the map controls).
- [ ] Zoom the browser to 200 %: nothing is cut off.
- [ ] Wording: read every message aloud as a farmer would. Note anything confusing in your own language.

## 9. Mapbox usage (free tier)
- [ ] After this pass, look at the Mapbox account's usage page: it stays well inside the free allowance, and the account still has no card on it.

## 10. Withdrawing, evidence, boundary and programs (added after v1)
- [ ] Withdraw verification: on a verified farm, press "Withdraw verification", give a reason of 3+ characters; the farmer sees "Sent back" with the reason and can fix and resend.
- [ ] Evidence: attach a real photo and a real PDF (a scanned title or tax declaration) to a draft farm; the sixth file is refused; Remove detaches one; the reviewer opens each file from the Farm Verification detail. A link copied from the page stops working after about 30 minutes.
- [ ] Evidence privacy: log in as another farmer or another municipality's staff and try the copied link: it must not open.
- [ ] Boundary check (only after the owner has run `boundaryimport` with a licensed dataset): a farm inside the municipality shows "ok", one half over the border shows a percentage, one far outside is flagged. Until then the row says it is unavailable.
- [ ] Apply with a farm: on a program, choose "Apply with one of my farms"; area and crops are taken from the farm. A program that requires a verified farm refuses a draft or sent-back farm with a clear message. (The apply form's screen is covered only through the API in the automated tests, so look at it by eye.)
- [ ] Reviewer: the application shows the farm name, area, barangay, crops and "verified now"; it never shows the outline.
- [ ] Verified farms box (Verified tab): totals by barangay and crop match what you verified.

## 11. The Android app (`app/`): a real phone is the only test of this part
Build: `EXPO_PUBLIC_API_URL=https://<your test API> EXPO_PUBLIC_MAPBOX_TOKEN=pk.<public token> npx expo prebuild --platform android --clean`, then `./gradlew assembleDebug`. Nothing in this section has been run on a device yet.
- [ ] Sign in as a farmer; a wrong password shows the server's message; the 6-digit code step appears for an account with two-step sign-in.
- [ ] Close the app completely and reopen it: you are still signed in. Open it in airplane mode: "Reconnecting…" (not the sign-in page); turn the network on and press "Try again".
- [ ] A non-farmer account sees "Not available in the app yet" and can sign out. A privileged account that must set up two-step sign-in is told to use the website.
- [ ] My Farms lists your farms with their status; a sent-back farm shows its reason; pull down to refresh.
- [ ] Mark a farm: the satellite map loads, a tap places numbered corners, dragging a pin moves it (the page does not scroll), Undo and Clear work, the area and the "crosses itself" / "too small" messages match the website.
- [ ] Save, then Save and send: the consent switch is required; the farm shows "Sent for checking" on the website for the verifier, and its outline matches.
- [ ] Edit a verified farm: it stays verified after a small move (same as the website).
- [ ] Sign out and check the app no longer opens the farms without signing in again; the Android "recent apps" thumbnail is not a concern for the outline (note it).
- [ ] With the Mapbox usage page open: the free allowance is not exceeded. Evidence upload, the program link and the check results are NOT in the app yet.

## Account deletion (once, on a throwaway account)
- [ ] Request deletion of a farmer who has farms, wait out (or shorten in a dev build) the 14-day period, run the daily job, and confirm in the database that the `farms` documents of that farmer are gone and nobody else's were touched.

## Result
Tester: ______  Date: ______  Browser and phone: ______

Failures and notes:
