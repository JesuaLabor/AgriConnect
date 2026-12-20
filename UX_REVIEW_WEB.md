# AgriConnect web UX review (web/ only)

Date: 2026-12-20. Scope: `web/src` (React 19). No source file was changed.

## Method and limits (read first)

- **Code review only. No screenshots were taken.** I did not start the e2e stack (Mongo, API, web build), so nothing below was seen in a browser at 1280 px or 390 px, in light or dark. Anything about layout, overlap or contrast is marked *(inferred)*.
- Read in full or in part: `App.tsx`, `Sidebar.tsx`, `MobileBottomNav.tsx`, `LoginPage`, `RegisterPage`, `DashboardPage`, `CheckoutPage`, `GovernmentProgramsPage`, `HelpSupportModal`, `MessagesPage` (send path), `ProduceTransactionsPage` and `ManageProduceListingsPage` (load/save paths), `MarketPriceMonitoringPage` and `CommunityHubPage` (load paths), `MyFarmsPage`, `LGUFarmVerificationPage`, `FieldReportPage`/`FieldReportView`, `FarmerOnboardingModal`, `ToastContext`.
- **Not reviewed:** Settings, Billing and Platform Billing, Audit, Team, tenants, Crop Catalog, Finances/Calendar/Rotation screens, Community profile pages, AgriBot drawer and guides. The "Role coverage" section says what that means.
- Line numbers are from the current `main` (`bd0ec73`).
- Premise correction: the brief says no Bisaya/Tagalog exists. `components/HelpSupportModal.tsx:12-80` has a `Lang = 'en' | 'tl' | 'bis'` switch with Tagalog and Bisaya text for the help dialog only. Nothing else is translated.

## Top 10 (most important first)

1. **UX-01** Fake government programs are shown (with peso amounts) when the real list is empty or fails to load.
2. **UX-02** Load failures look like empty data: "0 orders / all orders fulfilled", empty orders, empty prices, empty feed.
3. **UX-03** "Report Issue" and "Message Admin" can say "submitted" or "sent" when nothing reached anyone.
4. **UX-04** A crop listing is published without its photo when the photo upload fails, and the toast says only "Listing Live".
5. **UX-05** Payment trust: no scam warning, and the checkout calls a seller's QR "verified" when nothing verifies it.
6. **UX-06** Registration and sign-in errors are 4.5-second toasts only, with no inline field errors.
7. **UX-07** Hand-made dialogs (listing form, order detail) have no dialog role, no Escape key and no focus trap, and a backdrop click discards typed work.
8. **UX-08** Farm location: the farmer sees "Verified by your municipality" with no "this does not prove ownership" caveat, and the buyer dashboard claims "verified farms".
9. **UX-09** The RSBSA card photo can fall back to a base64 copy, and it uses the public upload path *(inferred)*.
10. **UX-10** Field Report and My Farms make the farmer draw the same outline twice.

## Quick wins (each S effort)

- UX-01: initial state `[]`, delete `samplePrograms`, and show a real "No programs open yet" state.
- UX-02: add one `loadError` state with a "Try again" button on the five pages listed.
- UX-04: on upload failure, stop and show "Photo not uploaded. Try again or publish without a photo".
- UX-05: add one warning line to the checkout banner and to the order payment panel; replace "verified" with "the seller's".
- UX-06: raise the toast duration for errors (`ToastContext.tsx:34`) and pause on hover and focus.
- UX-11: make the Farmer Onboarding modal reachable or delete it (dead code).
- UX-12: say "Orders & Sales" and "Orders" consistently; add Supplies and Messages to the farmer and buyer sidebar.
- UX-15: delete the duplicate `/cart` route.

---

## Findings

