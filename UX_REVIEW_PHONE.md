# UX / QA review: phone clients (PWA `mobile/` and Expo `app/`)

Date: 2026-12-20. Method: code reading of both clients, `npm run build` of `mobile`, and Playwright screenshots at 360 and 390 px of the static screens with the API blocked (sign-in, register, privacy, loading). No source file was changed, no backend or MongoDB was started. Screenshots: `/tmp/claude-1000/s/989060112536/scratchpad/ux-phone/` (`login-360.png`, `login-390.png`, `register-360.png`, `register-390.png`, `privacy-360.png`, `privacy-390.png`). The consent, reconnecting and signed-in screens were NOT rendered (they need a session); those findings come from code and are marked **(inferred)**.

Scope notes: the PWA has the same 6 bottom tabs for every role. Farmers are the main persona. The Expo app has only sign-in, My Farms and a farm editor.

## Top 10 (most important first)

1. **P-01** The offline queue turns any server refusal into "saved offline" and one bad item blocks the whole queue forever (finance and crop listings).
2. **P-02** The finance screen is broken: it sends `description` and free-text categories. The server refuses it, and the entry then sits as "Pending Sync" for good.
3. **P-03** The dashboard shows made-up content as fact: "Good harvest weather reported in Central Luzon" and a fake "Palay ₱22.50 / kg" price.
4. **P-04** There is no "Forgot password" on the phone (web has one). A farmer who forgets the password is locked out of the pilot client.
5. **P-05** The same 6 tabs for every role. Buyers and suppliers get "Finances", and staff and admins get a shopping app. Farmers have no tab for My Listings, Orders or Prices.
6. **P-06** Order actions that cannot be undone (Cancel, Decline, Payment received) run on one tap with no confirmation. "I have paid" gives no review step.
7. **P-07** Expo: "Save and send for checking" can leave a duplicate farm behind when the send step fails and the farmer retries.
8. **P-08** Offline and reconnecting screens give long silent waits and mixed wording ("Offline Mode - 0 items queued"; a loading screen for up to about 24 s with no network).
9. **P-09** Wording is built for English-fluent office users: "LGU Jurisdiction", "Regional Hub", "Upvotes", "Quote", "Wholesale Buyer". Nothing is ready to translate.
10. **P-10** Small type and low-contrast text (10 to 11 px labels, 11 px tab labels and descriptions) plus 20 px checkboxes on the sign-up screen.

## Quick wins (each S effort)

- Dashboard: delete the weather pill and the fake price fallback (P-03).
- Queue: only queue on network errors, and on a 4xx drop the item with a visible message (P-01). Also change `break` to skip refused items.
- Finance screen: send `title` and the server's category list, or hide the Finances card until it is fixed (P-02).
- Add a "Forgot password?" link that opens the web reset page (P-04).
- Add a confirm sheet for Cancel and Decline, and for "Payment received" (P-06).
- Raise `.input` font to 16 px and `.empty-desc`, tab labels and chips to 12 px or more (P-10).
- Expo: remember the created farm id after a failed send (P-07), and add `useSafeAreaInsets` in place of `paddingTop: 48` (E-02).
- Replace "LGU Jurisdiction" with "Your municipality" (P-09).

---

## Findings (ranked)

### P-01 Offline queue hides refusals and a bad item blocks everything behind it
- Severity: **High**. Effort: **M**.
- Where: `mobile/src/screens/MarketplaceScreen.tsx:208-245` (listing), `mobile/src/screens/FinancialTrackerScreen.tsx:66-95` (finance), `mobile/src/contexts/OfflineContext.tsx:59-77` (sync loop, the `break` at line 76).
- What the user experiences: a farmer posts a crop, the server says no (bad photo address, validation, wrong role, 429). The form closes as if it worked and the crop shows as "Pending Sync". Nothing ever tells them it was refused. The sync loop stops at the first failing item, so a refused finance entry also blocks every listing queued after it. The banner says "N items ready to sync" with a "Sync Now" button that fails silently every time.
- Evidence: the `catch (err)` branch of both handlers always enqueues, whatever the error. In `triggerSync` any exception, including a 400, runs `break` ("Stop on network failure"). A stored `data:` photo preview (`photos: [sellImagePreview]`) is sent when the upload did not happen. **(inferred)** the server refuses it, because picture addresses must be this app's own uploads (`uploadURLs`, see CLAUDE.md "Input and API hardening").
- Fix: in both catch blocks queue only when `!err.response` (network) or status is 408, 425, 429 or 5xx. For other errors keep the form open and show the server text. In `triggerSync` treat a 4xx as "rejected": delete the item and the placeholder row, add a toast "One saved item was refused: <reason>", and `continue`. Never queue a `data:` photo (upload first, or say "photos need a connection").

