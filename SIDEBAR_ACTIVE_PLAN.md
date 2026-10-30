# Plan: the selected sidebar item always shows the green highlight

Status: implemented, with all three recommendations (parent highlighted on detail pages, Marketplace on cart and checkout, `aria-current` added). One correction found while testing: invoice pages (`/platform/invoices/:id`, `/billing/invoices/:id`) are standalone printable pages without a sidebar, so they need no alias and are not in the test.

## 1. What is wrong

The green highlight (light green background, green text, green left bar) is drawn when `isItemActive(item.to)` is true in `web/src/components/Sidebar.tsx`. That function is a hand-written list: one `if (to === '/some/path') return currentPath === '/some/path'` per page, and anything not in the list falls through to `return false`.

Comparing the list with the menu items shows which pages were never added:

| Menu item | Route | In your screenshot |
|---|---|---|
| Municipalities (Platform Admin) | `/platform/tenants` | no highlight (image 2) |
| Team & Invites (Municipal Admin) | `/team` | no highlight (image 3) |
| Billing (Platform Admin) | `/platform/billing` | highlighted (image 1), it was in the list |

The same list also misses pages that belong to a menu item but have another address, so the menu loses its highlight there too:

- `/platform/invoices/:id` (an invoice opened from Platform Billing)
- `/billing/invoices/:id` (an invoice opened from Billing & Plan)
- `/community/posts/:id` and `/community/post/:id` (a post opened from Community)
- `/cart` and `/checkout` (shopping pages reached from Marketplace)

The phone bottom bar is not affected: it uses `NavLink`, which works out the selected item itself.

Every new page needs a new line in that list, which is why this keeps happening (the Team and Municipalities pages were added after it was written).

## 2. The fix: a rule instead of a list

Replace the list with one rule plus a short table of exceptions.

1. **Default rule:** an item is selected when the current path equals its `to`, or is below it (`path === to` or `path.startsWith(to + '/')`). That alone fixes `/platform/tenants`, `/team`, and any page added later with a normal address. Query strings and `#` fragments are ignored by the default rule.
2. **Aliases table** (`to` -> other paths that also select it), for the places where the address does not match the menu item:
   - Marketplace (`/produce`): `/supply`, `/supply/cart`, `/cart`, `/checkout`
   - Billing (`/platform/billing`): `/platform/invoices/*`
   - Billing & Plan (`/billing`): `/billing/invoices/*`
   - Community (`/community`): `/community/posts/*`, `/community/post/*`; Guides (`/community#guides`): `/guides`
   - Price trends (`/market-prices#trends`): `/price-trends`
   - Orders (`/produce/orders`): `/supply/orders` for everyone except suppliers (existing behaviour kept)
3. **Items with a `#` fragment** (Farm Manager tabs, Market Prices trends, Community guides) keep their current hash logic, written once as "path matches and fragment matches" instead of one branch each.
4. **Longest match wins** so two items never highlight together: `/programs` and `/programs/manage`, `/produce` and `/produce/manage`, `/supply` and `/supply/manage` stay separate (a parent is not selected while a more specific item matches).
5. Add `aria-current="page"` to the selected button, which helps screen readers and gives tests a reliable thing to check.

Only `Sidebar.tsx` changes. No styling change: the same green look is reused.

## 3. Tests

- **Playwright test** (`e2e/tests/15-sidebar-active.spec.ts`): signs in as the Platform Admin, a Municipal Admin, a staff member, a farmer and a supplier; for every menu item it clicks it and asserts that exactly one item has `aria-current="page"` and that it is the one clicked. Then it opens the detail pages above (an invoice, a community post, the cart) and asserts the expected parent item stays selected. This is the test that would have caught both screenshots.
- A small guard in the same test: every `to` in the menu must resolve to exactly one selected item, so a page added later without a working highlight fails the test.
- Existing suite stays green.

## 4. Order of work

1. Rewrite `isItemActive` (rule, aliases, longest match) and add `aria-current`.
2. Screenshot check as Platform Admin (Municipalities, Billing, an invoice), Municipal Admin (Team & Invites, Billing & Plan) and a farmer (Marketplace and the cart).
3. The new test, then type-check, lint, build and the full suite.

## 5. Risks

- A parent item could light up on a child page that has its own item. The longest-match rule prevents that; the test clicks every item to prove it.
- Aliases are explicit, so a new detail page with a new address still needs one line in the alias table. The default rule covers the usual case (a page under the menu item's own address).

## 6. Decisions for you

1. **Invoice and post detail pages:** keep the parent menu item highlighted there (recommended), or show no highlight?
2. **Cart and checkout:** highlight Marketplace (recommended), since there is no menu item of their own?
3. **Extra:** OK to add `aria-current="page"`? (No visible change.)
