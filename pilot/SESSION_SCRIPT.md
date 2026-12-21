# Pilot session script: farmers and one verifier on real phones (plan C1 and C3)

Who runs it: the project owner, with one helper who writes notes.
Where: a room at the municipal Agriculture Office, on **staging** (never production).
Who comes: 5 to 10 farmers with their own phones, and 1 municipal verifier (a staff member, on a laptop).
Length: 60 to 90 minutes.

Related documents (do not copy them here):
- `pilot/FARMER_GUIDE.md`: the one-page guide to hand out. It describes the website menu. The phone app differs, see "Phone map" below.
- `pilot/FEEDBACK_FORM.md`: the questionnaire for the end (section A for farmers, B for the verifier).
- `FARM_GEOTAG_MANUAL_TEST.md`: the detailed checklist for marking and verifying farms. Use it for the verifier's checks and for your own dry run.
- `ACCESSIBILITY_CHECKLIST.md`: the manual screen-reader pass. Section "TalkBack mini-pass" below is the short version for this session.
- `pilot/CHECKIN_AGENDA.md`: the weekly meetings after this session.

## Phone map (what the farmer sees in the phone app)
Bottom tabs for a farmer: **Home, Market, Orders, Chat, More**.
- **Programs** and **My Farms** are inside **More** (not tabs).
- **Finances**, **Market prices**, **Community**, **Field guides** and **Profile** are also inside **More**.
- The verifier works on the **website** (`https://<staging-web>`), not on the phone app.

## A. Setup checklist (do the day before)
Tick each line. If a line fails, do not run the session; fix it first.

**Staging**
1. `node scripts/check-staging.mjs https://<staging-api>` is green (plan A3).
2. Mapbox works on a phone: satellite tiles and place search load in the phone app (plan A6).
3. The phone app address `https://<staging-m>` opens on your own phone. Install it to the home screen once to learn how.

**Accounts**
4. One municipality only for this session. Municipal admin account exists and has two-step sign-in set up.
5. The verifier: staff account in Team & Invites using the "Farm verifier" preset (permission "Verify farm locations"). Two-step sign-in set up on the verifier's phone or yours. Test it.
6. One invitation per farmer (Team & Invites, role farmer). Use made-up e-mails you control, or share the link by Messenger. **Do not open the links yourself**: each link works once, for 72 hours. Keep a sheet: name tag number, link, status.
7. Two spare invitations for people who bring a second phone.
8. One supplier account with two or three products (name, price, stock, a photo). Created before the session.
9. Farmers need an address to place orders to. Plan: one farmer buys from the supplier and one buys from another farmer's listing.

**Content**
10. A program of type "application" is open for the municipality, with a deadline. For a second program, tick "requires a verified farm" (so you can show the difference). Created in Manage Programs by the admin.
11. At least 2 crop listings by test farmers (or yours), so the marketplace is not empty.
12. Market prices recorded for 2 or 3 crops, so a farmer sees something.

**Devices and room**
13. 3 or 4 spare phones with the app installed and Chrome set up (for people whose phone fails). Include one low-end Android.
14. A power strip, spare chargers, a Wi-Fi hotspot as a backup, a printed sheet of the staging address.
15. A stopwatch or phone timer for the helper. A pen and the notes sheet (section F).
16. Printed `pilot/FARMER_GUIDE.md` and `pilot/FEEDBACK_FORM.md`.
17. A person who speaks the local language for the read-aloud and the questions. The app is in English for the pilot: note every place where the language is a problem.

## B. Welcome and consent (10 minutes)
Read this aloud in the language people speak. Short sentences. Give people time to ask.

> "Thank you for coming. We are testing an app for farmers and the Agriculture Office. We are testing the app. We are not testing you. If something is hard, the app is wrong, not you.
>
> Today you will use the app on your phone for about an hour. You will mark a farm, send it to the Agriculture Office, apply to a program, order something and send a message.
>
> The data on this test system is for the test. The farm you mark can be a real field or an imaginary one. You choose. If it is a real field, the Agriculture Office verifier will see its outline. Nobody else will.
>
> We will watch what you do and write notes. We write what happens, not your name. Your name is not in the notes unless you agree.
>
> You can stop at any time. You do not have to answer any question. Saying no does not affect your place in any program.
>
> When you create your account, the app will ask you to accept a privacy notice. It tells you what data the app keeps, why, and how to ask for a copy or deletion. A printed copy is on the table. Read it, or I can read it to you. Ask me any question."