### P-02 Finance screen posts the wrong shape (known issue, confirmed)
- Severity: **High**. Effort: **M**.
- Where: `FinancialTrackerScreen.tsx:60-66` (payload `description`, `category: 'Harvest Sale'`), `mobile/src/api/index.ts:377-383`, `:164-206` (category is a free-text box).
- Experience: the farmer fills the form, taps Save, the sheet closes, the row appears with "Pending Sync" and never leaves it (see P-01). Totals include that unsynced row, so Net profit is wrong. Buyers and suppliers also see Finances, but the API is farmer-only, so for them every entry fails the same way **(inferred from the CLAUDE.md note "farmers only")**.
- Fix: use `/api/finances/entries` and `title`; category as a picker of the server's list (income and expense sides differ: `produce_sale`, seeds, fertilizer, labor, equipment, other); hide the dashboard card for non-farmers; exclude `pendingSync` rows from the totals or label them "not counted yet"; client rules from `financeUtils.ts` (amount over 0, no future date). The shared code in `packages/shared` is not used by `mobile/`, so either copy the rule helpers or move this screen to the Expo plan.
- Related: the entry date is always "now" (no date picker), so a farmer cannot log last week's sale.

### P-03 Invented content on the home screen
- Severity: **High** (trust). Effort: **S**.
- Where: `DashboardScreen.tsx:80` ("Good harvest weather reported in Central Luzon"), `:134` (fallback card "Palay (Dry) · ₱22.50 / kg, Central Luzon benchmark rate" shown whenever the prices list is empty or the call failed, because `.catch(() => [])`).
- Experience: a farmer in Bukidnon (Mindanao) reads a weather claim about another island and a price that nobody recorded. Prices drive selling decisions, and the product rule elsewhere is "never show an unsourced figure as fact".
- Fix: delete the weather pill. Replace the fallback with "No prices recorded for your region yet" and a real error state ("Could not load prices. Tap to retry"). Filter the dashboard prices to the person's own region (`regionCode`); today it takes the first 3 of any region.

### P-04 No password recovery on the phone
- Severity: **High**. Effort: **S** (link) / **M** (screen).
- Where: `LoginScreen.tsx` (no link; grep finds no "forgot" in `mobile/src`), `app/src/app/sign-in.tsx` (also none). Web has `ForgotPasswordModal`.
- Experience: a farmer who forgot the password has no path. Low-literacy users forget passwords often. Reset e-mail links open in the browser anyway.
- Fix: add "Forgot password?" under the password field that calls the existing reset-request endpoint (same as `web/src/components/ForgotPasswordModal.tsx`) and says "We sent a link to your e-mail". Also add a show/hide password toggle on both clients (sign-in screenshot confirms none).

### P-05 One tab bar for every role; farmer's own work is buried
- Severity: **High**. Effort: **M**.
- Where: `BottomTabBar.tsx:9-16` (the same six tabs for all), `DashboardScreen.tsx:85-125` (same quick actions for all).
- Experience: Home, Market, Community, Chat, Supplies, Profile. A farmer's most frequent jobs (my crop listings, orders, prices, calendar) are 2 to 3 taps away behind Market or Dashboard cards. "Orders" has no entry on the dashboard at all (only reachable from inside Market and Supplies headers **(inferred from the routes; I did not find a link elsewhere)**). "Supplies" is a tab for suppliers, who cannot buy, and has no "My Products" manage screen on the phone (the grep finds only listing creation for farmers). Staff and admins get the farmer shell with no governance function and Finances, Prices and Market they cannot use; the app's Expo "not available yet" screen is clearer than this.
- Fix: role-based tabs (data driven): farmer = Home, Market, Orders, Chat, More (Community, Prices, Finance, Farms, Guides, Profile); buyer = Home, Market, Orders, Chat, Profile; supplier = Home, My Products (needs a screen), Orders, Chat, Profile; staff and admins = a "use the website" screen. Six tabs at 360 px leaves about 60 px per tab; five is safer. Show the unread badge also on Orders.
- Positive: `isPurchaser` gating of Buy and Cart is correct and consistent with the server.

