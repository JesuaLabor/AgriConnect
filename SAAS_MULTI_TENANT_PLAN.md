# AgriConnect as a multi-tenant SaaS: implementation plan

Status: **proposed, awaiting review**. Nothing in this plan has been implemented.

## 1. The idea, and my verdict

Proposed hierarchy:

```
Platform Admin (today: Super Admin)
  creates -> Municipal / City Admin   (one per subscribing municipality or city; this is the "tenant")
               creates -> LGU / City staff, in different roles
                            creates -> Farmer, Buyer, Supplier accounts
```

**Verdict: yes, this is the right model for a real SaaS**, with four changes I strongly recommend:

1. **Introduce a real tenant (`tenants` collection) and a `tenantId` on every governed record.** Today "jurisdiction" is a free-text comparison of region/province/municipality strings (`inJurisdiction`, `changeStatus`, the chat and price queries). A customer who pays for isolation cannot depend on string matches ("Santa Cruz" exists in several provinces; a typo breaks the match).
2. **Keep the marketplace platform-wide; scope only governance to the tenant.** Produce listings, supplies, community and chat are cross-town by nature (a Bukidnon farmer selling to a Cagayan de Oro buyer). Programs, approvals, price benchmarks and the audit trail are what a municipality pays for, so those are tenant-scoped.
3. **"Different roles" for staff means permissions, not more role strings.** One `lgu_staff` role plus a permission set per account (for example Approver, Program Officer, Price Encoder, Viewer). This avoids a role explosion in a codebase that already has about 270 hardcoded role references in the clients.
4. **Farmers/buyers/suppliers: staff-created invites plus self-registration with approval (hybrid).** Pure staff creation does not scale to thousands of farmers and does not fit buyers/suppliers who are not residents of the town. See decision D3.

## 2. What exists today (verified in the code)

- Roles are five fixed strings: `farmer`, `buyer`, `supplier`, `lgu_staff`, `super_admin` ([user.go](backend/internal/models/user.go)). There is no tenant concept.
- Anyone registers themselves (`AuthService.Register`); status starts as `pending`, and LGU staff or Super Admin approve. Super Admin is created only by `SeedSuperAdmin`.
- Jurisdiction is text: `User.Region/Province/Municipality`; `inJurisdiction` compares them case-insensitively, province and municipality only if the staff profile sets them.
- Role checks are hardcoded in [router.go](backend/internal/router/router.go) (`RequireRole`).
- Known gaps that become **cross-tenant write holes** once there are multiple paying customers: `ReviewApplication` and `CreatePriceRecord` have no jurisdiction check.
- Useful building blocks to reuse: the insert-only audit trail, the 15 s account-status cache in `JWTAuth` (`SetAccountActive`), the password-reset token + Brevo `EmailService` (reusable for invites), the audit viewer pages, `RateLimit` on `/api/auth/*`.
- The location data (`web/src/data/philippineLocations.ts`) has **no PSGC codes**, only names. Municipality names repeat across provinces, which is why a canonical key is needed (section 4.1).

## 3. Target architecture

### 3.1 Roles and who creates whom

| Role | Scope | Created by | Notes |
|---|---|---|---|
| `platform_admin` | whole platform | seeded from env only; no API ever creates one | today's `super_admin` (see D5 on renaming) |
| `tenant_admin` (Municipal/City Admin) | one tenant | Platform Admin | manages that tenant's staff and settings; at least one active per tenant |
| `lgu_staff` (+ permission set) | one tenant | Tenant Admin | permissions decide what they can do |
| `farmer`, `buyer`, `supplier` | platform marketplace; farmers belong to a tenant | Staff invite, or self-registration with approval | see D3 and D4 |

### 3.2 Permissions (replacing "which role strings may call this")
Add a permission set per staff account and a `RequirePermission` middleware beside `RequireRole`. Proposed permissions:

| Permission | Allows |
|---|---|
| `users.approve` | approve / reject / suspend farmers, buyers, suppliers in the tenant |
| `users.invite` | create invites for farmers/buyers/suppliers |
| `programs.manage` | create/edit programs, upload beneficiary lists |
| `applications.review` | review program applications |
| `prices.record` | record market price benchmarks |
| `audit.view` | open the tenant audit trail |
| `staff.manage` (tenant admin only) | create, edit, suspend staff; assign permissions |