### UX-01 — High — Fake programs shown to farmers
- **Where:** `pages/GovernmentProgramsPage.tsx:38-80` (`samplePrograms`), `:114` (initial state), `:154-188` (fetch).
- **User experience:** The page starts with three invented programs (for example "Rice Farmer Cash Assistance (RFFA)", "₱5,000", ids `prog-1`...). If the municipality has published no program, the server answers empty and `setPrograms(samplePrograms)` (line 188) shows them as real. If the request fails, the `catch` only logs and the invented list stays. A farmer can open one and start an application against an id the server does not know. Money amounts in a government-programme list are a trust risk.
- **Evidence:** code above. Not seen in a browser.
- **Fix:** initial state `[]`; remove `samplePrograms` and the fallback branch; show an empty state ("No programs are open in your municipality right now") and a separate error state with Retry. Beneficiary-list programs are unaffected.
- **Effort:** S.

### UX-02 — High — A failed load looks like "nothing there"
- **Where and evidence:**
  - `pages/DashboardPage.tsx:173-175` sets zeros on error; `:412-420` then shows "0 Orders — All orders fulfilled" for a farmer whose request failed. Also `:102,138,199` (log only).
  - `pages/ProduceTransactionsPage.tsx:520-523`: the load error sets `orders = []`, so the farmer or buyer sees the empty-orders state.
  - `pages/ManageProduceListingsPage.tsx:139-141`: log only.
  - `pages/MarketPriceMonitoringPage.tsx:103-105`: log only, empty chart.
  - `pages/CommunityHubPage.tsx:79-81`: log only, empty feed.
  - `SupplyOrdersPage.tsx:280` likewise.
  - `GovernmentProgramsPage` and `MyFarmsPage`/`FieldReportPage` do have error states, so the pattern exists and is not used everywhere.
- **User experience:** On a weak mobile connection (the normal case in Bukidnon) a farmer sees "no orders", "all fulfilled" or "no prices", and may not look again. A seller can miss an order.
- **Fix:** one shared `<LoadError onRetry/>` (the `fin-error` / `cal-alert--error` look already exists) and a `loadError` state set in each `catch`; never write `[]` or `0` in the `catch`. On the dashboard show "--" for a failed card.
- **Effort:** M (about 8 pages, same small change).

### UX-03 — High — "Submitted" shown before anything is sent
- **Where:** `components/HelpSupportModal.tsx:359-372` (`handleReportSubmit`), `:251-258`, `:325-355`; `pages/MessagesPage.tsx:172-192`.
- **User experience:** "Report Issue" sets `reportSubmitted = true` (the "Thank you, your report has been submitted directly to Platform Admin" text, line 39) and one second later calls `handleStartChatWithRole`. In that function a failed send is only `console.warn` (line 254-257). When the app finds no real support user (the "step 4" fallback, line 300-355) it builds a local-only conversation `support_<role>_<id>` with a made-up "Kumusta! How can ... assist you" reply and the ticket text, and never calls the server. In Messages, a send in a `support_` thread that fails shows "Message Dispatched — Your message has been sent to support." (line 192). The user believes a report or a request for help reached the municipality or the platform team.
- **Evidence:** code above; whether the fallback happens on a given install depends on whether a staff or admin account exists (*inferred*).
- **Fix:** remove the local fallback; if no support contact exists show "Support is not set up for your area yet. Contact your municipal office." Show the success text only after the server accepted the message, and show an error with a retry otherwise. Delete the `support_` branch in `MessagesPage` (the server already refuses fake ids; `api/chat.ts:27,44` special-cases them too).
- **Effort:** M.

### UX-04 — High — Listing saved without its photo, silently
- **Where:** `pages/ManageProduceListingsPage.tsx:243-249`.
- **User experience:** If the photo upload fails (size, network), the code logs a warning and continues. The farmer taps Publish, sees "Listing Live", and the listing has no picture. Buyers skip listings with no picture, and the farmer does not know why.
- **Fix:** on upload error stop, keep the form open and show "The photo did not upload. Try again, or remove the photo to publish without one." (Same pattern for `GovernmentProgramsPage.tsx:466-468`, see UX-09.)
- **Effort:** S.

