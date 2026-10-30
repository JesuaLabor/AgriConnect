# Plan: staff can publish "Learn & Field Guides" (with a permission the admin gives)

Status: for review. Nothing has been changed yet.

## 1. Do I agree?

**Yes.** Today the four guides on the "Learn & Field Guides" tab are written into the web page (`sampleGuides` in `CommunityHubPage`), so nobody can add, correct or remove one without a code change. The municipality's agriculture office is the natural author of local advice (pests that are active now, planting dates, local programs), and it already works through people with specific permissions. So a permission the Municipal/City Admin hands to chosen staff fits how the platform already works.

Three things I would do differently from "just add a permission":

1. **Two kinds of guides.** Municipality guides (written by that municipality's staff, shown to that municipality's members) and Platform guides (written by the Platform Admin, shown to everyone). Otherwise one municipality's advice, which may suit its own climate and rules, would be shown to farmers of every other municipality.
2. **The fake credentials must go.** The current samples say "Dr. Ramon Santos, Licensed Agronomist, DA Region X" and "Maria Clara, MSc". These are invented people on a government-linked platform. They should not be shown to real farmers as real experts. I would keep the content as starter guides from "AgriConnect", editable by the Platform Admin, with no invented names.
3. **A real author line.** Each new guide shows who published it from the account (name, job title, municipality), so members know whom to trust, and every change is in the audit trail.

## 2. What people will see

**Learn & Field Guides tab (everyone)**
- Same cards and filters as today, plus a small label on each card: "From Lantapan LGU" or "AgriConnect".
- A filter chip: `All | From my municipality | AgriConnect`.
- Opening a guide shows the same reader as now (overview, materials, steps, warnings), plus the author line and the date.

**For staff with the new permission and for the Municipal/City Admin**
- An "Add a guide" button on the tab, and on each of their municipality's guides: Edit, Unpublish (archive).
- A "Drafts" filter showing unpublished guides (visible only to them).
- The editor (a full-width page, not a small modal): title, topic (Pest control, Crop production, Soil and fertilizers, Irrigation, Post-harvest), language (English, Tagalog, Bisaya), a short summary, the overview, materials (add or remove lines), steps (title and details, reorderable), a warning note, an optional cover picture. A live preview shows exactly what farmers will see. Buttons: Save draft, Publish.
- Reading time is worked out automatically from the text.

**For the Platform Admin**
- The same editor for Platform guides, and the ability to archive any guide (for example one that is wrong).

## 3. Permission and presets

- New permission **`guides.manage`**, shown in the Team page as "Publish field guides: write, edit and publish guides for your municipality's members".
- Added to `StaffPermissions` (so the admin can give it to anyone) and to the **full** preset. New preset **"Guide editor"** (`guides.manage` only), so the admin can create a staff account that only writes guides.
- The Municipal/City Admin has it implicitly, like the other permissions. The Platform Admin manages Platform guides.
- Staff without the permission see no buttons, and the API refuses them (403).

## 4. Data and rules

New collection `guides`:

| Field | Meaning |
|---|---|
| `scope` | `municipality` or `platform` |
| `tenant_id` | the municipality (empty for platform guides) |
| `title`, `summary`, `topic`, `language` | listing and filters |
| `overview`, `materials[]`, `steps[{title, details}]`, `warning` | the content (plain text; shown as text, never as HTML) |
| `cover_url` | optional, only an upload made through this app (same rule as profile covers) |
| `status` | `draft`, `published`, `archived` |
| `author_id`, `author_name`, `author_position` | who published it (name and title kept as they were at publishing, like posts) |
| `created_at`, `updated_at`, `published_at` | |

Limits: title 120 characters, summary 300, overview 2,000, up to 12 materials of 120 characters, up to 15 steps of 1,000 characters, warning 500.

**Who can read what (decided on the server, from the stored account, never from the request):**
- A signed-in member: published Platform guides, and published guides of their own municipality.
- Staff and the admin of a municipality: the same, plus their own municipality's drafts and archived ones.
- The Platform Admin: everything.
- Nobody sees another municipality's guides. A suspended or cancelled municipality's guides stay hidden from its members as well as its staff.

**Who can write:** a staff member with `guides.manage` (or the admin) for their own municipality only, using `authorize(actor, guide.TenantID, "guides.manage")` as everywhere else; only the Platform Admin writes Platform guides. Editing someone else's guide in the same municipality is allowed for holders of the permission (the audit trail shows who changed what). Nothing is hard-deleted: unpublishing archives it.