Preset bundles for the UI: **Approver**, **Program Officer**, **Price Encoder**, **Viewer**. A bundle is just a named list of permissions, so adding a bundle never needs a migration.

### 3.3 Enforcement rules (non-negotiable)
- Tenant scope is **derived server-side from the authenticated user's stored `tenantId`**, never from a request parameter.
- Role, status, tenant and permissions are read from the database (the existing cached account lookup), **not from JWT claims**, so a demotion or suspension takes effect within seconds.
- A tenant admin can only create accounts **inside their own tenant** and only roles **below their own**. No API path can create a `platform_admin`.
- A tenant cannot be left without an active admin (block suspending/deleting the last one).
- A suspended or cancelled tenant blocks **all** of its staff and tenant admins at login and on every request (via the same cache), but its farmers' marketplace access is a product decision (D6).
- Invited accounts **set their own password through an emailed link** (reuse the reset-token mechanism). Staff never type or see another user's password.
- Every governed query filters by `tenantId` in the repository layer, so a handler cannot forget it.

## 4. Data model

### 4.1 `tenants`
```
_id, name, type: municipality|city,
region, province, municipality,           // canonical names
psgcCode (optional, preferred key),       // see below
status: trial|active|suspended|cancelled,
plan, seatLimit, trialEndsAt, activatedAt, suspendedAt,
contact: { name, email, phone },
createdAt, createdBy
```
**Canonical key:** if the project can source PSGC codes (the official Philippine Standard Geographic Code), use them as the tenant key. If not, use the tuple (region, province, municipality) with a unique index and a pick-list so names are never typed freely. This must be decided before Phase 1 (D1).

### 4.2 Existing collections
- `users`: add `tenantId` (required for `tenant_admin`, `lgu_staff` and farmers; optional for buyers/suppliers per D4), `permissions []string`, `createdBy`, `invitedAt`, `mustSetPassword`.
- `programs`, `applications`, `market_prices`, `audit_logs`, `notifications` (tenant-targeted): add `tenantId`, indexed.
- New `invites`: `tokenHash`, `userId`, `tenantId`, `expiresAt`, `usedAt` (or reuse `password_reset_tokens` with a purpose field).
- Indexes: `(tenantId, status)`, `(tenantId, role)` on users; `(tenantId, createdAt)` on audit; unique index on tenant key.

### 4.3 What stays global
`produce` listings, `supply` products, community posts, chat, financial tracker (private to a farmer), DA/regional price benchmarks that are platform content. Only governance data is tenant-scoped.

## 5. Flows

1. **Onboard a tenant (Platform Admin):** create tenant (status `trial` or `active`) -> create its first Tenant Admin (email, name) -> invite email -> admin sets password. Audit: `tenant.create`, `user.invite`.
2. **Tenant Admin creates staff:** name, email, preset or custom permissions -> invite email -> staff sets password. Edit/suspend/remove staff, change permissions (`role.assign`).
3. **Staff onboard farmers/buyers/suppliers:** single invite (email) or CSV bulk import (name, email, barangay) -> invite emails -> users set passwords and are `approved` immediately because staff vouched for them. Alongside that, **self-registration stays** (hybrid): a farmer picks their town; the account goes to that tenant's approval queue.
4. **Suspend a tenant (non-payment):** Platform Admin sets `suspended`; staff logins and tenant-scoped writes are blocked; data is kept; reactivation restores it.
5. **Cancel/offboard:** status `cancelled`, export of tenant data (CSV/PDF) before deletion, retention window, then purge. Audit entries are retained per policy.

## 6. API surface (new/changed)

