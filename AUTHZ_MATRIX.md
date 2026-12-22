# Authorization matrix

Status: **generated from `backend/internal/router/testdata/routes.golden` (P3 of `SECURITY_HARDENING_PLAN.md`)**. The route list and the guard of every route are pinned by `go test ./internal/router -run RouteGuards`: adding a route or weakening a guard fails that test until `testdata/routes.golden` is updated on purpose, which is the moment to extend this table and `e2e/tests/30-tenant-isolation.spec.ts`.

## 1. How isolation is enforced

1. **Who is asking** comes only from the verified access token's session and the stored account (`middleware.GetUserID`, then `loadActor`): the tenant, role and permissions are read from the database record, never from the request body, query or URL, and not from the token's `tid` claim (information only). This is the Principal of the plan; it is deliberately not a second copy that could go stale.
2. **Router**: every route is classified by its guard (`public`, `optional`, `enroll`, `authenticated`, `role`); an unguarded route must be listed with a reason (`publicWhy`).
3. **Service**: governed records are fetched by id and checked with `authorizeRecord`: another tenant's record is `ErrOtherTenant` (HTTP 404, and audited as `denied` where the action is privileged); a record of the person's own tenant they may not touch is `ErrForbidden` (403). Malformed ids are 404 too (`writeError`).
4. **Repository**: the writes and reads that change or reveal governed records take a `repository.Scope` (programs, applications, prices, guides) and add it to the query, so a forgotten service check still cannot reach another tenant's document; beneficiary-list files carry their tenant in GridFS metadata and `OpenListFile` checks it. `go test ./internal/archtest` fails if a collection is used outside a repository package.
5. **Tests**: Go repository tests (`scope_test.go`), service tests (`authz_test.go`, `tenant_test.go`, ...), and the end-to-end matrix (`30-tenant-isolation`) in which Municipality A's admin and staff try every governed record of Municipality B and the spec checks that each attempt is a 404 and that B's data is unchanged.

## 2. Collections

| Collection | Holds tenant data | `tenant_id` | Index leading with it | Access |
|---|---|---|---|---|
| `users` | members and staff (members are platform-wide accounts attached to a tenant) | yes | `tenant_id, role, status` | by id after `authorizeRecord`; team changes in `TenantService`/`AdminService` |
| `tenants`, `plans`, `invoices` | billing and subscription | invoices yes | `tenant_id, created_at` | Platform Admin; tenant admin reads own (`billing.view`) |
| `government_programs`, `program_applications` | governed | yes | `tenant_id` | **Scope** on writes and list reads |
| `program_lists` (GridFS) | beneficiary PDFs | yes (file metadata) | n/a | `OpenListFile` checks the tenant; downloads only through `GET /api/programs/{id}/list` |
| `market_prices` | governed (public read) | yes | `tenant_id, recorded_at` | **Scope** on update and delete |
| `guides` | municipal or platform | yes (zero = platform) | `tenant_id, status` | **Scope** on writes; reads by `canRead` |
| `farms` | a farmer's marked farm (outline), municipal | yes (from the farmer's stored account) | `tenant_id, status, _id` | farmer calls name `farmer_id`; the team's calls take a **Scope** (`GetScoped`, `ListScoped`, `Decide`); a draft is never in the team's list; another farmer's or municipality's id: 404 (`farm_repository_test.go`) |
| `crop_requests` | governed | yes | `tenant_id, key` | service (`teamActor`) |
| `audit_logs` | governed | yes | `tenant_id, ts` | insert-only; filter built from the stored actor |
| `ai_settings`, `ai_conversations`, `ai_messages`, `ai_actions`, `ai_usage` | per tenant and person | yes | `tenant_id` first | every method takes the tenant and person (`Action(id, tenantID, userID)`) |
| `sessions`, `password_reset_tokens`, `login_attempts` | per person | sessions carry it | n/a | by token hash / person |
| marketplace, community, chat, notifications, price watches, financial entries | platform-wide or personal | no | n/a | owner/party checks in the service |

## 3. Routes