### UX-05 — High — Payment trust cues
- **Where:** `pages/CheckoutPage.tsx:850-856` ("the seller's verified QR code & payment account details"); `pages/ProduceTransactionsPage.tsx:3468` ("alternate verified accounts"); a repo-wide search found no scam or "check the account name" warning.
- **User experience:** The words "verified" and "Payment Verified!" (`ProduceTransactionsPage.tsx:368`) suggest the platform checked the seller's account. By the project rules the platform only shows what the seller uploaded and the seller confirms the payment. Buyers pay by direct transfer to a stranger; there is no escrow, and there is no reminder to check the receiver's name, never to pay outside the app, or that AgriConnect never asks for money.
- **Fix:** (1) replace "verified" with "the seller's" in those strings and use "Payment confirmed by the seller" for the status. (2) Add a fixed line in the checkout banner and the order payment panel: "Before you send money, check that the account name matches the seller. AgriConnect does not hold your payment. Never send money to anyone who asks you to leave the app." (3) Show the account holder name next to the number and QR *(check that the API returns it before promising this)*. The Messages page already has a good "we never ask for your password" line (`MessagesPage.tsx:1690`); reuse its style.
- **Effort:** S (copy) to M (account name).

### UX-06 — High — Form errors are short-lived toasts only
- **Where:** `pages/RegisterPage.tsx:59-79`; `pages/LoginPage.tsx:53-85`; `contexts/ToastContext.tsx:34` (4.5 s, no pause on hover or focus; `:87` live region is `polite`).
- **User experience:** Register: any missing field gives one toast "Incomplete Fields" and no field is marked. The password-length check runs after the privacy check and is worded `password must be at least 8 characters.` (lowercase, line 75), so a person can fix three things and meet a fourth. Sign-in: the red border (line 453, 512) has no text and no `aria-invalid`/`role="alert"` (grep found none in LoginPage; RegisterPage only has one `aria-describedby` for the password hint). Server reasons (a lockout "try again in about 15 minutes", a rejection reason, "pending approval") vanish after 4.5 s, which a slow reader cannot finish. Toasts also cannot be reached by keyboard before they go.
- **Fix:** inline messages under each field (`aria-invalid`, `aria-describedby`, `role="alert"` for the summary), move focus to the first bad field, validate everything in one pass (password length first), keep sign-in failures in an on-page `role="alert"` box (not a toast), and make error toasts stay until closed or at least 10 s with pause on hover/focus.
- **Effort:** M.

### UX-07 — Medium — Hand-made dialogs miss the project's own modal rules
- **Where:** `pages/ManageProduceListingsPage.tsx:427-433` (Add/Edit listing), `pages/ProduceTransactionsPage.tsx:2140-2165` and `:2964` (order detail and another), `components/FarmerOnboardingModal.tsx:50`, `components/ConfirmDeleteModal.tsx:60`, `HelpSupportModal`, `pages/ProfilePage.tsx:1091`. Grep finds no `role="dialog"`/`aria-modal` in these files, and no Escape handler in the first two pages. (The shared `Modal` in `components/tenant/TenantUi.tsx:113` does it right and `MyFarmsPage` uses it.)
- **User experience:** A screen-reader user is not told a dialog opened; Tab walks into the page behind; Escape does nothing. The listing form closes on a backdrop click (`onClick={() => setShowFormModal(false)}`), so a mis-tap on a phone throws away a half-typed listing. CLAUDE.md states every dialog must use the shared `Modal`; the axe run does not catch this (it is what e2e `25` keyboard tests cover only for the composer).
- **Fix:** move these dialogs to the shared `Modal`; for form dialogs do not close on backdrop click (or ask "Discard changes?").
- **Effort:** M.

