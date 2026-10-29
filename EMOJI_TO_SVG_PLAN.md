# Replace UI emoji with SVG icons: implementation plan

Status: **proposed, awaiting review**. Nothing has been changed yet.

## 1. Goal and non-goals

**Goal.** Replace emoji used as UI chrome (nav, buttons, badges, section headers, status markers) in `web/` and `mobile/` with SVG icons that follow the theme (light/dark) and render the same on every device.

**Non-goals**
- Crop and produce emoji (tomato, potato, corn, eggplant, banana, mango, onion, garlic, leafy greens, fish, poultry and similar). Icon sets do not have them, and the coloured emoji are what make a produce card readable. They stay.
- Emoji that are *data*: category icons in `web/src/types/supply.ts` and `web/src/types/produce.ts`, and the reaction emoji in the community feed (`REACTION_DEFINITIONS`).
- Text-style marks (check, cross, star, arrow). They are glyphs, not pictographs. They stay unless a screen looks wrong on a device (decision D3).
- Backend (`backend/**`). The emoji there are in log lines, email subjects/bodies and notification text. Notifications and emails are shown in clients and inboxes that cannot render our SVGs, so they stay as they are (decision D4).
- No redesign. Same layout, same colours, same copy; only the glyph changes.

## 2. Where the emoji are (measured)

About 1,400 emoji characters in 73 tracked files. The heaviest:

| Area | Files (emoji count) |
|---|---|
| Web pages | ProduceTransactions 132, SupplyOrders 90, CommunityHub 70, ProduceMarketplace 59, SupplyStore 55, GovernmentPrograms 54, Profile 53, ManageGovernmentPrograms 52, Messages 40, ManageMarketPrices 37, MarketPriceMonitoring 31, Dashboard 26, LGUAccountApprovals 25, Checkout 24, LGUDashboard 23, SuperAdminApprovals 21, ManageSupplyProducts 21 |
| Web components | HelpSupportModal 59, MobileBottomNav 28, ShareModal 24, AccountDetailsModal 24, FloatingChatDock 11, HeaderBar 10, NotificationBell 9 |
| Mobile | SupplyStoreScreen 35, ProfileScreen 12, ProduceOrders/Marketplace 10 each, BottomTabBar 5, plus small ones |
| Backend | about 55 across 14 files (out of scope) |

Many of the ~1,400 are the same few glyphs repeated (check 111, cross 92, wheat 88, pin 61, package 45, clipboard 42, speech bubble 42, bank 38, hourglass 35). So the **distinct set to map is about 60**, which is what makes a single mapping file practical.

## 3. Approach

### 3.1 Library
`lucide-react`, added to both `web/` and `mobile/` (React 19 and React 18 both supported). Reasons: tree-shaken per icon, SVG with `currentColor`, covers almost every glyph we use, MIT licensed.

Rejected: `react-icons` (large, mixed styles), Phosphor (good, but no strong reason to prefer it), hand-drawn SVG sprite (maintenance cost).

### 3.2 One mapping file per app
`web/src/components/Icon.tsx` and `mobile/src/components/Icon.tsx`:

```tsx
import { Wheat, MapPin, Package, ... } from 'lucide-react';
const ICONS = { crop: Wheat, location: MapPin, package: Package, ... } as const;
export type IconName = keyof typeof ICONS;
export const Icon = ({ name, size = 18, ...rest }: { name: IconName; size?: number } & LucideProps) => {
  const C = ICONS[name];
  return <C size={size} aria-hidden="true" strokeWidth={2} {...rest} />;
};
```

Rules:
- Semantic names (`location`, `pending`, `approved`), not the lucide name, so one edit swaps an icon everywhere.
- Decorative by default (`aria-hidden`). An icon that is the only content of a button gets an `aria-label` on the button.
- `currentColor` everywhere, so dark mode works through the existing CSS variables with no new tokens.
- Default size ties to the surrounding text (`1em` when inline in text, 18-20 px in buttons, 22-24 px in nav).
- The two `Icon.tsx` files are intentionally duplicates (web and mobile do not share code; `packages/api-client` is not a UI package).

### 3.3 Mapping table (draft, to be confirmed in review)

