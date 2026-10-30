# Plan: every modal's close (X) button is a perfect circle

Status: implemented. Decisions taken: filled neutral circle with a thin border everywhere; sizes 32/36/40 (plus a 24 px size for clear-search buttons inside inputs); mobile PWA included (CSS only); photo viewer arrows fixed with the same rule (they keep their own dark look); toasts, the install prompt and clear-search buttons use the `plain` variant (no background until hovered); buttons over a photo or a coloured header use `overlay` / `onDark`.

## 1. Why the X is an oval (root cause)

In your screenshot the X button is about 32 px wide and 52 px tall. The cause is one global accessibility rule in `web/src/index.css`:

```css
a, button, input..., select, textarea, [role="button"] { min-height: var(--touch-target-min); }   /* 52px */
```

Every `button` is at least 52 px tall. The produce modal's close button is `width: 32px; height: 32px; border-radius: 50%`, so the 52 px minimum wins over the 32 px height and the circle is stretched into an oval. Any small round button that does not also set `min-height` has the same problem (for example the photo viewer arrows I added are 38 px wide and 52 px tall).

The second cause is that there is no shared close button: each modal draws its own, with different sizes (32, 36, 40 px), shapes (circle, rounded square, bare "×") and colours. So fixing one modal would leave the rest.

## 2. The fix: one shared close button

New component `web/src/components/CloseButton.tsx` (and a copy for the mobile PWA, like `Icon.tsx`), used by every modal, sheet and drawer.

- **Always a circle:** `width = height`, `aspect-ratio: 1`, `border-radius: 50%`, and it overrides the global rule with `min-width: 0; min-height: 0; padding: 0`.
- **Sizes:** `sm` 32 px (chat dock, compact headers), `md` 36 px (default), `lg` 40 px (large page modals).
- **Touch target kept:** the visible circle stays small, but an invisible `::after` (6 px around it) keeps the tap area at least 44 px, so the accessibility intent of the global rule is respected without distorting the shape.
- **Look:** neutral filled circle with a thin border (as in the produce modal), icon from the shared `Icon` (`close`), hover and keyboard-focus ring, light and dark theme tokens.
- **Props:** `onClick`, `label` (the existing `aria-label` text is kept as it is, so nothing that finds the button by name breaks), `size`, optional `style` for pages that position it absolutely.
- The shared `Modal` (`components/tenant/TenantUi.tsx`) switches to it first. It already covers Team, Billing, Crop Catalog, Places and other tenant dialogs in one change.

## 3. What gets migrated (web)

Dismiss buttons only. Status labels that merely contain an X icon ("Rejected", "Cancelled", "Out of Stock", "Reject", "Remove", "Cancel Order") are not close buttons and stay as they are.

| Group | Files |
|---|---|
| Shared dialog | `tenant/TenantUi.tsx` (Modal) |
| Components | `ConfirmDeleteModal`, `ForgotPasswordModal`, `AccountDetailsModal`, `ContactLguModal`, `HelpSupportModal` (2), `community/ShareModal`, `community/ReactionModal`, `chat/FloatingChatDock` (2), `ai/AssistantDrawer`, `ai/GuideOverlay`, `produce/ListingGallery` (close and the two arrows), `NotificationBell` (2), `HeaderBar`, `Sidebar` (mobile menu), `MobileBottomNav`, `PWAInstallPrompt`, `ToastContext` |
| Pages | `ProduceMarketplacePage` (3), `SupplyStorePage` (4), `SupplyCartPage` (2), `SupplyOrdersPage` (2), `ProduceTransactionsPage` (about 4), `ManageProduceListingsPage`, `ManageSupplyProductsPage` (2), `ManageGovernmentProgramsPage` (3), `GovernmentProgramsPage` (5), `CommunityHubPage` (2), `MessagesPage` (2), `AuditTrailPage` (details drawer), `FarmFinancialTrackerPage` (2) |

About 45 call sites, all mechanical: replace the hand-made button with `<CloseButton ... />`, keep `onClick` and the label.

The CSS classes `produce-buy-modal-close-btn`, `help-modal-close-btn`, `mobile-sidebar-close-btn`, `notif-mobile-close-btn`, `tui-close` become unused and are removed once their last user is migrated (so no dead CSS stays behind).

## 4. Mobile PWA

Its 11 close buttons all use one class, `.modal-close` (a bare "×" with no shape). They get the same circle through CSS only (36 px, centred icon, 44 px tap area), no screen files change.

## 5. Order of work

1. Component, CSS and dark mode, plus a one-page screenshot of the three sizes in both themes.
2. Shared `Modal`, then the components, then the pages, in the groups above. After each group: type-check and a screenshot of one modal from the group.
3. Mobile CSS.
4. Safety net so it cannot come back (see 6).
5. Final checks: type-check, lint, build, emoji check, full Playwright suite, `grep` showing no hand-made close button left (`aria-label` starting with "Close" outside `CloseButton`).

## 6. Tests

- **Playwright check:** opens a representative set of dialogs (Team invite, plan form, confirm dialog, produce and supply details, chat dock, AgriBot, notification bell, a phone-width sheet) and asserts for every close button that width equals height (within 1 px) and the border radius is 50%. This is the test that would have caught your screenshot.
- Existing e2e tests keep passing because the `aria-label` texts do not change.
- A small script (like `scripts/check-emoji.mjs`) that fails when a button labelled "Close..." is written by hand instead of with `CloseButton`, run in CI with the emoji check.

## 7. Risks

- A few close buttons are positioned absolutely or sit in a header grid; `CloseButton` accepts a `style` for that, and each is checked in a screenshot.
- Toasts and the install prompt use a close button inside a coloured card; they get the `sm` size and a transparent variant (`variant="plain"`) so they do not get a grey disc on a coloured background.
- The photo viewer arrows are not close buttons, but they have the same oval problem; they use a round-button rule from the same CSS (`.round-btn`) rather than `CloseButton`.

## 8. Decisions for you

1. **Look:** neutral filled circle with a thin border (as in the produce modal) everywhere. OK, or do you prefer a plain X without a background?
2. **Sizes:** 32 / 36 / 40 px, default 36. OK?
3. **Mobile PWA:** include it now (CSS only), or web only?
4. **Photo viewer arrows:** fix them together (small, same cause)?
5. **Toasts and the install prompt:** keep their transparent X (circle shape only on hover), or give them the filled circle too?