### UX-08 — Medium — Farm location: what "verified" means is not said to the farmer
- **Where:** `pages/MyFarmsPage.tsx:146` ("Verified by your municipality."), `:171-174` (consent); `pages/DashboardPage.tsx:400` (buyer card "Fresh harvest from verified farms"); `LGUFarmVerificationPage.tsx:154` has the right caveat, for staff only.
- **User experience:** The farmer, who may show the badge to others, is not told it means "looks plausible, not proof of land ownership". The buyer dashboard text is static (not data) and implies the marketplace listings come from verified farms; crop listings are not tied to farm verification. The consent line says who sees the outline but not that the municipality keeps it until the farm is deleted, or what happens when the farm is changed.
- **Fix:** farmer card: "Checked by your municipality. This shows your farm looks right on the map; it is not proof that you own the land." Delete or reword the buyer dashboard line. Consent: add "We keep it until you delete the farm or your account."
- **Effort:** S.

### UX-09 — Medium — RSBSA card photo handling *(partly inferred)*
- **Where:** `pages/GovernmentProgramsPage.tsx:459-473`.
- **User experience:** The RSBSA card/ID photo is sent to the general `/api/upload` (the public, by-URL path; payment proofs use the private `api.uploadPrivateImage`, `CheckoutPage` and CLAUDE.md "payment proofs ... are private"). If that upload fails the code silently uses a base64 data URL of the same photo (line 467-468) instead of telling the farmer. An ID document at a public address is a privacy risk; confirm on the server whether application documents are allow-listed or private (I did not read the backend). Also `farmSizeHectares` is pre-filled `'1.5'` (line 130), so a farmer who skips the field applies for 1.5 ha, and `parseFloat(...) || 1.0` hides bad input.
- **Fix:** private kind for the application document; on upload failure show an error and stop; blank the hectares field and require it. Effort: M (S for the front-end part).

### UX-10 — Medium — Drawing the same farm twice (duplicated feature)
- **Where:** `/field-report` (`pages/FieldReportPage.tsx:121`, "Tap the corners of your field") and `/farms` (`components/farms/FarmEditor.tsx`). Both are in the farmer sidebar under MY FARM (`Sidebar.tsx:408-411`), next to "Farm Manager" and "Market Prices".
- **User experience:** The farmer who already marked a farm for the municipality must draw it again to get a report; the report cannot be tied to a farm. Three tools with overlapping names ("Farm Manager", "My Farms", "Field Report") are hard to tell apart for a low-literacy user.
- **Fix:** let the Field Report start from "Choose one of my farms" (read the farm client-side; the outline already lives with the owner) and keep "draw a new one" as the second choice; rename in the sidebar to plain words: "Money and Calendar" (Farm Manager), "My Farm Map" (My Farms), "Crop Check from Satellite" (Field Report). Server rule "Field Report code never reads `farms`" would need a product decision; a client-side pick avoids that.
- **Effort:** M.

### UX-11 — Medium — Dead onboarding that would mislead
- **Where:** `components/FarmerOnboardingModal.tsx`; opened by nothing: `HeaderBar.tsx:44` renames the prop to `_onOpenOnboarding` and never calls it.
- **User experience:** None today. If it were opened: five steps, pre-selected crops and a hard-coded city, no Escape/dialog role, and the last step says "Your farm setup is saved" while the component makes no API call. A new farmer today gets no first-run guidance at all (Dashboard only).
- **Fix:** delete the file (S), or replace with a 3-item "Get started" checklist on the farmer dashboard (add a listing, mark your farm, check prices) driven by real data (M).
- **Effort:** S to M.

