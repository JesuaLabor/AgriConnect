# Plan: Agri Supply product modal in the same format as the Farm Produce modal

Status: implemented (price shown in the header and in the Quantity card; "Certified" kept; the Buy now checkout window is not changed).

## 1. What is different today

| | Farm Produce modal (the target) | Agri Supply modal (today) |
|---|---|---|
| Container | `produce-buy-modal-container`: fixed header, only the body scrolls, bottom sheet on phones | old `.modal-content`: the whole card scrolls, so the close button and title scroll away |
| Header | compact: name + "Verified" badge, then price, seller and place on one line, small round close button | category chip, 26 px title, "Supplied by", 40 px close button, 28 px padding |
| Photo | `ListingGallery`: whole photo shown (never cropped) over a blurred copy, stock chip, thumbnails and arrows for several photos, full-screen on click | one 240 px box with `object-fit: cover`: the photo is cropped, only `images[0]` is used |
| Stock | chip on the photo ("9970 kg available") | text under a 32 px price |
| Body | cards (notice, description) | big price row, description card, notice |
| Actions | fixed footer for buyers ("Total payable", a small Chat button, then the order buttons); "Close Details" for others | buttons at the end of the scrolling body |

## 2. Target (same structure, supply wording)

1. **Container and header**: reuse the existing `produce-buy-modal-*` classes (no new CSS). Header: product name + `Certified` badge; second line `₱15,000 / piece` (green) `•` supplier `•` place; round close button.
2. **Photo**: `ListingGallery` with all of `viewProduct.images` (not just the first), the category image as fallback, and the chip `8 in stock` / `Out of stock`.
3. **Body, in this order**:
   - Details card: category chip, "Product description" and the text (the category chip moves here from the header, as the produce modal has no chip in its header).
   - People who may buy (farmers, buyers): a "Quantity" card like the produce one (stepper, quantity limited to stock, running total in pesos).
   - Everyone else (Platform Admin, municipality accounts, suppliers): the existing notice card and a "Close Details" button, exactly as in the produce modal.
4. **Fixed footer for buyers**, like the produce one: "Total payable" with the quantity, a small Chat button, then Add to cart and Buy now, always visible. Out of stock disables Cart and Buy. The Quantity card stays in the body.
5. Behaviour is unchanged: same handlers (`handleChatWithSupplier`, `handleDirectAddToCart`, `handleOpenSupplyBuyNow`), same permission rules (`isPurchaser`), same stock limits.

## 3. Files

- `web/src/pages/SupplyStorePage.tsx`: rewrite the block `viewProduct && (...)` only (about 200 lines, markup only).
- `web/src/components/produce/ListingGallery.tsx`: reused as is. (It lives under `produce/`; I would leave it there rather than rename now.)
- No backend, API, or mobile change.

## 4. Phones

Bottom sheet like the produce modal; the photo height adapts (`clamp`); the footer stays above the bottom of the sheet; the three footer buttons share the width.

## 5. Checks (all before I call it done)

- Temporary Playwright script that signs in as a supplier (creates a product with three photos of different shapes), the Platform Admin (view-only), and a farmer (buyer), and takes screenshots at desktop and phone width of both modals side by side, to compare with the produce one. The script is deleted afterwards.
- Existing e2e suite, type-check, lint, web build, emoji check.
- Manual checks: stock 0, a single photo, a broken photo link, keyboard (Escape closes only the full-screen photo first, then the modal), arrow keys in the photo viewer.

## 6. Decisions for you

1. **Price**: the produce modal shows the price small in the header. For supplies the price matters most when choosing, so I suggest also showing it large in the Quantity card, next to the total, in addition to the header. OK?
2. **Badge wording**: keep "Certified" for supplies (the produce modal says "Verified")? Recommended: keep "Certified".
3. **Buy now checkout window** (the second window after pressing Buy): out of scope here. It still uses the old style. Do you want it aligned to the produce checkout in a second step?
4. Photo viewer: same as produce (click to enlarge, arrows, thumbnails). OK?

## 7. Effort and risk

Small: one block in one file, no data changes. The risk is limited to the layout of the buyer view (footer and quantity card), which is why the buyer view is in the screenshot checks.
