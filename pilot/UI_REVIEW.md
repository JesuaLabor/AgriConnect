# UI/UX and responsiveness review (web app), first pass

Method: the e2e stack with demo data (`backend/cmd/seed`), 25 pages in 6 roles at 360, 390, 768, 1024 and 1440 px (light everywhere, dark at 390 and 1440): 175 screenshots plus automatic checks (sideways scroll, tap target size, text size, console errors, failed requests). I looked at 12 of the 175 pictures myself (login, register, farmer dashboard at 390 and 1440, marketplace, my listings, orders, market prices, community, account approvals, record prices at 390). Screenshots and the capture script are local only (`/tmp`), not in git.

## Fixed (2026-11-11, verified)
- **#1** Register now says 12+ characters and a short hint names the other rules.
- **#2** The tab bars on phones (orders, prices, finances, cart) scroll inside their own box; Orders & Sales no longer widens the page (page width equals the screen at 360 and 390).
- **#3** Record Market Prices lists the **newest first** (it used to show the oldest first, so a new price was at the bottom) and draws 30 rows with "Show more"; with 302 records the page is well under 9,000 px instead of 46,304 px.
- **#4** The invented contact details are gone: the dashboard hotline box (now a plain "Need help?" note pointing to Help & Support), the "Call Support Hotline" card, the "DA Regional Hotline & SMS Desk" numbers, the made-up gov.ph e-mail and the "response within 24 business hours" promise; the "video guides" card (there are no videos, its button opens the written guides) is now "Read the Field Guides"; the Contact LGU dialog (login page and programs page) now says who to ask for what, with no phone numbers. Support during the pilot is the in-app chat only. `scripts/check-contact-details.mjs` (CI) fails if such details come back.
- **New (2026-11-11):** a show/hide password button (shared `PasswordInput`) on Register, Accept invitation and the forced password change; Login, Reset and Settings already had one. The button is labelled, at least 44 px, and works with the keyboard (`e2e/tests/40-password-eye`).
- **New (2026-11-11):** the Plan and billing window of a municipality (Platform Admin): buttons used to be grid cells beside the fields, so they lined up with a neighbour's label; now each block (Plan and billing, What they would pay, Convert the pilot, Billing statements) has a divider, fields in a grid, and its own row of buttons underneath, the same button height as Save changes, full-width buttons on a phone, and a placeholder showing the current seat count. No behaviour or button names changed.
- **New (2026-11-11), items 6, 7 and 9 in part:** the sign-in, sign-up, accept-invitation, reset and forced-change pages now have their own tab titles; Market Prices is titled "Market Prices" (its breadcrumb still shows the region); the approvals search placeholder is shorter ("Search name, email or place..."); the theme buttons in the menu are 44 px (were 36) and the privacy check box is 22 px in a 44 px row (was 13 px). Still open: items 5 (icon-only buttons on marketplace cards, needs your design call), 8 (the floating assistant button covers content on phones) and the 11 px text, which is set inline in many places and needs a wider pass. `e2e/tests/41-page-titles`.
- Checked by re-capturing the three pages at 360 and 390 px, the full e2e suite (315 passed) and the web build and lint.

## Fix first (wrong or blocks a task) — the original list; #1 to #3 are done, #4 needs your decision
| # | Where | What | Proposed fix |
|---|---|---|---|
| 1 | Register | The password label says "(8+ characters)" but the server (and the form's own check) needs **12**; a farmer following the label gets "Password Too Short" | Change the label to 12+ and name the other rules (not your name or email) |
| 2 | Orders & Sales, phone (360 and 390) | The tab row (Crop Sales Orders / My Crop Purchases / Agri Supply Purchases) is 510 px wide: the page scrolls sideways and the third tab is cut off | Let the tab row scroll inside its own box or wrap to two lines |
| 3 | Record Market Prices (staff), phone | The page is **46,304 px tall** at 390 px wide: every price record is drawn as a full card (324 small controls) | Show the newest 20 with "show more", or a compact table that scrolls inside a box |
| 4 | Farmer dashboard (all widths) | A **placeholder hotline** "0917-123-4567 (Toll Free)" and "We assist in Tagalog, Bisaya & English" | **Your decision:** put a real contact or remove the box before any farmer sees it |

## Improve (looks rough or harder than it should be)
| # | Where | What | Proposed fix |
|---|---|---|---|
| 5 | Marketplace cards | Chat and cart are icon-only buttons next to "Buy"; at 390 px the three are crowded. Every demo card shows the same tomato photo, even ginger and cassava | Add short visible labels or tooltips; find out where the tomato picture comes from (seed data or a default image: a default must not show a tomato for ginger) |
| 6 | Everywhere on phone | Small tap targets: theme buttons 36 px, the privacy checkbox 13 px, small links, table controls; 11 px uppercase labels (ACCOUNT & SUPPORT, TOTAL ORDERS) and 11.5 px chips | Raise primary controls to about 44 px and text to at least 12 px |
| 7 | Browser tab titles | Login and Register share one long generic title; Market Prices is titled "Northern Mindanao" | Give each its own title (the plan says every page needs one) |
| 8 | Staff and admin pages, phone | The floating assistant button sits over the cards at the right edge | Keep it above the bottom bar and out of the content, or move it |
| 9 | Account approvals | The search box placeholder is cut off ("Search by name, email, or mun") | Shorter placeholder or wrap |
| 10 | Admin approvals wording | "Regional Account Approvals ... in your jurisdiction" is jargon for small offices | Plain wording (your call) |

## Automatic results
- Sideways scroll: only #2 (Orders & Sales at 360 and 390). None at 768, 1024, 1440 on any of the 25 pages.
- Failed requests and console errors: none besides expected ones (sign-in refresh before login; the test browser blocks the live-event stream).
- Titles: 25 of 25 present; #7 above.

## Not reviewed yet
Dark mode pictures, the 768 and 1024 widths by eye, most pages beyond the 12 I viewed, forms with long Tagalog text, error and loading states, slow network, keyboard use, and any real phone. A real low-end Android on mobile data is still the most valuable test.

## Your call
Mark each item fix, later or leave. Items 1 to 3 are clear bugs and I suggest fixing them now; 4 needs your decision; the rest are taste and effort.