**Audit trail** (new privileged actions): `guide.publish`, `guide.update`, `guide.archive`, each with the title, scope and, for an update, which fields changed. Added to the audit viewer labels and to the CSV export.

## 5. API

| Method and path | Who | Purpose |
|---|---|---|
| `GET /api/guides` | signed in | the guides this person may read; managers also get drafts |
| `GET /api/guides/{id}` | signed in, if allowed | one guide |
| `POST /api/guides` | `guides.manage` / Platform Admin | create a draft (or publish at once) |
| `PUT /api/guides/{id}` | same | edit |
| `POST /api/guides/{id}/publish` and `/archive` | same | change status (conditional update, so a repeat does nothing) |

Layering as the project requires: router, handler, `GuideService`, `GuideRepository`, models. No database access in handlers.

## 6. Web work

- Replace `sampleGuides` with data from `GET /api/guides`; the existing cards, filters and reader are kept and moved into `components/community/guides/` (the hub page gets shorter).
- New `GuideEditorPage` (`/community/guides/new`, `/community/guides/:id/edit`) with the live preview and an "unsaved changes" prompt.
- Team page: the new permission in the list, and the "Guide editor" preset.
- `permissions` helpers (`PERM.guidesManage`) and audit labels.
- The `/guides` route and the existing sidebar and breadcrumb keep working.

## 7. Starter content

On startup an idempotent step (`SeedStarterGuides`) stores the four current guides as Platform guides authored "AgriConnect" (no invented person), so nothing disappears when the hard-coded list is removed. The Platform Admin can edit or archive them.

## 8. Other places to update

- **AgriBot** help text (`help/platform.md`): staff with the permission can publish guides; members can find them under Community Hub. A step-by-step guide ("Publish a field guide") for staff, like the existing ones.
- **`CLAUDE.md`** and the project skill: the permission, the scope rule, the audit actions.
- **Mobile app:** a read-only Guides list in a second step (it has no Guides screen today).
- **Not in this plan:** notifying members when a guide is published (it could become noisy; it should be an opt-out setting later), comments or reports on guides, video, PDF attachments.

## 9. Tests

- **Go:** every rule above: a member reads Platform and own-municipality published guides only; another municipality's guide is a 404 for members and staff; drafts and archived are hidden from members; staff without the permission cannot create, edit or publish (403); with it they can only touch their own municipality (cross-tenant denial); a suspended municipality's staff are blocked, and its members stop seeing its guides; only the Platform Admin writes Platform guides; the limits and the plain-text handling; cover URL must be an upload from this app; publish and archive cannot be repeated; each action is audited with the right actor; the seed runs once. Mutation checks on the tenant and permission guards.
- **Playwright:** the admin gives a staff member "Publish field guides"; that staff member writes a draft, previews, publishes; a farmer of the same municipality sees it, a farmer of another municipality does not; the staff member edits and archives it; staff without the permission see no Add button; the audit trail shows the actions; the editor on a phone.
- The existing community, profile and sidebar tests keep passing.

## 10. Order of work

1. Permission, presets, model, repository, service with all the rules, audit, seed, and the Go tests.
2. Router and handler, router tests.
3. Web: move the existing guide UI to components fed by the API; read path first (members see the seeded guides).
4. Editor page, buttons, Team page permission, audit labels.
5. Playwright tests, screenshots, AgriBot help and guide, docs.

## 11. Risks

- **Wrong or harmful advice** from a published guide: limited by who has the permission, the visible author line and municipality label, the audit trail, and the ability for the Platform Admin to archive any guide. I considered an approval step (staff write, the admin approves) and left it out as heavy for small offices; it could be added later as a second permission.
- **Large moves in the hub page** (the guide UI leaves it): protected by the existing Playwright tests for the hub.

## 12. Decisions for you

1. **Visibility:** municipality guides shown only to that municipality's members, plus Platform guides to everyone (my recommendation), or every guide visible to everybody?
2. **Workflow:** staff with the permission publish directly (my recommendation), or staff write drafts and the admin approves?
3. **Starter guides:** keep them as Platform guides from "AgriConnect" without the invented experts (my recommendation), or delete them?
4. **Preset name and permission label:** "Guide editor" and "Publish field guides". OK?
5. **Mobile app:** a read-only Guides list in a second step (my recommendation), or leave it out for now?

## 13. Status

Implemented as planned with all five recommendations accepted: backend (service, handler, routes, audit, seed), web (panel, reader, editor, Team permission and preset, audit labels), AgriBot help and the `publish_guide` tour, mobile read-only list, Go tests with mutation checks, and e2e `22-guides.spec.ts`.