### P-06 Irreversible actions and payments have no confirmation or review
- Severity: **High** (payments trust). Effort: **S**.
- Where: `OrderDetailScreen.tsx:49-54, 91-93` (cancel, decline, confirm receipt run immediately; `danger` only changes the button style to secondary), `OrderPayment.tsx:78-87` ("Payment received", "Payment not received"), `:70-74` ("I have paid"), `ProduceCartScreen.tsx:25-40` ("Place orders").
- Experience: one mistaken tap at the bottom of the screen cancels an order or marks it paid, and a paid order can never be cancelled. A seller marking "Payment received" has no reminder to check their GCash/bank first. The buyer's "I have paid" is not preceded by a summary (who, how much, which method). The cart places one order per crop in a loop with no review of the total per farmer, and on partial failure leaves a long joined error string.
- Evidence of what is good: the reference number is required, the seller's account and QR are shown only once the order exists, the seller is the only one who confirms, and the server decides which actions exist.
- Fix: a confirm `Sheet` for Cancel, Decline, "Payment received" ("Only tap this if the money is in your account. This cannot be undone.") and "I have paid" (show the total and method). On the cart, show a per-farmer summary before sending and a list (not a joined string) of what failed. Put a short note near payments: "AgriConnect does not hold your money. Pay the seller directly; the seller confirms receipt." **(wording is a suggestion, check with the pilot owner)**.

### P-07 Expo: "Save and send" leaves a duplicate farm if sending fails
- Severity: **Medium**. Effort: **S**.
- Where: `app/src/app/farm.tsx:41-49`.
- Experience: `save(true)` creates the farm (`farmsApi.create`) and then `submit`. If submit fails (no signal, 429 at 10 a day, a rule error), the error shows but `farm` state is still `null`. Tapping the button again creates a second farm. Cap is 20 farms. After closing, the list shows a draft the farmer does not expect.
- Fix: after `create` succeeds store it (`setFarm(saved)`) before calling `submit`; on submit failure say "Your farm was saved as a draft. Sending failed: <reason>. Try again."
- Related: the consent switch only appears after the map and "Save and send" is simply greyed with no reason; show "Tick the box above to send" next to it. The "Edit" button on a verified farm is offered but canSend is false there, so the farmer cannot send the changed farm back **(inferred from `canSend` and the CLAUDE.md rule that a changed outline of a verified farm becomes a draft)**: add a send button for that state.

### P-08 Offline, reconnecting and loading states
- Severity: **Medium**. Effort: **M**.
- Where: `App.tsx:50-57`, `ReconnectingBanner.tsx`, `OfflineBanner.tsx`, `CacheNote.tsx`; `app/src/app/_layout.tsx:12-21`.
- Experience, from the screenshot with the API blocked: the app showed the green "Loading your farm dashboard..." screen at 2.5 s (`login-360.png` first run). With the retry design in CLAUDE.md the loading screen can last up to about 24 s before "Reconnecting" appears **(inferred from retry timing; not measured to the end)**. Meanwhile there is no hint and no button. On a poor rural connection this looks frozen. Further:
  - Offline banner text "Offline Mode - 0 items queued" reads as technical; the banner is a fixed strip that pushes the content down, and `Sync Now` is 11 px tall (about 20 px) **(inferred from `.offline-sync-btn` CSS)**.
  - `CacheNote` is 11 px grey text. A farmer may read an old price as current. Show the age in words ("Saved 3 days ago") and use a visible colour.
  - Dashboard prices and posts do not use `loadCached`, so offline they just disappear (the `.catch(() => [])` also hides errors).
  - Writes say "Requires internet" on the button, which is good; Chat shows "Offline: connect to send", also good.
  - Expo: Reconnecting screen is clear, but the main My Farms screen has no offline or cached state at all: an error Notice plus an empty list that says "You have not marked a farm yet", which is untrue when the list failed to load (`farm.tsx` in `index.tsx`: `setFarms((f) => f ?? [])` after an error).
- Fix: after 4 s of loading show "Still trying to connect..." with "Try again" and "Sign in again" buttons; plain wording for the banner ("No internet. Your changes will be sent when you are back online."); bigger Sync button; use `loadCached` on the dashboard; in Expo distinguish "failed to load" (retry button) from "empty".