| Route | Who | Purpose |
|---|---|---|
| `POST/GET /api/platform/tenants`, `PUT /api/platform/tenants/{id}/status` | platform_admin | create, list, suspend, reactivate |
| `POST /api/platform/tenants/{id}/admin` | platform_admin | create/replace a tenant's first admin (invite) |
| `GET/POST/PUT /api/tenant/staff` | tenant_admin | manage staff and permissions |
| `POST /api/tenant/invites`, `POST /api/tenant/invites/bulk` | `users.invite` | invite farmers/buyers/suppliers |
| `POST /api/auth/accept-invite` | invitee | set password with the emailed token |
| `GET /api/audit-logs` | platform_admin (all tenants), tenant_admin / `audit.view` (own tenant) | existing viewer, now tenant-scoped |
| existing `/api/admin/*`, `/api/programs/*`, `/api/market-prices` | by permission | gain tenant filter and permission checks |

## 7. Security fixes included (must ship in Phase 1, not later)
- Add jurisdiction/tenant checks to `ReviewApplication` and `CreatePriceRecord`.
- Replace string-based jurisdiction (`inJurisdiction`, chat `ListLGUConversations`, price regex) with `tenantId` comparisons.
- Make `tenantId` mandatory on every new governed write; reject writes without it.
- Rate-limit invite creation and `accept-invite`; invite tokens are single-use, hashed at rest, expire (for example 72 h).

## 8. Audit trail changes
- Add `tenantId` to audit entries. Platform Admin sees all tenants; Tenant Admin and `audit.view` staff see only their tenant.
- New actions: `tenant.create`, `tenant.status`, `user.create`, `user.invite`, `invite.accept`, `role.assign`, `staff.suspend`.
- Still insert-only; never add update/delete.

## 9. Migration (existing data)
1. Create tenants from the distinct (region, province, municipality) values of existing `lgu_staff` and programs.
2. Backfill `tenantId` on users, programs, applications, prices, audit entries.
3. **Report, do not guess:** records whose location matches no tenant are listed in a report for the Platform Admin to assign manually.
4. The existing seeded Super Admin becomes the Platform Admin (D5). Existing LGU staff become `tenant_admin` for their tenant (one per tenant), or `lgu_staff` with the "full" preset, decided per tenant.
5. Add the indexes, then switch the new filters on behind a config flag, and verify with the cross-tenant tests below before removing the flag.
6. Old JWTs stay valid (role/tenant are read from the database), so users are not logged out.

## 10. UI plan

**Web (Platform Admin):** Tenants list and detail (status, plan, seats, admin), create-tenant wizard, tenant status actions, platform-wide audit, usage overview.
**Web (Tenant Admin):** Staff management (invite, edit permissions, suspend), invites list (pending/accepted/expired), bulk-import page, tenant settings (contact, branding name), tenant audit trail.
**Web (Staff):** sidebar items appear only for permissions held; existing pages (approvals, programs, prices) keep their layout.
**Both apps:** an accept-invite page (set password), tenant-suspended notice screen.
**Mobile PWA:** farmers/buyers/suppliers: accept-invite flow and "choose your municipality" at registration (pick-list from the canonical tenant list).

## 11. Billing and subscription (kept deliberately small)
Phase 5 does **manual activation**: the Platform Admin sets plan, seat limit and dates; trials expire into `suspended` automatically; a seat limit blocks inviting more staff. **No payment gateway in the first version.** Add Stripe/PayMongo/Xendit only after the first paying municipality proves the model. Every price, limit and plan name lives in one config so plans can change without code.

## 12. Phases, deliverables and verification

| Phase | Scope | Exit criteria |
|---|---|---|
| **0. Decisions + data** | resolve D1-D8; decide the tenant key; source PSGC or build the pick-list | approved decisions; seed list of tenants |
| **1. Tenants + isolation** | `tenants`, `tenantId` on governed collections, repository filters, the two gap fixes, migration + report, tenant-scoped audit | Mongo-backed cross-tenant tests all deny; no query without a tenant filter (checked by a grep/test) |
| **2. Hierarchy + invites** | platform -> tenant admin -> staff -> farmers/buyers/suppliers creation, accept-invite, last-admin rule | creation and escalation tests (cannot create above own role, cannot cross tenants) |
| **3. Permissions** | permission sets, `RequirePermission`, presets, UI gating | each endpoint tested with and without its permission |
| **4. UI** | Platform tenant management, tenant staff management, bulk import, sidebars | visual checks in light/dark/phone as in earlier features |
| **5. Subscription lifecycle** | statuses, trial expiry, suspend/reactivate, seat limits, export | suspended tenant blocked within the cache window; reactivation restores access |