| Route | Guard | Who may act (permission) | Tenant-scoped | Covered by |
|---|---|---|---|---|
| `DELETE /api/ai/consent` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `DELETE /api/ai/conversations/{id}` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `DELETE /api/auth/sessions/{id}` | authenticated | own session | own user | Go `TestMySessions`; e2e `29-sessions` |
| `DELETE /api/community/blocks/{id}` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `DELETE /api/community/posts/{id}` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `DELETE /api/community/profiles/{id}/follow` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `DELETE /api/finances/entries/{id}` | role | farmer / member, own records | own user | Go financial tests |
| `DELETE /api/market-prices/{id}` | role | `prices.record` | yes: `authorizeRecord` + `repository.Scope` | Go `TestPriceEditAndDelete`, `TestPricesAreScoped`; e2e `30` |
| `DELETE /api/platform/ai/settings` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `DELETE /api/platform/invites/{id}` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `DELETE /api/price-watches/{id}` | role | farmer / member, own records | own user | Go financial tests |
| `DELETE /api/produce/listings/{id}` | role | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `DELETE /api/programs/{id}` | role | `programs.manage`; drafts only | yes: `authorizeRecord` + `repository.Scope`; other tenant answers 404 | Go `TestDeletingADraft`, `TestPublishDraftIsConditionalAndScoped`; e2e `34` |
| `DELETE /api/programs/{id}/list` | role | `programs.manage` / `applications.review`; farmers apply; list readers via `canViewList` | yes: `authorizeRecord` + `repository.Scope` on every write | Go `TestProgramsAreScoped`, `TestBeneficiaryListFilesBelongToOneTenant`, `TestCrossTenantGovernanceIsDenied`; e2e `30` |
| `DELETE /api/supply/products/{id}` | role | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `DELETE /api/tenant/ai/settings` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `DELETE /api/tenant/invites/{id}` | role | tenant admin / staff role gate + `staff.manage` (admin only) for staff; `users.invite` for member invites; `data.export` (admin only) for export | yes: `authorizeRecord` (another tenant: 404) | Go `TestNoOneGrantsPowerTheyDoNotHold`, `TestRevokeInvite`, `TestStaffManagement`; e2e `30` |
| `GET /api/admin/users` | role | `users.approve`, role gate | yes: `canGovern` (another tenant: 404) | Go `TestUserStatusChangesAreAuditedAndJurisdictionEnforced`; e2e `30` |
| `GET /api/ai/actions/{id}` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `GET /api/ai/conversations` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `GET /api/ai/conversations/{id}` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `GET /api/ai/status` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `GET /api/audit-logs` | role | `audit.view`; Platform Admin sees all | yes: filter built from the stored actor, `tenantId` honoured for the Platform Admin only | Go `TestAuditVisibility`; e2e `30` (audit) |
| `GET /api/audit-logs/export` | role | `audit.view`; Platform Admin sees all | yes: filter built from the stored actor, `tenantId` honoured for the Platform Admin only | Go `TestAuditVisibility`; e2e `30` (audit) |
| `GET /api/auth/mfa/status` | enroll | enrollment token or session; own account | own account | `TestEnrollOrJWT`, e2e `28-two-step` |
| `GET /api/auth/sessions` | authenticated | own session | own user | Go `TestMySessions`; e2e `29-sessions` |
| `GET /api/billing` | role | tenant admin, `billing.view` | yes (another tenant's invoice: 404) | Go `TestInvoiceLifecycle`; e2e `12-billing` |
| `GET /api/billing/invoices/{id}` | role | tenant admin, `billing.view` | yes (another tenant's invoice: 404) | Go `TestInvoiceLifecycle`; e2e `12-billing` |
| `GET /api/chat/conversations` | authenticated | participant check | no (platform-wide); participants only | Go chat tests |
| `GET /api/chat/conversations/{id}` | authenticated | participant check | no (platform-wide); participants only | Go chat tests |
| `GET /api/chat/conversations/{id}/messages` | authenticated | participant check | no (platform-wide); participants only | Go chat tests |
| `GET /api/chat/unread-count` | authenticated | participant check | no (platform-wide); participants only | Go chat tests |
| `GET /api/community/blocks` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `GET /api/community/people` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `GET /api/community/posts` | optional | optional; signed-in caller sees own extras | blocks and visibility decided in the service | e2e `18-community-social` |
| `GET /api/community/posts/my` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `GET /api/community/posts/{id}` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `GET /api/community/posts/{id}/comments` | optional | optional; signed-in caller sees own extras | blocks and visibility decided in the service | e2e `18-community-social` |
| `GET /api/community/posts/{id}/reactions` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/community/profiles/{id}` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `GET /api/community/profiles/{id}/offers` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `GET /api/community/profiles/{id}/posts` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `GET /api/crop-requests` | role | `prices.record` to request; Platform Admin decides | yes (own tenant's requests) | Go `crop_test.go` |
| `GET /api/crop-requests/pending-count` | role | `prices.record` to request; Platform Admin decides | yes (own tenant's requests) | Go `crop_test.go` |
| `GET /api/crops` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/finances/entries` | role | farmer / member, own records | own user | Go financial tests |
| `GET /api/finances/summary` | role | farmer / member, own records | own user | Go financial tests |
| `GET /api/guides` | authenticated | `guides.manage` to write; readers by scope | yes: `ScopeOf` on every write; another tenant: 404 | Go `guide_test.go`, `TestGuidesAreScoped`; e2e `22-guides`, `30` |
| `GET /api/guides/{id}` | authenticated | `guides.manage` to write; readers by scope | yes: `ScopeOf` on every write; another tenant: 404 | Go `guide_test.go`, `TestGuidesAreScoped`; e2e `22-guides`, `30` |
| `GET /api/health` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/lgu/dashboard` | role | staff/admin role gate | yes (stored actor) | Go analytics tests |
| `GET /api/locations` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/locations/search` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/locations/version` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/locations/{code}` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/market-prices` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/market-prices/latest` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/market-prices/reference` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/notifications` | authenticated | own notifications | own user | Go notification tests |
| `GET /api/notifications/unread-count` | authenticated | own notifications | own user | Go notification tests |
| `GET /api/platform/ai/settings` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/ai/usage` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/billing/settings` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/crops` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/crops/unmatched` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/invoices` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/invoices/{id}` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/overview` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/plans` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/reports` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/tenants` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/tenants/{id}` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/tenants/{id}/ai` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/tenants/{id}/export` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/tenants/{id}/quote` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/platform/tenants/{id}/staff` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `GET /api/price-watches` | role | farmer / member, own records | own user | Go financial tests |
| `GET /api/produce/listings` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/produce/listings/{id}` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/produce/transactions` | authenticated | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `GET /api/produce/transactions/{id}` | authenticated | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `GET /api/programs` | public | none: open programs are published | published data only; a beneficiary list is never public | e2e `30` (list), Go `TestBeneficiaryListFilesBelongToOneTenant` |
| `GET /api/programs/applications/my` | role | `programs.manage` / `applications.review`; farmers apply; list readers via `canViewList` | yes: `authorizeRecord` + `repository.Scope` on every write | Go `TestProgramsAreScoped`, `TestBeneficiaryListFilesBelongToOneTenant`, `TestCrossTenantGovernanceIsDenied`; e2e `30` |
| `GET /api/internal/metrics` | public (token) | the bearer token `METRICS_TOKEN`, compared in constant time by the handler; 404 when unset | n/a: counts and timings per route pattern, no records | Go `TestMetricsNeedTheRightBearerToken`, `TestRequestsAreCountedByRoutePatternNotAddress`; e2e `36` |
| `GET /api/push/config` | authenticated | any signed-in account | n/a: no record; says whether notifications exist and the public key | e2e `35` |
| `GET /api/rotation-planner/crops` | role | farmer; static crop list, nothing stored | none (no governed or personal data) | Go `TestRotationRoutesAreFarmerOnly`; e2e `58` |
| `GET /api/presence` | authenticated | any signed-in account, up to 50 ids | no record: says which of the asked people have the app open; never a blocked pair, the Platform Admin or a not-approved account | Go `presence_service_test.go`, e2e `54` |
| `POST /api/push/subscriptions` | authenticated | any signed-in account, for their own devices only | n/a: the device is the caller's; an address moves to the latest caller | Go `TestSubscribingValidatesTheDeviceAddressAndKeys`, `TestAPersonKeepsFiveDevicesAndAnAddressBelongsToOnePerson`; e2e `35` |
| `POST /api/field-report/analyze` | role | farmer; the drawn outline is read in memory only, nothing is stored or logged | none (no stored record; the outline is the farmer's own location) | Go `TestFieldReportRouteIsFarmerOnly`, `TestTheOutlineNeverReachesTheLog`, `field_test.go` |
| `GET /api/farms` | role | farmer, own farms only (`farmer_id` in every query) | own user; tenant and place from the stored account | Go `farm_service_test.go` (owner, consent, limits, privacy), `TestFarmErrorsAnswerWithTheRightStatusAndNoOutline` |
| `POST /api/farms` | role | farmer, own farms only (`farmer_id` in every query) | own user; tenant and place from the stored account | Go `farm_service_test.go` (owner, consent, limits, privacy), `TestFarmErrorsAnswerWithTheRightStatusAndNoOutline` |
| `GET /api/farms/{id}` | role | farmer, own farms only (`farmer_id` in every query) | own user; tenant and place from the stored account | Go `farm_service_test.go` (owner, consent, limits, privacy), `TestFarmErrorsAnswerWithTheRightStatusAndNoOutline` |
| `PUT /api/farms/{id}` | role | farmer, own farms only (`farmer_id` in every query) | own user; tenant and place from the stored account | Go `farm_service_test.go` (owner, consent, limits, privacy), `TestFarmErrorsAnswerWithTheRightStatusAndNoOutline` |
| `DELETE /api/farms/{id}` | role | farmer, own farms only (`farmer_id` in every query) | own user; tenant and place from the stored account | Go `farm_service_test.go` (owner, consent, limits, privacy), `TestFarmErrorsAnswerWithTheRightStatusAndNoOutline` |
| `POST /api/farms/{id}/submit` | role | farmer, own farms only (`farmer_id` in every query) | own user; tenant and place from the stored account | Go `farm_service_test.go` (owner, consent, limits, privacy), `TestFarmErrorsAnswerWithTheRightStatusAndNoOutline` |
| `GET /api/lgu/farms` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: every query is scoped to the actor's own tenant (`TenantScope`), another municipality's farm and every draft are 404 | Go `farm_team_test.go`, `TestFarmsAreScoped`; e2e `60` |
| `GET /api/lgu/farms/export` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: every query is scoped to the actor's own tenant (`TenantScope`), another municipality's farm and every draft are 404 | Go `farm_team_test.go`, `TestFarmsAreScoped`; e2e `60` |
| `GET /api/lgu/farms/pending-count` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: every query is scoped to the actor's own tenant (`TenantScope`), another municipality's farm and every draft are 404 | Go `farm_team_test.go`, `TestFarmsAreScoped`; e2e `60` |
| `GET /api/lgu/farms/stats` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: every query is scoped to the actor's own tenant (`TenantScope`), another municipality's farm and every draft are 404 | Go `farm_team_test.go`, `TestFarmsAreScoped`; e2e `60` |
| `GET /api/lgu/farms/{id}` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: every query is scoped to the actor's own tenant (`TenantScope`), another municipality's farm and every draft are 404 | Go `farm_team_test.go`, `TestFarmsAreScoped`; e2e `60` |
| `POST /api/lgu/farms/{id}/reject` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: every query is scoped to the actor's own tenant (`TenantScope`), another municipality's farm and every draft are 404 | Go `farm_team_test.go`, `TestFarmsAreScoped`; e2e `60` |
| `POST /api/lgu/farms/{id}/revoke` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: every query is scoped to the actor's own tenant (`TenantScope`), another municipality's farm and every draft are 404 | Go `farm_team_test.go`, `TestFarmsAreScoped`; e2e `60` |
| `POST /api/lgu/farms/{id}/verify` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: every query is scoped to the actor's own tenant (`TenantScope`), another municipality's farm and every draft are 404 | Go `farm_team_test.go`, `TestFarmsAreScoped`; e2e `60` |
| `DELETE /api/lgu/farms/assist/{id}` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: scoped to the actor's own tenant (`TenantScope`) AND to drafts the actor made (`assisted_by`, never sent); the farmer must be an approved farmer of the same tenant, else 404; staff have no way to send a farm | Go `farm_assist_test.go`, `TestAssistedFarmsAreScoped`; e2e `30` |
| `GET /api/lgu/farms/assist` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: scoped to the actor's own tenant (`TenantScope`) AND to drafts the actor made (`assisted_by`, never sent); the farmer must be an approved farmer of the same tenant, else 404; staff have no way to send a farm | Go `farm_assist_test.go`, `TestAssistedFarmsAreScoped`; e2e `30` |
| `POST /api/lgu/farms/assist` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: scoped to the actor's own tenant (`TenantScope`) AND to drafts the actor made (`assisted_by`, never sent); the farmer must be an approved farmer of the same tenant, else 404; staff have no way to send a farm | Go `farm_assist_test.go`, `TestAssistedFarmsAreScoped`; e2e `30` |
| `PUT /api/lgu/farms/assist/{id}` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: scoped to the actor's own tenant (`TenantScope`) AND to drafts the actor made (`assisted_by`, never sent); the farmer must be an approved farmer of the same tenant, else 404; staff have no way to send a farm | Go `farm_assist_test.go`, `TestAssistedFarmsAreScoped`; e2e `30` |
| `GET /api/lgu/farms/assist/farmers` | role | `farms.verify` (tenant admin implicit); the Platform Admin and farmers are refused; checked in the service (`teamActor`) | yes: only approved farmers of the actor's own tenant (query on `tenant_id` from the stored actor); answers id, name and barangay only | Go `TestAssistFarmerSearchShowsOnlyIdNameBarangay`; e2e `30` |
| `POST /api/rotation-planner/apply` | role | farmer, own calendar only (via `FarmCalendarService`; the server computes the dates) | own user | Go `TestRotationApply*`, `TestRotationRoutesAreFarmerOnly`; e2e `58` |
| `POST /api/rotation-planner/suggest` | role | farmer; reads and stores nothing about the person | none | Go `TestRotationSuggest*`, `TestRotationRoutesAreFarmerOnly`; e2e `58` |
| `DELETE /api/push/subscriptions` | authenticated | any signed-in account, own devices only (another person's DELETE leaves it) | n/a | Go `TestAPersonKeepsFiveDevicesAndAnAddressBelongsToOnePerson`; e2e `35` |
| `GET /api/programs/drafts` | role | `programs.manage` (Platform Admin: all); members and staff without the permission get 403 | yes: `repository.Scope` (own tenant only) | Go `TestADraftIsInvisibleOutsideTheOwningTeam`, `TestDraftsNeedTheProgramsPermission`; e2e `34` |
| `GET /api/programs/{id}` | public | none: open programs are published | published data only; a beneficiary list is never public | e2e `30` (list), Go `TestBeneficiaryListFilesBelongToOneTenant` |
| `GET /api/programs/{id}/applications` | role | farmer (own applications) / `applications.review` | yes | Go `TestCrossTenantGovernanceIsDenied`; e2e `30` |
| `GET /api/programs/{id}/list` | authenticated | `programs.manage` / `applications.review`; farmers apply; list readers via `canViewList` | yes: `authorizeRecord` + `repository.Scope` on every write | Go `TestProgramsAreScoped`, `TestBeneficiaryListFilesBelongToOneTenant`, `TestCrossTenantGovernanceIsDenied`; e2e `30` |
| `GET /api/supply/orders` | authenticated | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `GET /api/supply/orders/{id}` | authenticated | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `GET /api/supply/my-products` | role | supplier only; reads only the caller's own products (paused included) | no (platform-wide marketplace); own records only | Go `market_orders_test.go` `TestPausedSupplyProductIsHiddenAndNotOrderable`; e2e `57-manage-lists` |
| `GET /api/supply/products` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/supply/products/{id}` | public | none: public data by design | no (platform-wide data) | `TestRouteGuardsAreReviewed` (listed with reason) |
| `GET /api/tenant/ai/settings` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `GET /api/tenant/ai/usage` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `GET /api/tenant/export` | role | tenant admin / staff role gate + `staff.manage` (admin only) for staff; `users.invite` for member invites; `data.export` (admin only) for export | yes: `authorizeRecord` (another tenant: 404) | Go `TestNoOneGrantsPowerTheyDoNotHold`, `TestRevokeInvite`, `TestStaffManagement`; e2e `30` |
| `GET /api/tenant/invites` | role | tenant admin / staff role gate + `staff.manage` (admin only) for staff; `users.invite` for member invites; `data.export` (admin only) for export | yes: `authorizeRecord` (another tenant: 404) | Go `TestNoOneGrantsPowerTheyDoNotHold`, `TestRevokeInvite`, `TestStaffManagement`; e2e `30` |
| `GET /api/tenant/me` | role | tenant admin / staff role gate + `staff.manage` (admin only) for staff; `users.invite` for member invites; `data.export` (admin only) for export | yes: `authorizeRecord` (another tenant: 404) | Go `TestNoOneGrantsPowerTheyDoNotHold`, `TestRevokeInvite`, `TestStaffManagement`; e2e `30` |
| `GET /api/tenant/staff` | role | tenant admin / staff role gate + `staff.manage` (admin only) for staff; `users.invite` for member invites; `data.export` (admin only) for export | yes: `authorizeRecord` (another tenant: 404) | Go `TestNoOneGrantsPowerTheyDoNotHold`, `TestRevokeInvite`, `TestStaffManagement`; e2e `30` |
| `GET /api/users/me` | authenticated | own account; `{id}/public` only to the other side of an order | own account; relationship checks | e2e `17-payment-details` |
| `GET /api/users/support-contacts` | authenticated | own account; `{id}/public` only to the other side of an order | own account; relationship checks | e2e `17-payment-details` |
| `GET /api/users/{id}/public` | authenticated | own account; `{id}/public` only to the other side of an order | own account; relationship checks | e2e `17-payment-details` |
| `GET /uploads/*` | public | none (public by URL; open item, see section 5) | no | `TestRouteGuardsAreReviewed` (listed with reason) |
| `HEAD /uploads/*` | public | none (public by URL; open item, see section 5) | no | `TestRouteGuardsAreReviewed` (listed with reason) |
| `POST /api/ai/actions/{id}/cancel` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `POST /api/ai/actions/{id}/confirm` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `POST /api/ai/chat` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `POST /api/ai/consent` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `POST /api/auth/accept-invite` | public | none (credential in the request) | no | e2e `01-login`, `27-auth-hardening`, `29-sessions`; Go auth tests |
| `POST /api/auth/verify-email` | public | none (single-use e-mail token, purpose `verify`) | no | Go `TestRevealedInviteLinksNeedEmailVerification` |
| `POST /api/auth/cancel-deletion` | public | none (single-use e-mailed token, purpose `undelete`) | no | Go `TestAccountDeletion` |
| `GET /api/privacy` | public | none (the notice is public) | no | e2e `33` |
| `GET /healthz` | public | none (answers only `ok`) | no | Go `TestHealthzAnswersOnlyOk` |
| `POST /api/files` | role | farmer, buyer or supplier; the picture is cleaned, sealed and owned by the uploader | own record | Go `TestPaymentPicturesAreUploadedPrivatelyAndOpenedOnlyWithAFreshSignedLink`; e2e `17` |
| `GET /api/files/{id}` | public | a signed link that expires in 30 minutes (the record's answer carries it); any failure answers 404 | the link only goes to people who may see the record | Go `TestLinksAreSignedExpireAndCannotBeMoved`; e2e `17` |
| `POST /api/privacy/accept` | authenticated | the signed-in person, for themselves only | own record | Go `TestConsentGivenOnTheFormIsStoredWithTheAccount`; e2e `33` |
| `GET /api/me/export` | authenticated | the signed-in person, their own rows only (filters name the person; allow-listed columns) | own records | Go `TestMyExportHasMyDataAndNoSecretsOrOtherPeoplesDetails` |
| `POST /api/me/delete-request` | authenticated | the signed-in member with their password; staff/admins refused (409) | own record | Go `TestAccountDeletion`; e2e `33` |
| `POST /api/auth/forgot-password` | public | none (credential in the request) | no | e2e `01-login`, `27-auth-hardening`, `29-sessions`; Go auth tests |
| `POST /api/auth/login` | public | none (credential in the request) | no | e2e `01-login`, `27-auth-hardening`, `29-sessions`; Go auth tests |
| `POST /api/auth/logout` | public | none (credential in the request) | no | e2e `01-login`, `27-auth-hardening`, `29-sessions`; Go auth tests |
| `POST /api/auth/mfa/disable` | enroll | enrollment token or session; own account | own account | `TestEnrollOrJWT`, e2e `28-two-step` |
| `POST /api/auth/mfa/enable` | enroll | enrollment token or session; own account | own account | `TestEnrollOrJWT`, e2e `28-two-step` |
| `POST /api/auth/mfa/setup` | enroll | enrollment token or session; own account | own account | `TestEnrollOrJWT`, e2e `28-two-step` |
| `POST /api/auth/mfa/verify` | public | none (credential in the request) | no | e2e `01-login`, `27-auth-hardening`, `29-sessions`; Go auth tests |
| `POST /api/auth/refresh` | public | none (credential in the request) | no | e2e `01-login`, `27-auth-hardening`, `29-sessions`; Go auth tests |
| `POST /api/auth/register` | public | none (credential in the request) | no | e2e `01-login`, `27-auth-hardening`, `29-sessions`; Go auth tests |
| `POST /api/auth/reset-password` | public | none (credential in the request) | no | e2e `01-login`, `27-auth-hardening`, `29-sessions`; Go auth tests |
| `POST /api/auth/sessions/revoke-others` | authenticated | own session | own user | Go `TestMySessions`; e2e `29-sessions` |
| `POST /api/chat/conversations` | authenticated | participant check | no (platform-wide); participants only | Go chat tests |
| `POST /api/chat/conversations/{id}/messages` | authenticated | participant check | no (platform-wide); participants only | Go chat tests |
| `POST /api/community/blocks/{id}` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `POST /api/community/posts` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `POST /api/community/posts/{id}/comments` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `POST /api/community/posts/{id}/react` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `POST /api/community/posts/{id}/upvote` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `POST /api/community/profiles/{id}/follow` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `POST /api/community/reports` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `POST /api/crop-requests` | role | `prices.record` to request; Platform Admin decides | yes (own tenant's requests) | Go `crop_test.go` |
| `POST /api/finances/entries` | role | farmer / member, own records | own user | Go financial tests |
| `POST /api/guides` | authenticated | `guides.manage` to write; readers by scope | yes: `ScopeOf` on every write; another tenant: 404 | Go `guide_test.go`, `TestGuidesAreScoped`; e2e `22-guides`, `30` |
| `POST /api/guides/{id}/archive` | authenticated | `guides.manage` to write; readers by scope | yes: `ScopeOf` on every write; another tenant: 404 | Go `guide_test.go`, `TestGuidesAreScoped`; e2e `22-guides`, `30` |
| `POST /api/guides/{id}/publish` | authenticated | `guides.manage` to write; readers by scope | yes: `ScopeOf` on every write; another tenant: 404 | Go `guide_test.go`, `TestGuidesAreScoped`; e2e `22-guides`, `30` |
| `POST /api/internal/jobs/run` | public | shared secret (header, 404 when unset) | no (system) | `TestJobsRouteNeedsTheSecret` |
| `POST /api/market-prices` | role | `prices.record` | yes: `authorizeRecord` + `repository.Scope` | Go `TestPriceEditAndDelete`, `TestPricesAreScoped`; e2e `30` |
| `POST /api/market-prices/bulk` | role | `prices.record` | yes: `authorizeRecord` + `repository.Scope` | Go `TestPriceEditAndDelete`, `TestPricesAreScoped`; e2e `30` |
| `POST /api/platform/ai/test` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/platform/crops` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/platform/crops/unmatched/assign` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/platform/invites/{id}/resend` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/platform/invoices/{id}/issue` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/platform/invoices/{id}/pay` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/platform/invoices/{id}/void` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/platform/plans` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/platform/tenants` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/platform/tenants/{id}/admin` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/platform/tenants/{id}/convert-pilot` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/platform/tenants/{id}/invoices` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `POST /api/price-watches` | role | farmer / member, own records | own user | Go financial tests |
| `POST /api/produce/listings` | role | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `POST /api/produce/transactions` | role | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `POST /api/produce/transactions/{id}/quote-decision` | authenticated | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `POST /api/programs` | role | `programs.manage` / `applications.review`; farmers apply; list readers via `canViewList` | yes: `authorizeRecord` + `repository.Scope` on every write | Go `TestProgramsAreScoped`, `TestBeneficiaryListFilesBelongToOneTenant`, `TestCrossTenantGovernanceIsDenied`; e2e `30` |
| `POST /api/programs/{id}/applications` | role | farmer (own applications) / `applications.review` | yes | Go `TestCrossTenantGovernanceIsDenied`; e2e `30` |
| `POST /api/supply/orders` | role | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `POST /api/supply/orders/{id}/quote-decision` | authenticated | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `POST /api/supply/products` | role | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `POST /api/tenant/ai/test` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `POST /api/tenant/invites` | role | tenant admin / staff role gate + `staff.manage` (admin only) for staff; `users.invite` for member invites; `data.export` (admin only) for export | yes: `authorizeRecord` (another tenant: 404) | Go `TestNoOneGrantsPowerTheyDoNotHold`, `TestRevokeInvite`, `TestStaffManagement`; e2e `30` |
| `POST /api/tenant/invites/bulk` | role | tenant admin / staff role gate + `staff.manage` (admin only) for staff; `users.invite` for member invites; `data.export` (admin only) for export | yes: `authorizeRecord` (another tenant: 404) | Go `TestNoOneGrantsPowerTheyDoNotHold`, `TestRevokeInvite`, `TestStaffManagement`; e2e `30` |
| `POST /api/tenant/invites/bulk-jobs` | role | `users.invite`; each row re-checks the permission and the tenant at run time | yes: a job is stored with its tenant and actor | Go `TestBulkInviteJob` |
| `GET /api/tenant/invites/bulk-jobs/{id}` | role | only the person who started the job, in their tenant (anyone else: 404) | yes | Go `TestBulkInviteJob` |
| `POST /api/tenant/invites/{id}/resend` | role | tenant admin / staff role gate + `staff.manage` (admin only) for staff; `users.invite` for member invites; `data.export` (admin only) for export | yes: `authorizeRecord` (another tenant: 404) | Go `TestNoOneGrantsPowerTheyDoNotHold`, `TestRevokeInvite`, `TestStaffManagement`; e2e `30` |
| `POST /api/tenant/staff` | role | tenant admin / staff role gate + `staff.manage` (admin only) for staff; `users.invite` for member invites; `data.export` (admin only) for export | yes: `authorizeRecord` (another tenant: 404) | Go `TestNoOneGrantsPowerTheyDoNotHold`, `TestRevokeInvite`, `TestStaffManagement`; e2e `30` |
| `POST /api/upload` | authenticated | signed in | no (file name carries the user id) | `TestUploadValidation` |
| `PUT /api/admin/users/{id}/approve` | role | `users.approve`, role gate | yes: `canGovern` (another tenant: 404) | Go `TestUserStatusChangesAreAuditedAndJurisdictionEnforced`; e2e `30` |
| `PUT /api/admin/users/{id}/reject` | role | `users.approve`, role gate | yes: `canGovern` (another tenant: 404) | Go `TestUserStatusChangesAreAuditedAndJurisdictionEnforced`; e2e `30` |
| `PUT /api/admin/users/{id}/suspend` | role | `users.approve`, role gate | yes: `canGovern` (another tenant: 404) | Go `TestUserStatusChangesAreAuditedAndJurisdictionEnforced`; e2e `30` |
| `PUT /api/admin/users/{id}/unsuspend` | role | `users.approve`, role gate | yes: `canGovern` (another tenant: 404) | Go `TestUserStatusChangesAreAuditedAndJurisdictionEnforced`; e2e `30` |
| `PUT /api/chat/conversations/{id}/read` | authenticated | participant check | no (platform-wide); participants only | Go chat tests |
| `PUT /api/community/posts/{id}` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `PUT /api/community/profiles/me` | authenticated | signed in; author/owner checks, blocks | no (platform-wide); owner checks | Go community/profile tests; e2e `18`, `20`, `21` |
| `PUT /api/crop-requests/{id}/approve` | role | `prices.record` to request; Platform Admin decides | yes (own tenant's requests) | Go `crop_test.go` |
| `PUT /api/crop-requests/{id}/reject` | role | `prices.record` to request; Platform Admin decides | yes (own tenant's requests) | Go `crop_test.go` |
| `PUT /api/guides/{id}` | authenticated | `guides.manage` to write; readers by scope | yes: `ScopeOf` on every write; another tenant: 404 | Go `guide_test.go`, `TestGuidesAreScoped`; e2e `22-guides`, `30` |
| `PUT /api/market-prices/{id}` | role | `prices.record` | yes: `authorizeRecord` + `repository.Scope` | Go `TestPriceEditAndDelete`, `TestPricesAreScoped`; e2e `30` |
| `PUT /api/notifications/read-all` | authenticated | own notifications | own user | Go notification tests |
| `PUT /api/notifications/{id}/read` | authenticated | own notifications | own user | Go notification tests |
| `PUT /api/platform/ai/settings` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `PUT /api/platform/crops/{id}` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `PUT /api/platform/crops/{id}/reactivate` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `PUT /api/platform/crops/{id}/retire` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `PUT /api/platform/plans/{code}` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `PUT /api/platform/reports/{id}/resolve` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `PUT /api/platform/tenants/{id}` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `PUT /api/platform/tenants/{id}/ai` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `PUT /api/platform/tenants/{id}/status` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `PUT /api/platform/tenants/{id}/subscription` | role | role `super_admin` (Platform Admin) | platform-wide by design | `TestRouteGuardsAreReviewed`; e2e `30` (A's admin refused, 403 by role) |
| `PUT /api/price-watches/{id}` | role | farmer / member, own records | own user | Go financial tests |
| `PUT /api/produce/listings/{id}` | role | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `PUT /api/produce/transactions/{id}/status` | authenticated | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `PUT /api/programs/applications/{appId}/status` | role | `programs.manage` / `applications.review`; farmers apply; list readers via `canViewList` | yes: `authorizeRecord` + `repository.Scope` on every write | Go `TestProgramsAreScoped`, `TestBeneficiaryListFilesBelongToOneTenant`, `TestCrossTenantGovernanceIsDenied`; e2e `30` |
| `PUT /api/programs/{id}/list` | role | `programs.manage` / `applications.review`; farmers apply; list readers via `canViewList` | yes: `authorizeRecord` + `repository.Scope` on every write | Go `TestProgramsAreScoped`, `TestBeneficiaryListFilesBelongToOneTenant`, `TestCrossTenantGovernanceIsDenied`; e2e `30` |
| `PUT /api/programs/{id}/status` | role | `programs.manage` / `applications.review`; farmers apply; list readers via `canViewList` | yes: `authorizeRecord` + `repository.Scope` on every write | Go `TestProgramsAreScoped`, `TestBeneficiaryListFilesBelongToOneTenant`, `TestCrossTenantGovernanceIsDenied`; e2e `30` |
| `PUT /api/supply/orders/{id}/payment-ref` | authenticated | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `PUT /api/supply/orders/{id}/payment-status` | authenticated | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `PUT /api/supply/orders/{id}/status` | authenticated | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `PUT /api/supply/products/{id}` | role | role per route; the two sides of an order only | no (platform-wide marketplace); party checks | Go `market_orders_test.go`; e2e `17-payment-details` |
| `PUT /api/tenant/ai/settings` | role | role gate + `ai.use` / admin; own tenant's key only | yes (stored actor) | Go `TestAKeyIsNeverUsedForAnotherTenant`, `ai_test.go`, e2e `13-ai`, `24-agribot-confirm` |
| `PUT /api/tenant/staff/{id}` | role | tenant admin / staff role gate + `staff.manage` (admin only) for staff; `users.invite` for member invites; `data.export` (admin only) for export | yes: `authorizeRecord` (another tenant: 404) | Go `TestNoOneGrantsPowerTheyDoNotHold`, `TestRevokeInvite`, `TestStaffManagement`; e2e `30` |
| `PUT /api/tenant/settings/farm-target` | role | Municipal/City Admin only (route role + service check); staff, farmers and the Platform Admin refused | own tenant only (the tenant comes from the stored actor); audited `tenant.settings` | Go `farm_assist_test.go` |
| `PUT /api/users/me` | authenticated | own account; `{id}/public` only to the other side of an order | own account; relationship checks | e2e `17-payment-details` |
| `PUT /api/users/me/password` | authenticated | own account; `{id}/public` only to the other side of an order | own account; relationship checks | e2e `17-payment-details` |
| `PUT /api/users/me/photo` | authenticated | own account; `{id}/public` only to the other side of an order | own account; relationship checks | e2e `17-payment-details` |

## 4. Rules that were checked with tests

- Another municipality's people get **404** for every governed record (people, staff, invitations, programs, applications, beneficiary lists, prices, guides, invoices) and nothing of B changes (`30-tenant-isolation`, about 60 attempts).
- A malformed id is 404, not an error page (`30-tenant-isolation`).
- Nobody grants a permission they do not hold: staff cannot create staff, change anyone's permissions (their own included) or reissue invitations; even an admin cannot hand out `staff.manage`, `billing.view`, `data.export` or an invented permission (`TestNoOneGrantsPowerTheyDoNotHold`).
- The member invitation route never creates an admin, staff or Platform Admin; only the Platform Admin adds a Municipal/City Admin (`TestInvitationsCannotCreateGovernanceAccounts`).
- Presets are copied onto the account, never referenced (`TestPresetsAreCopiedNotReferenced`).
- A profile update cannot change role, status or tenant (`TestProfileUpdateCannotChangeRoleStatusOrTenant`).
- One municipality's AI key is never used for another municipality's people (`TestAKeyIsNeverUsedForAnotherTenant`); the AI chat reads the tenant and person from the stored account.
- A beneficiary-list file cannot be opened with another tenant's id (`TestBeneficiaryListFilesBelongToOneTenant`); every write to a governed collection is scoped (`scope_test.go`, with mutation checks).
- No collection is touched outside a repository package, and no route is added without a reviewed guard.

## 5. Open items (not done in P3)

- **Reads by id** (`GetProgramByID`, `priceRepo.FindByID`, `guides.Get`, ...) are still unscoped: the service authorizes the record straight after loading it, so a probe can be audited as `denied`. They are covered by the e2e matrix, not by the repository. Making every read take a scope would lose that audit trail; decide when the alerting work (P8) needs it.
- **`users`**: `FindByID` is global because authentication and the marketplace need it; staff-management and approval paths authorize the loaded record. There is no `Scope` on user writes yet.
- **Uploaded pictures** (`/uploads/*`, Cloudinary/R2 URLs) are public by URL; payment proofs and QR codes use them. Authorized serving or signed URLs belong to P4/P6.
- **SSE**: the AgriBot stream is bound to the stored actor and ends when the session is revoked; there is no tenant-wide event stream.
- **PSGC**: invited members carry their municipality's codes; the free-text barangay name is not validated against the PSGC list (P4).
- A tenant admin's **position** and similar labels are display only; they never grant access.