### UX-12 — Medium — Navigation and information architecture
- **Where:** `components/Sidebar.tsx:280-420`, `MobileBottomNav.tsx:30-41, 60-250`.
- **User experience (from code):**
  - Supplies (`/supply`), the supply cart and the farmer's supply orders are not in any sidebar; a farmer reaches them only through a button on the crop marketplace (`ProduceMarketplacePage.tsx:398`) and one on the orders page (`ProduceTransactionsPage.tsx:904`). Buyers likewise.
  - Messages is only the header icon (`HeaderBar.tsx:428`); there is no Messages entry on the phone bottom bar (Home, Market, +, Orders, Profile).
  - The phone's 4th tab is "Orders" for everyone but the sidebar says "Orders & Sales" (farmer), "My Orders" (buyer), "Customer Orders" (supplier); for staff it is "Approvals" even when the staff member lacks `users.approve` (`MobileBottomNav.tsx:30-33` decides by role, not permission) *(inferred: leads to a blocked page)*.
  - Supplier: "Marketplace" in the sidebar opens the crop marketplace where they cannot buy; the supplier's own storefront has no "view my store" link.
  - Platform Admin sidebar lists "Manage Programs" and "Manage Price Benchmarks" as governance items, while the project rules say the Platform Admin may only hide price records and the crops are their catalog. A page that opens but does little is a dead end *(inferred, not opened)*.
  - Duplicate or alias routes: `/cart` and `/supply/cart` (both `SupplyCartPage`), `/community/post/:id` and `/community/posts/:id`, `/market-prices` and `/price-trends` (`App.tsx:159-179, 211-230, 367-387`).
- **Fix:** add "Farm Supplies" (and "Messages") to the farmer and buyer sidebars and a Messages entry in the phone More menu; label the orders tab per role from one lookup shared with the sidebar; choose the 4th tab by `can(...)`; keep one cart route and redirect the alias.
- **Effort:** M.

### UX-13 — Medium — Wording for low-literacy farmers
- **Where and examples:** `FieldReportView.tsx:60` "By pixel", "Greenness" with decimal numbers in the table (`:42`), `FieldReportPage.tsx:121` "Sentinel-2 satellite photos (about 10 metres a pixel)"; Programs "RSBSA ... Registry System for Basic Sectors in Agriculture" (`GovernmentProgramsPage.tsx:50,1381`); "Pending Verification", "Direct E-Wallet / Bank Payment", "QRPh", "benchmarks" (`Sidebar.tsx:300`), "Hauling fee", "Quoted", "ha" (`MyFarmsPage.tsx:141`); the sidebar group titles in capitals ("MY BUSINESS", "PLATFORM GOVERNANCE"); the help text often uses "Kumusta!" mixed with English (`HelpSupportModal.tsx:325`). Registration needs an e-mail address (`RegisterPage.tsx:59`) and a password with no phone option *(inferred: many farmers do not use e-mail; not tested)*.
- **User experience:** Short words, one action per line and icons are used well in the farmer navigation, but several decisions are in technical language, and every screen is English only. Tagalog and Bisaya exist only in the help dialog.
- **Fix:** a plain-words pass: "ha" to "hectares" first time, drop "pixel" ("each small square of the photo"), "Greenness" to "How green (0 to 1)" with a 3-word legend, spell out RSBSA once per screen, "Quoted" to "Delivery price sent". Plan an i18n layer (the strings are inline in JSX, so this is large) starting with the sign-in, dashboard, listing form and order status words, and move the `translations` object from the help dialog into it.
- **Effort:** S (copy), L (translation).

### UX-14 — Medium — Phone layout risks *(inferred, not seen)*
- **Where:** `MobileBottomNav.tsx:300-312` (fixed `#FFFFFF`, hard-coded hex everywhere; dark rules at `index.css:964-973` override it); `ai/AgriBotLauncher.tsx:13-18` (a 52 px round button fixed at `bottom: bottom-nav + 14px; right: 14px`); the centre "+" button is 52 px and sits with `marginTop: -18px`; the listing form modal at `maxHeight: 90vh` with a 28 px padding (`ManageProduceListingsPage.tsx:431`).
- **Possible experience:** the AgriBot button sits over the last card, the Publish bar or the Send button of the Messages screen; `90vh` modals cut off under the browser address bar on phones (`dvh` is used elsewhere). Sticky Publish bars are covered in CLAUDE.md for the listing form but this modal has its own padding.
- **Fix:** take screenshots at 390 px with an AgriBot-enabled tenant; if overlap is confirmed, hide the launcher on pages with a sticky action bar or move it into the bottom-bar "+" menu; use `dvh`.
- **Effort:** S to M.