**Per-phase checks:** `go build`/`go vet`, Mongo-backed tests with `TEST_MONGO_URI` and **no SKIP lines**, `tsc` clean, lint at the recorded baseline, and a live e2e with two tenants proving tenant A cannot read or write tenant B's staff, programs, applications, prices, audit or beneficiary lists. Use mutation testing (as for the earlier features) on the isolation filters: removing a tenant filter must make a test fail.

## 13. Risks and mitigations

| Risk | Mitigation |
|---|---|
| One missed tenant filter leaks data between customers | filter in the repository layer, a test per collection, mutation checks, a grep-based CI guard |
| Big-bang migration breaks existing users | backfill + report + feature flag, JWTs unchanged, rollback by turning the flag off |
| Role/permission model grows complicated | few permissions, named presets, one enforcement point |
| Renaming `super_admin` breaks clients (about 57 references) | keep the stored value, rename in the UI first (D5) |
| Invite emails not delivered (Brevo limits, spam) | resend, expiry, admin can see invite status; fall back to a copyable link |
| Staff-created accounts at scale | bulk CSV import, rate limits, per-tenant seat limits |
| Scope creep into billing | manual activation first; no gateway until needed |
| Data-protection duties (Philippine Data Privacy Act) | per-tenant data export/deletion, retention policy, audit trail, DPA with tenants |

## 14. Decisions needed from you

- **D1. Tenant key.** Use PSGC codes (best) or a canonical (region, province, municipality) pick-list? *Recommend PSGC if we can source it; otherwise the pick-list.*
- **D2. Marketplace scope.** Platform-wide marketplace with tenant-scoped governance? *Recommend yes.*
- **D3. Account creation for farmers/buyers/suppliers.** Staff-only, or hybrid (staff invites + self-registration with approval)? *Recommend hybrid.*
- **D4. Buyers and suppliers.** Do they belong to a tenant, and who approves them? *Recommend: not tenant-bound; approved by the Platform Admin or auto-approved with email verification.*
- **D5. Naming.** Rename `super_admin` to `platform_admin`? *Recommend UI label now, stored value migrated later with an alias period.*
- **D6. Suspended tenants.** Do their farmers lose marketplace access, or only governance features? *Recommend governance only.*
- **D7. Regional/national content.** Region-wide and nationwide programs and DA price benchmarks: platform-level content published by the Platform Admin? *Recommend yes.*
- **D8. Email uniqueness.** One account per email across the platform? *Recommend yes (simplest, matches today).*
- **D9. Billing.** Manual activation first, no payment gateway? *Recommend yes.*
- **D10. Branding.** Does each municipality need its own logo/name in the UI (white-label)? *Recommend later, not in the first release.*

## 15. Out of scope (first release)
Payment gateway, per-tenant custom domains, SSO/SAML, per-tenant databases (a shared database with `tenantId` is enough at this size), mobile app store publishing changes.

## 16. Housekeeping before implementation starts
- The **emoji-to-SVG work is half done and uncommitted** (web converted, mobile not). Starting this plan on top would mix two features in the same files. Finish or shelve it first.
- My local test backend (port 8099, database `agriconnect_visual`) and preview servers (4180/4181) are still running and should be stopped.

---

## Implementation notes (what was built, and where it differs from the plan)

Status: **implemented and verified** (backend, web, mobile PWA accept-invite). Nothing is committed or pushed.