### P-09 Wording and literacy
- Severity: **Medium**. Effort: **M** (copy), **L** (translation).
- Where: `RegisterScreen.tsx:163` ("Your LGU Jurisdiction"), `DashboardScreen.tsx:55-62, 74-77, 86, 93, 165` ("Regional Hub", "Wholesale Buyer", "Agri Supplier", "Forum", "Upvotes", "Quick Actions", "Community Q&A"), `OrderDetailScreen`/`orders.ts` ("Quote", "Decline"), `FinancialTrackerScreen` ("Net Profit / Loss"), `LoginScreen.tsx:25` ("Cannot reach server. Please make sure the backend is running" shown to farmers), `sign-in.tsx` ("authenticator app", "recovery code", "enrollment").
- Experience: "LGU", "backend", "authenticator" mean nothing to many farmers. Messages blame the person ("make sure the backend is running"). Many strings are in one language, with no i18n layer, so Bisaya later means touching hundreds of strings.
- Fix: plain words: "Your municipality or city", "Prices near you", "Questions and answers", "Likes", "Delivery fee offer"; sign-in network error = "No internet. Check your connection and try again." Pair the main icons with words (done well on the tab bar). Introduce a string table (e.g. `t('key')` over one `en.json`) now, even before Bisaya exists, starting with the farmer screens. Keep sentences under about 12 words.
- Good: order status shown in words (`StatusPill`), errors come in sentences, the empty states say what to do.

