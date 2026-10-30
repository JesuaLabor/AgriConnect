# Manual accessibility pass (screen reader and keyboard)

Automated checks (`e2e/tests/25-accessibility.spec.ts`, axe) find roughly a third of real problems and cannot judge whether a page *makes sense*
to someone who cannot see it. This list is for a person with NVDA (Windows, Firefox or Chrome) or VoiceOver (iPhone Safari), and is the part of
the accessibility work that needs a human. Note the result of each line; file what fails.

## Setup
- Web app on a desktop with NVDA; the mobile PWA on an iPhone with VoiceOver; each once in light and once in dark mode.
- Use only the keyboard (desktop) or only VoiceOver gestures (phone) for every step below.

## Flow 1: sign in and find the community feed (farmer)
1. Sign in. Is the page title announced? Are the email and password fields announced with their labels? Is an error read out when the password is wrong?
2. Move to the main content without tabbing through the whole menu (landmarks or a skip link).
3. Open the Community Hub. Are the tabs announced as a group with the selected one named? Is "Everyone / Following" announced with its state?
4. Read the first post: author, time, topic, text, reactions and comments, in a sensible order. Is the photo's absence of a description acceptable (it has none)?

## Flow 2: write, react and comment
1. Open the post box from the keyboard. Does focus move into it, stay inside it, and return to the button when it closes (Escape)?
2. Choose a topic (the select has the name "Post topic"), type, attach a photo, publish. Is the new post announced or findable?
3. React with the keyboard. Is the pressed state announced? Open the comments, add one. Is the new comment announced?

## Flow 3: a municipality's admin approves an account
1. Open Account Approvals. Is the table readable row by row (name, role, status, action)?
2. Approve a person. Is the result announced (toast with role="status")?
3. Open the dialog for adding staff. Focus inside, Tab trapped, Escape closes, focus returns.

## Flow 4: AgriBot
1. Open the assistant. Is it announced as a complementary region named AgriBot? Is a streamed answer announced politely (not letter by letter)?
2. Ask it to propose a price. Is the card read as a group with its details? Are Confirm and Cancel reachable, and is the outcome announced?

## Flow 5: the phone app (VoiceOver)
1. Bottom tab bar: names and the selected tab.
2. Community: post actions (Like, React, Comment, Share, More) read as buttons with clear names; the sheets (comments, report) announce their title and can be closed.
3. Profile: Follow / Following state, More menu, Edit profile sheet.

## Also check
- Zoom the page to 200 percent (and pinch-zoom on the phone): nothing is cut off or hidden, no horizontal scrolling of whole pages.
- Reduce motion in the system settings: no essential animation remains.
- Read every error message aloud: does it say what to do next?