**Decisions applied** (the plan's recommendations, since none were overridden): D1 canonical (region, province, municipality) tuple with a unique index (the location data has no PSGC codes); D2 platform-wide marketplace with tenant-scoped governance; D3 hybrid (staff invites plus self-registration with approval); D5 stored role stays `super_admin`, shown as "Platform Admin"; D6 a suspended tenant blocks only its team; D7 platform-level programs and price benchmarks stay platform content; D8 one account per email; D9 manual billing only; D10 no white-label.

**Deviations and additions**
- D4: buyers and suppliers are also attached to the tenant of the place they choose (so that municipality's staff can approve them as before); the marketplace remains global. Accounts for a place with no tenant wait in the Platform Admin's queue (`tenantId=none`).
- Invitation links are returned in the API response only when no email was delivered (no `BREVO_API_KEY`, or Brevo failed), so the inviter can pass the link on. With email configured they are never shown.
- Audit entries are not backfilled (the trail is insert-only). Tenant staff see pre-tenant entries through a place-based fallback.
- `MigrateToTenants` runs at startup and is idempotent: tenants are created from existing LGU staff places; the oldest approved staff member of a tenant without an admin becomes its Municipal/City Admin; other legacy staff get the "full" preset; members, programs, applications and price records are filed under the tenant; staff without a place stay locked out and are reported in the log.
- Extra pre-existing holes fixed because tenants made them cross-tenant: any user could read any conversation whose participants shared their role; every LGU staff member saw every LGU conversation; `ListSupportContacts` listed every municipality's staff to everyone; the LGU dashboard ignored the caller's municipality, returned platform-wide transaction totals and used unescaped regexes; `ReviewApplication` accepted any status; `ListApplicationsByProgram` had no scope check.
- Login messages for account states (pending, suspended tenant, invite not accepted) now return 403 instead of 500.
- New settings: `MEMBER_APP_URL` (optional; where farmers/buyers/suppliers open their invite link). `APP_BASE_URL` is used for staff invite links.
- The Platform Admin cannot record market prices (unchanged: the route is staff-only); the Manage Price Benchmarks page therefore still shows no record button for it.

**Verification**
- `go build`, `go vet`, Mongo-backed tests with no skipped tests (new: tenant creation, invites, team management, escalation and last-admin rules, tenant scoping of users/audit/programs/applications/prices/chat/support contacts/dashboard, tenant status gating, registration, profile moves, migration).
- 19 mutations of the isolation rules (tenant check, permission check, filters, single-use invites, seat limit, tenant status, chat access and others) were each caught by a test.
- A live scenario against a running API and database (46 checks) covered onboarding, invite acceptance, permissions, cross-tenant denial, suspension (including token cut-off after the 15 s cache) and reactivation; the migration was exercised on a database with pre-tenant data.
- Web: `tsc` clean, lint unchanged (17 exhaustive-deps, 11 only-export-components, 0 unused), screenshots of the platform page, create and detail dialogs, team page (invite, staff, add staff), accept-invite page, permission-limited sidebar/dashboard, dark mode and phone width.

**Not done / known limits**
- No CI guard that greps for missing tenant filters (the cross-tenant tests and mutation checks are the safety net).
- Staff management UI exists on the web app only; the mobile PWA only has the accept-invite screen.
- Per-tenant data export and the cancellation purge (plan section 5.5) are not implemented; cancelling only blocks the team.
- Real email delivery of invitations was not exercised (no Brevo key in the test setup).

### Addition after review: staff position (job title)
An optional `position` on tenant admins and LGU staff (trimmed, spaces collapsed, max 80 characters). It is a label only: permissions alone decide access, and a test proves a "Municipal Agriculturist" with viewer permissions cannot approve anyone.
- Set when the tenant admin creates or edits staff (a combobox with common LGU positions that also accepts free text; picking a suggested one pre-selects its usual permission preset only while no permission is chosen), when the Platform Admin invites a tenant's first admin, and by a tenant admin on their own profile. Other staff cannot change their own title.
- Shown in the staff list, the Platform Admin's staff list, the conversation header, community posts and comments, the profile, and the audit trail. Audit entries and community posts keep the title the person had at the time; chat shows the current title.
- A title or name change is audited as `user.update`; a permission change stays `role.assign`. Members (farmers, buyers, suppliers) have no position.
- Also fixed: the audit page now has readable labels and filters for the tenant actions added earlier (`tenant.*`, `user.create`, `user.invite`, `invite.accept`, `role.assign`).