### UX-15 — Low — Small consistency issues
- `ManageGovernmentProgramsPage.tsx:400` uses `window.confirm` (browser box, English, unstyled) while everything else uses a styled modal.
- Program pictures are hot-linked from `images.unsplash.com` (`GovernmentProgramsPage.tsx:84-104`): fails offline and sends the farmer's IP to a third party; the CSP and privacy notice do not list it *(inferred; CSP not read)*.
- Two names for one thing: "Community Hub" (sidebar) / "Community" (tabs, bottom menu); "LGU Monitoring" vs "Regional Dashboard" (bottom menu `MobileBottomNav` line 121) vs `/lgu/dashboard`.
- Tab 4 on the phone and the first screen use `console.warn` for a failed upload in three places (`ManageProduceListingsPage.tsx:248`, `GovernmentProgramsPage.tsx:467`, `HelpSupportModal.tsx:254`), all of which carry on as if it worked.
- Login page forces light mode (`LoginPage.tsx:30-41`); a dark-mode user sees a flash and a different theme: fine but unexpected.
- **Effort:** S each.

---

## Role coverage (honest)

| Role | Reviewed in code | Not reviewed |
|---|---|---|
| Farmer | sign-up, sidebar, dashboard, listing form, orders load, checkout, programs apply, farms, field report, help, messages send | finances, calendar, rotation, community profile pages |
| Buyer | sidebar, dashboard cards, checkout | cart page, order detail |
| Supplier | sidebar, bottom bar | supply manage page, supply orders detail |
| LGU staff | sidebar by permission, farm verification page | approvals, audit, prices, team |
| Municipal admin | sidebar | team, billing, settings, AI settings |
| Platform Admin | sidebar | tenants, billing, crop catalog, reports |

## Things that look good (so they are kept)

- Shared `Modal` with focus handling exists and `MyFarmsPage` uses it; server messages are shown verbatim in the farm screens (`MyFarmsPage.tsx:175`).
- Field Report always shows the pilot notice (`FieldReportView.tsx:71`), a text label for the pixel map, and a table behind the chart.
- Farm rejection reason is mandatory and shown to the farmer ("Why it was sent back", `MyFarmsPage.tsx:145`); LGU page states "does not prove who owns the land" (`LGUFarmVerificationPage.tsx:154`).
- Messages page has an explicit "we never ask for your password or PIN" line (`MessagesPage.tsx:1690`).

## Handoff

- **Summary:** 15 findings (6 High, 7 Medium, 2 Low groups), all from code. The highest-value fixes are small: remove fake programs, stop treating load failures as empty data, stop saying "sent" when nothing was sent, and add payment-safety and farm-verification wording.
- **Files changed:** `/home/jesua/Documents/My Personal Project/AgriConnect/UX_REVIEW_WEB.md` only.
- **Tests:** none run (no code change). No stack started, so there are no processes or Mongo to stop.
- **Next role:** `frontend-dev` for UX-01, 02, 04, 05, 06, 07 (then `test-engineer` for e2e cases); `product owner` for UX-10, UX-12, UX-13 decisions (field report from a saved farm, translations); `backend-dev` to confirm UX-09 (private upload for application documents) and the account-holder name in UX-05.
- **Open questions / gaps:** no screenshots at 1280 or 390 px, light or dark (UX-14 unverified); Settings, Billing, Audit, Team, Finances, Community profile and AgriBot screens not read; whether `/api/upload` is public for RSBSA photos needs a backend check; whether a Platform Admin can really use "Manage Programs" was not opened.