### P-10 Type size, contrast and tap targets
- Severity: **Medium**. Effort: **S**/**M**.
- Where: `mobile/src/index.css` (10 px: `.pending-badge`, `.post-preview-cat`, lines about 218, 972, 1078; 11 px: `.tab-label` 281, `.empty-desc` 678, `.quick-sub` 939, `.preview-sub`, `.stat-label`, `.offline-sync-btn`; `.input` 15 px at 387-394), `PrivacyCheckbox` / `reg-privacy` (20 px box).
- Evidence: Playwright at 360 and 390 px found that sign-in has no control under 44 px, which is good. The register screen has a 20x20 privacy checkbox and a 39 px or 18 px high "privacy notice" link. The privacy page "Back to sign in" link is 19 px high. `.btn-action` ("+ Log", "+ Add") is padded 4 px (about 26 px high) **(inferred from CSS, not measured)**; CLAUDE.md says a global 52 px minimum applies to the web app but this is the PWA's own stylesheet.
- Experience: older farmers in sunlight cannot read 10 to 11 px grey text, which carries important information (status, saved-copy age, prices' region). On iOS, inputs under 16 px zoom the page on focus **(inferred; the app targets Android first)**.
- Fix: base sizes 14 px minimum for secondary text, 16 px inputs and buttons, 12 px absolute minimum; 44 px minimum on `.btn-action`, `.see-all`, `.back-btn`, the checkbox row (make the whole label the target), and links. Placeholder colour on the sign-in inputs is light grey on beige; darken it.

### P-11 Keyboard and small-screen forms
- Severity: **Medium**. Effort: **M**.
- Where: `index.css:700-709` (`.modal-sheet` bottom sheets, `max-height: 88dvh`), `FinancialTrackerScreen.tsx:176-244` and `MarketplaceScreen.tsx` sell modal, `ChatScreen.tsx:102-110`, `Sheet.tsx`.
- Experience **(inferred; I could not open a real keyboard)**: `dvh` follows the visual viewport on current Chrome Android, so the sheet shrinks when the keyboard opens, but the Save button sits at the bottom of a scrolling sheet: the farmer must scroll with the keyboard up to find it. The finance and listing forms are hand-made modals (no focus trap, no Escape, tapping the backdrop silently discards typed data), while `Sheet` has a focus trap. In the chat the input row is at the bottom of the screen and is fine; but the bottom tab bar stays visible above the keyboard on some Android builds **(inferred)**, taking about 70 px of a small viewport.
- Fix: make the primary button sticky at the bottom of the sheet (the web uses `.manage-form-actions` for this); use `Sheet` for all forms; ask before closing a dirty form; `inputMode="decimal"` on every amount; `enterKeyHint="next"/"done"`; hide the tab bar while an input is focused.
- Good: phone fields use `type="tel"`, `inputMode`, and `autoComplete` where seen (checkout, register).

### P-12 Sign-up screen is long and uses an office concept
- Severity: **Medium**. Effort: **M**.
- Where: `RegisterScreen.tsx` (screenshot `register-360.png`).
- Experience: three role cards take over one full screen before a single field. The Supplier card wraps on its own row. A farmer must pick a place from nested lists before the form ends. The role pictures are friendly, which helps. Privacy consent is a 20 px checkbox.
- Fix: put the role cards in a horizontal 3-up row at 360 px (shorter), keep the primary button visible (sticky), make "Your municipality or city" a search box (PSGC search exists: `/api/locations/search`), and enlarge the checkbox row.

### P-13 Dashboard hierarchy and consistency with the web
- Severity: **Medium**. Effort: **M**.
- Where: `DashboardScreen.tsx`.
- Experience: a large green hero (brand, role chip, greeting, weather pill) pushes "Quick Actions" below the first screen on a 640 px high phone **(inferred from CSS, not measured)**. "Sign out" is a big button at the bottom of the home screen. The home screen has no "My orders waiting for me", no "money to confirm", no unread count, and no farm status (My Farms exists only in Expo). Terms differ from the web: web says "My Listings", "Community", "Field guides"; phone says "Forum", "Marketplace", "Finances", "Financial Tracker" (title) vs "Finances" (card).
- Fix: replace the hero weather with "To do" cards driven by real data: orders to answer, payments to check, price alerts that fired. Use the web's names. Move Sign out to Profile only (it is already there too).

### P-14 Features the phone does not have compared with the web
- Severity: **Medium** (product gap). Effort: **L** each.
- Evidence: routes in `App.tsx`. Missing on the phone PWA: Farm Calendar, Rotation Planner, Field Report, Farm geotag (My Farms, only in Expo), program applications (apply, status), supplier My Products (manage list), farmer My Listings manage (edit and delete are possible per CLAUDE.md, but there is no Pause or Resume and no stats), "forgot password", multi-account switching, support for staff.
- Experience: the pilot promise is government programs and farm verification; a farmer on the phone PWA cannot apply to a program or see the status of their farm, and the Expo app cannot do anything else. Farmers must switch clients for farms vs shopping vs chat.
- Fix: decide per `EXPO_APP_PLAN.md` what stays in the PWA until the Expo app replaces it; for the pilot at least add: Programs list + apply + status (PWA), "My Farms" link that opens the web `/farms` (S, as an interim), and the supplier's My Products. Show a clear "Use the website for ..." card for gaps (M, S).

### E-01 Expo: no consent, sign-up, recovery or role handling beyond farmers
- Severity: **Medium**. Effort: **M**.
- Where: `app/src/app/sign-in.tsx`, `not-yet.tsx`, `_layout.tsx:23-30`, `app/src/api/client.ts:78`.
- Experience: sign-in has no "Create account" and no "Forgot password" (see P-04). An account that must accept the privacy notice is told to "open the AgriConnect website" (the only path); because the PWA has a `ConsentScreen`, a farmer who uses only the app is stuck until they find the website. Enrolment of two-step sign-in also needs the website (the message is fair, but a farmer account cannot be required to use it; staff cannot use the app at all). Buyers, suppliers and staff see "Not available in the app yet" with only a Sign out button.
- Fix: add a consent screen to the app (the notice text endpoint exists), a Forgot link, and on `not-yet` a button that opens the web app (`Linking.openURL`) and the PWA.

### E-02 Expo: layout details (inferred, not rendered)
- Severity: **Low-Medium**. Effort: **S**.
- Where: `index.tsx:38` and `farm.tsx:60` (`paddingTop: 48`), `sign-in.tsx:30` (`KeyboardAvoidingView behavior={Platform.OS === 'ios' ? 'padding' : undefined}`), `app.json` (no `softwareKeyboardLayoutMode`; I found only `orientation`).
- Experience **(inferred)**: a fixed 48 px top padding is wrong on a phone with a tall camera cut-out or a short status bar; Android keyboard handling depends on the platform default of `resize` for the Expo SDK and the edge-to-edge mode in recent SDKs, where `behavior: undefined` may leave the Password field and the Sign-in button under the keyboard. The sign-in uses a `ScrollView`, which limits the harm.
- Fix: `useSafeAreaInsets()` for top padding; set `behavior="padding"` (or `height`) for Android when edge-to-edge is on and test on a real device at 360 dp with the keyboard open.

### E-03 Expo: My Farms and map editor details
- Severity: **Low-Medium**. Effort: **S**/**M**.
- Where: `index.tsx`, `farm.tsx`, `FarmMap.tsx`.
- Notes: (a) status text and colour: the colour carries "verified/rejected" but the word is also written, good. (b) A rejected farm shows "Sent back: reason" in the error style, which is right, but there is no "Fix and send again" wording. (c) Delete uses `Alert.alert` (good). (d) The editor places the long instruction text above the map, the corner count below it, and the buttons (Undo, Clear all, Save) below that; with a tall map the farmer scrolls past the map to reach Undo **(inferred)**. Dragging a pin inside a `ScrollView` can scroll the page instead of the pin **(inferred; needs device test, the code uses a WebView bridge)**. (e) "Clear all" wipes every corner on one tap with no confirm (`setRing([])`); Undo exists but only for one corner at a time. (f) The map's tile budget message ("budget") asks the user to "Close and reopen" with no explanation of why. (g) "My Farms" has no pull to refresh hint, and no list count or empty-state call to action (there is a button above, which is fine).
- Fix: confirm on Clear all; Undo/Redo buttons beside the map (sticky); locate-me ("Use my location") would greatly help a farmer standing in the field **(suggestion; needs a privacy check since location is sensitive)**.