Then:
1. Hand out the printed privacy notice. It is the text in `backend/internal/privacy/notice.txt` (a draft until counsel signs it, plan A2). Do not rewrite it here. Do not run this session with real people until counsel has approved the version that the app shows.
2. Ask: "Does anyone want to stop or ask something?" Wait. Count the answers.
3. Write down who agreed to be named in the notes (yes or no). Photos or recordings only with an extra, separate yes.
4. For farmers who cannot read well: read the notice with them and write "read aloud" on the sheet.

## C. The farmer tasks (about 45 minutes)
Give each task one sentence at a time. Do not explain where to tap. If a person asks "where do I tap?", say "what would you try first?" Write down what they try.

For each task, the helper records the five items in section F. Start the timer when the person starts, stop when they say "done" or when 5 minutes pass (10 for task 2). If they are stuck for 2 minutes, give one hint, write the hint, and carry on. After 5 minutes, help them finish and write "helped".

| # | Task (say this) | What to watch | What to time |
|---|---|---|---|
| 1 | "Open the link you were given and set up your account." (accept invite on the phone) | Do they find the "Set your password" page? Is the password rule understood (8+ characters, not their name or e-mail)? Do they tick the privacy box without reading? Does the consent page appear? Is a link that has expired or been used confusing? | Link open to the Home screen. |
| 2 | "Mark one farm on the map and send it to the municipality." (More, My Farms) | Finding More, then My Farms. Does the satellite map load on their signal? Do they find their field? Tap to place corners, or the crosshair "Add a corner here"? Dragging a pin. Do they understand the red messages (crosses itself, too small)? The consent tick before sending. What do they think "Send" does? | Open My Farms to "Sent for checking". Also the time for drawing alone. |
| 3 | "Apply for this program." (More, Programs, then the open program, then Apply, choosing your farm) | Do they understand which program is for them? RSBSA number (do they have it?). The card photo: camera or gallery, does the photo upload on weak signal? Choosing the farm. The program that needs a verified farm: do they understand why Submit is blocked? | Open Programs to "application sent". |
| 4 | "Buy something from the supplier." (Market tab or More, Supplies; then cart and order) | Finding the supplier's product. Quantity. Delivery or pickup. Payment method choice. Do they understand they must send proof of payment later? | Product found to order placed. |
| 5 | "Send a message to the supplier (or to the farmer who sells this crop)." (Chat tab, or the Chat button on a listing) | Do they find Chat? Is the message sent (a clear sign)? Do they notice a reply? Any refusal message. | Start to message shown as sent. |
| 6 | "Show me where you would see if your farm was checked." | Notifications (bell), the My Farms status, whether the "sent back" reason is readable. Do this after the verifier has finished (section D). | Time to find it. |

Between tasks, give a 3-minute break at about the half. Phones charge during the break.

Notes on tasks:
- Task 1: after this, check the account reaches Home. If an account fails, switch the person to a spare invitation and write down what failed.
- Task 2: ask the person to say aloud what they are thinking ("think aloud"). Write their exact words.
- Task 3: do task 3 only after at least 2 farmers have a sent farm, so the verifier has work. Order the farmers so the first two finish task 2 early.
- Task 4 and 5: pairs help. One farmer sells, one buys. Tell them in advance, in a calm way, that the money is pretend.

## D. The verifier's tasks (run in parallel, on the website, about 30 minutes)
Give the verifier a laptop signed in at `https://<staging-web>`. A helper sits beside them.