| Emoji | Meaning | lucide icon |
|---|---|---|
| wheat | farmer / crops | `Wheat` |
| pin | location | `MapPin` |
| package | order / product | `Package` |
| clipboard | list / program / applications | `ClipboardList` |
| speech bubble | messages | `MessageSquare` |
| classical building | LGU / government | `Landmark` |
| storefront | store / marketplace | `Store` |
| truck | delivery | `Truck` |
| seedling | supplies / growing | `Sprout` |
| shopping cart/bags | cart / buy | `ShoppingCart`, `ShoppingBag` |
| magnifier | search | `Search` |
| hourglass | pending | `Hourglass` |
| green check / check | approved / done | `CircleCheck` / `Check` |
| red cross / cross | rejected / close | `CircleX` / `X` |
| warning | warning | `TriangleAlert` |
| banknote, card, money bag, bank | payments / finance | `Banknote`, `CreditCard`, `Wallet`, `Landmark` |
| shield, lock, key | security | `ShieldCheck`, `Lock`, `KeyRound` |
| lightning | quick action | `Zap` |
| tractor | farm | `Tractor` |
| phone, mobile | contact / app | `Phone`, `Smartphone` |
| page, memo, ledger | documents | `FileText`, `FilePen`, `NotebookText` |
| calendar | date | `Calendar` |
| person | profile | `User` |
| chart | prices / analytics | `TrendingUp`, `ChartColumn` |
| camera | photo | `Camera` |
| bell | notifications | `Bell` |
| refresh | reload | `RefreshCw` |
| trash | delete | `Trash2` |
| pencil | edit | `Pencil` |
| eye | view | `Eye` |
| door | logout | `LogOut` |
| globe, map | location/region | `Globe`, `Map` |
| gear, wrench | settings | `Settings`, `Wrench` |
| link, paperclip | link / attach | `Link`, `Paperclip` |
| party popper, sparkles | success flourish | `PartyPopper`, `Sparkles` |
| bug | bug report | `Bug` |
| light bulb | tip | `Lightbulb` |
| droplet | water | `Droplets` |
| question | help | `CircleHelp` |
| heart | like | `Heart` |
| waving hand | greeting | removed (text only) |

The remaining one-offs (about 15) are decided when each file is touched and are added to the table in the PR description.

### 3.4 Where an emoji is inside a string
Many emoji sit in template strings, `title=`/`placeholder=` attributes, `alert()`/toast messages, `<option>` text and `document.title`. Those cannot hold JSX. Handling:
- JSX text and labels: replace with `<Icon/>` (flex + `gap` wrapper if the line is not already flex).
- Toast / `<option>` / attribute strings: **drop the emoji** and keep the text (the status colour or toast type already carries meaning). This is the default; any exception is listed in review.
- Strings returned from a function that feed both JSX and non-JSX (for example `statusLabel()`): split into `{ icon, label }` instead of concatenating.

## 4. Execution phases

Each phase ends green: `tsc` clean, `npm run lint` at the recorded baseline (web: 17 `exhaustive-deps`, 11 `only-export-components`, 0 `no-unused-vars`), `npm run build`, and a visual check.

**Phase 0: setup (small)**
1. `npm i lucide-react` in `web/` and `mobile/` (pin an exact version).
2. Create both `Icon.tsx` files with the full mapping.
3. Add `web/scripts/check-emoji.sh` (see 5.3).

**Phase 1: web chrome (highest visibility, about 25% of emoji)**
`Sidebar`, `MobileBottomNav`, `HeaderBar`, `NotificationBell`, `Navbar`, `FloatingChatDock`, `ConfirmDeleteModal`, `ToastContext`.

**Phase 2: web admin/LGU pages**
`AuditTrailPage`, `LGUDashboardPage`, `LGUAccountApprovalsPage`, `SuperAdminApprovalsPage`, `ManageGovernmentProgramsPage`, `GovernmentProgramsPage`, `ProgramListViewer`, `ContactLguModal`, `ManageMarketPricesPage`, `MarketPriceMonitoringPage`.

**Phase 3: web farmer / buyer pages**
`DashboardPage`, `ProduceMarketplacePage`, `ProduceTransactionsPage`, `ManageProduceListingsPage`, `SupplyStorePage`, `SupplyCartPage`, `SupplyOrdersPage`, `ManageSupplyProductsPage`, `CheckoutPage`, `FarmFinancialTrackerPage`, `MessagesPage`.

**Phase 4: web community, profile, modals**
`CommunityHubPage`, `CommunityPostDetailPage`, `ShareModal`, `ReactionModal` (chrome only, reactions stay), `ProfilePage`, `SettingsPage`, `AccountDetailsModal`, `HelpSupportModal`, `FarmerOnboardingModal`, `LocationSelector`, login/register/reset/forgot pages, `PWAInstallPrompt`.

**Phase 5: mobile PWA**
`BottomTabBar`, `OfflineBanner`, `NotificationBell`, `ErrorBoundary`, then the screens (`SupplyStoreScreen`, `ProfileScreen`, `ProduceOrdersScreen`, `MarketplaceScreen`, `RegisterScreen`, `DashboardScreen`, `FinancialTrackerScreen`, `CommunityScreen`, login), `App.tsx`, `OfflineContext`.

**Phase 6: wrap-up**
Rebuild the APK with `npm run android:apk` and check on the emulator or a phone; update `CLAUDE.md` and the project skill with the "use `<Icon/>`, no emoji in UI chrome" convention; add an "Implementation notes" section here recording any deviations.

Phases are independent commits (one commit per phase, or per app) so each is reviewable and revertable.

## 5. Verification

### 5.1 Automated per phase
- `cd web && npx tsc -b && npm run lint && npm run build`; `cd mobile && npx tsc --noEmit && npm run build`.
- Lint counts must match the baseline (no new warnings).
- No backend change, so the Go tests are not affected; run `go build ./...` once at the end as a sanity check.

### 5.2 Visual (headless Chrome, as for the earlier features)
For each phase screenshot the touched pages in light mode, dark mode, and phone width (about 390 px), and compare against pre-change screenshots taken in Phase 0. Check: vertical alignment of icon and text, icon colour in dark mode, no overflow in cards, badges and the bottom nav, and no layout jump.