### P-15 Chat, community and lists (smaller points)
- Severity: **Low**. Effort: **S** each.
- Chat (`ChatScreen.tsx:90-110`): message time is 10 px; the send button is `width:auto` with a spinner; no "message sent" tick or "not sent, tap to retry" bubble (it shows an error box under the input instead). Good: 2000 character limit, offline disabled input, reason shown for 400/403/429.
- Orders (`OrdersScreen.tsx`): stage tabs scroll sideways, "Quoted" and "To pay" are unclear for a farmer; use "Waiting for fee", "Waiting for payment". The 6-char `#ABC123` id is shown with no use. No pull to refresh. Good: Buying/Selling switch only when both exist.
- Dashboard cards: whole-card `onClick` on a `div` for post previews (`:158-166`, not a button, no keyboard or role) **(a11y)**.
- Loading: spinners without a text label in many screens; Android TalkBack says nothing **(inferred)**.
- Tab bar: the unread badge is hand-styled inline (`BottomTabBar.tsx:44`, `#b91c1c` on white, 10 px), the tab bar's bottom padding is `sp-4 + safe-area`, which makes the bar tall (about 70 px) on small phones; the tab button height is about 48 px so tap size is fine. Good: `aria-current`, an `sr-only` unread count.
- Language of notifications: server titles may start with an emoji; the PWA strips it (`stripEmoji.ts`), good.

## Consistency with the web (summary)
- Same: purchaser rules, order status machine and wording, payment rules (only the seller confirms), 2000 character chat limit, retry hints for 429, privacy consent.
- Different: names (Forum vs Community, Financial Tracker vs Farm finances), finance and calendar data model, no programs, no forgot-password, different empty and error wording, dark mode is not present in the phone screens I read **(inferred; grep did not look for it)**.

## Not checked
- No real device, no TalkBack, no real keyboard, no network throttling, so all keyboard-cover, scroll and performance statements are inferred.
- Signed-in screens (dashboard, orders, finance, community) were not rendered; they would need the API.
- Contrast was judged by eye and by CSS values, not measured, except for the sign-in and register screenshots.
- I did not review Capacitor packaging or the service worker offline fallback page.

## Handoff
- **Summary:** 15 PWA findings and 3 Expo findings, ranked. The most serious are P-01 and P-02 (data the farmer thinks is saved but is not, and a queue that blocks), P-03 (invented weather and price), P-04 (no password recovery), P-05 (no role-based navigation) and P-06 (no confirmation on payment and cancel actions).
- **Files changed:** only this file, `/home/jesua/Documents/My Personal Project/AgriConnect/UX_REVIEW_PHONE.md`. (`mobile/dist` was rebuilt by `npm run build`; it is git-ignored.)
- **Tests:** none added. Build of `mobile` passed. Screenshots at 360 and 390 px under `/tmp/claude-1000/s/989060112536/scratchpad/ux-phone/`.
- **Next role:** `frontend-developer` for P-01 to P-06 and P-10 (quick wins first), then `test-engineer` for a mobile e2e that proves a refused offline item is not queued forever.
- **Open questions / known gaps:** does the pilot owner want the PWA or the Expo app to carry programs and farm verification? Is the Finances screen to be fixed in the PWA or dropped for the Expo plan? Are the payment trust sentences in P-06 acceptable to counsel? Device testing (keyboard, TalkBack, low-end Android) is still needed.