| # | Task (say this) | What to watch | What to time |
|---|---|---|---|
| V1 | "Open the farms waiting for checking." (Farm Verification, Waiting tab) | Finding it. The number badge. Do they understand the check messages (overlap, size, shape, boundary "not available")? | Sign-in to the first farm open. |
| V2 | "Verify one farm." | Do they read the outline and checks? Do they understand the note that a desk review does not prove ownership? Visit date: used or not? | From opening a farm to "Verified". Write this as the per-farm verification time. Do it for 2 or 3 farms. |
| V3 | "Send one farm back to the farmer, with a reason." | A reason of 3+ characters. Can they write a reason a farmer would understand? Write the exact words they use. | Opening to "Sent back". |
| V4 | "Open one application and decide it." (Manage Programs, then the program's applications) | Can they find the farm's name, area and crops on the application? "verified now" label. Do they miss the outline (they cannot see it by design: note their reaction)? | Opening to decision. |
| V5 | "Download the list of verified farms." | CSV and GeoJSON. Do they know what to do with it? | Optional. |

Then ask the verifier the questions in `pilot/FEEDBACK_FORM.md` section B. Keep the verifier's own time estimate for how long this took "before the app" (by paper or Messenger).

Do tasks V1 to V3 while the farmers do tasks 3 to 5, so that farmers see a result in task 6.

## E. TalkBack mini-pass (10 minutes, with TalkBack on one phone)
Why: some farmers use screen readers or magnification. This is a short check. The full pass is `ACCESSIBILITY_CHECKLIST.md`.
1. Settings, Accessibility, TalkBack, turn on. (If TalkBack is not on the phone, install it from the Play Store before the session.)
2. Open the phone app. Swipe right through the Home screen. Does each item say what it is? Does the bottom tab bar say which tab is selected?
3. Go to More, then My Farms. Is the farm's status read as words (Draft, Sent for checking, Verified)?
4. Open "Mark a farm". The map itself is a picture: can a person use the "Add a corner here" button and the crosshair without seeing the map? Note what is read aloud when the area changes.
5. Open Programs, then Apply. Are all fields read with their labels? Is an error read aloud?
6. Chat: is a new message announced?
7. Write down: every control read as "button" with no name, every place where focus is lost, every message that is not announced.
Note: TalkBack gestures differ per phone. Use a person who knows them, if you can.

## F. What to write down per task
Use one row per person and task. Copy this table onto paper or a spreadsheet.

| Person (tag no.) | Task | Finished (yes / no / helped) | Time (min:sec) | Where they got stuck (screen, button) | Exact words |
|---|---|---|---|---|---|
| F1 | 2 Mark a farm | helped | 7:40 | Could not find "More" | "Where is my farm? I do not see it." |

Also write, once per person:
- Phone model, Android version, network (Wi-Fi, 4G, weak).
- First language used for help.
- Any error text seen (copy it exactly) and the time. The error may include "(reference <request id>)": copy that too. It lets you find the server log.
- Did they accept the privacy notice without reading? Did they ask a question about it?

Never write coordinates of anyone's farm, a phone number, or a password in the notes.

After the session, ask each farmer the questions of `pilot/FEEDBACK_FORM.md` section A (about 10 minutes), by voice if they prefer. Keep the free-text answers word for word.

## G. Wrap-up (5 minutes)
1. Thank them. Say what happens next: the Agriculture Office will contact them; the pilot starts on `<date>`.
2. Remind them how to get help: **Help & Support** in the app, or the Agriculture Office contact.
3. Offer to delete the test accounts and data now, if the person wants.
4. Leave nothing signed in on the spare phones: sign out, then close the app.

## H. After the session: triage (same day)
Make one list. For each finding, write one line and pick a class.

| Class | Meaning | Examples | Action |
|---|---|---|---|
| **High** (blocks the pilot) | Most people cannot finish a core task, data is lost or shown to the wrong person, or the app cannot be used on the phones in the room. | 4 of 8 farmers could not accept the invite; a farm vanished after Send; the map does not load on the usual signal; another person's data visible. | Fix with a test before the pilot starts. Re-run that task. |
| **Medium** | Many people hesitate, take more than twice the expected time, or misread a message, but they finish. | "Send" not understood; the reason text of a sent-back farm too hard; payment proof step missed. | Fix before or in the first weeks of the pilot. |
| **Later** | A wish, a rare issue, or something for after the pilot. | Bisaya translation; a different layout; extra filters. | Put on the list in `PILOT_READINESS_PLAN.md` phase E. |

How to decide:
1. Count how many of the people hit it (3 of 8).
2. Did they finish? Without help?
3. Is any personal data involved? Then it is High until proven otherwise, and also follow `INCIDENT_RESPONSE.md` if data was shown to the wrong person.

Done when (plan C4): no open High finding, and these numbers are written down: the median time to mark and send a farm (task 2), and the median time per verification (V2).

Write the triage result in a new file `pilot/SESSION_RESULTS.md` (date, number of people, the table above, the two numbers).