### 5.3 Regression guard
`web/scripts/check-emoji.sh`: greps `web/src` and `mobile/src` for emoji outside an allow-list (the produce/category data files, reaction definitions, and a short list of intentionally kept text glyphs) and exits non-zero otherwise. Run in CI next to lint. This keeps new emoji from creeping back into UI chrome.

### 5.4 Accessibility
- Icon-only buttons have `aria-label`.
- Decorative icons are `aria-hidden`.
- Status that relied on an emoji alone (a hourglass for pending) must keep a text label next to the icon.
- Tap targets unchanged (at least 44 px in mobile nav).

## 6. Risks and mitigations

| Risk | Impact | Mitigation |
|---|---|---|
| Layout shifts from different glyph sizes | Cards/badges misaligned | Fixed icon sizes, flex wrappers, screenshot comparison per phase |
| Emoji inside strings missed or broken | Stray text or `[object Object]` | Default to dropping the emoji in strings; grep guard in 5.3; tsc catches JSX-in-string misuse |
| Large edit volume (about 1,400 occurrences) | Typos, wrong icon | Mapping file as single source, small phases, review per commit |
| Bundle size growth | Slower PWA/APK load | Named imports only (tree-shaking); compare `dist` size before and after, accept up to about 15 KB gzip |
| Offline PWA | Icons fail offline | Icons are bundled in JS, not fetched, so they work offline |
| Lint baseline drift | CI noise | Check the counts at the end of every phase |
| Meaning lost where the emoji was the only cue | Accessibility regression | Keep or add text labels (5.4) |
| Two duplicated `Icon.tsx` files drift | Inconsistent look | Same file content; a note in `CLAUDE.md` |

## 7. Rollback
Each phase is its own commit, so a bad phase is reverted with `git revert <sha>`. The library addition is isolated to Phase 0. Nothing is deployed or pushed by this work.

## 8. Effort estimate
Roughly: Phase 0 small, Phases 1 to 5 medium each (Phase 3 the largest because of the transactions and orders pages), Phase 6 small. The bulk is mechanical editing plus screenshots.

## 9. Decisions needed from you

- **D1. Library.** `lucide-react` (recommended) or another set?
- **D2. Scope.** All phases 1-5, or web only first (mobile later), or chrome only (Phase 1 and 2)?
- **D3. Check/cross/star glyphs.** Keep as text (recommended) or convert to icons too?
- **D4. Backend emoji.** Leave as is (recommended: emails and notifications cannot show SVG) or strip them?
- **D5. Crop emoji.** Keep (recommended) or commission a custom crop icon set later?
- **D6. Strings.** Drop the emoji from toast/option/attribute strings (recommended) or keep a few?
- **D7. CI guard.** Add `check-emoji.sh` to CI (recommended)?
- **D8. Commits.** One commit per phase, committed only when you ask; nothing is pushed.

## 10. Known unknowns
- The exact distinct set (about 60) is estimated from the glyph counts; a few uncommon glyphs may need a closest-match decision during execution.
- I have not measured the current bundle size or taken baseline screenshots yet (Phase 0).
- A real phone or the APK has not been checked for the visual result (Phase 6).

---

## Implementation notes (web and mobile PWA)

Status: **web and mobile PWA converted and verified; the Android APK has not been rebuilt.** Nothing is committed or pushed.

- **How it was done:** the first attempt (built before the SaaS work and kept in `stash@{0}`) was merged file by file into the current code with a 3-way merge (24 small conflicts, resolved by hand, my SaaS edits preserved). Leftovers were converted with the same codemod. `tsc`, lint (17/11/0) and the build are clean.
- **Decisions applied:** web only (D2); the cross glyph is now an icon (D3 changed); backend emoji untouched (D4); emoji dropped from toast/option/attribute strings (D6); CI guard added (D7). Notification titles are cleaned for display by stripping a leading emoji (`utils/stripEmoji.ts`); chat-message notifications got a message icon.
- **Kept on purpose:** produce/crop emoji (crop catalogs and lookups carry `// emoji-ok: crop`), produce category data (`types/produce.ts`), community reactions, DOM image-error fallbacks, the ticket text sent as a chat message, and the check mark in text such as "✓ Approved".
- **Converted beyond the plan:** supply category data (`types/supply.ts` is now `types/supply.tsx` with icons).
- **Result:** 0 emoji left in web UI chrome; bundle +about 26 KB gzip including the SaaS pages.
- **Mobile PWA:** 102 emoji across 14 files converted with the same converter; tab bar, logo and loading icons got explicit colours (they were emoji with their own colours); notification titles are stripped for display; checked on a phone-size browser (dashboard, marketplace, community, supply, profile, financial, orders, login, register, notifications, dark mode). The guard now scans web and mobile.
- **Still to do:** rebuild the Android APK (`npm run android:apk`) so it ships the new icons.
- **Pre-existing, not caused by this:** on the mobile Supply screen the product card runs past the right edge; the old emoji build does the same.
