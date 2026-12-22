---
name: project-knowledge
description: Architecture, layout, and run/build facts for AgriConnect (Go API + React web + React PWA). Use before exploring the codebase, adding an endpoint or feature, or running the stack.
---

# AgriConnect project knowledge

Agri marketplace/community platform: produce listings, supply, prices, financial records, chat, community, programs, notifications, analytics, admin.

## Layout
- `backend/` — Go 1.26 API (chi router, MongoDB driver v2, JWT, S3 storage). Entry: `cmd/api/main.go`.
  - Layers in `internal/`: `router` → `handler` → `service` → `repository` → `models`; plus `middleware` (auth, rbac, cors), `config`, `database`, `cache`, `storage`.
  - Config via `backend/.env` (see `.env.example`). Uploads in `backend/uploads`.
- `web/` — Vite + React 19 + TS web app (`pages/`, `components/`, `contexts/`, `api/`). Port 5173.
- `mobile/` — Vite + React 18 PWA (`screens/`, `components/`, `contexts/`, `db/` Dexie offline store, `api/`). Port 5174. Despite the name, it is not Expo/React Native.
- `render.yaml` — Render deploy (Docker backend, Singapore; `MONGO_URI` set in dashboard).

## Run / build
- Everything: `./run_project.sh` (frees ports 8080/5173/8081, checks MongoDB on 27017, starts API on 8080, optional cloudflared tunnel, writes `mobile/.env` `VITE_API_URL`).
- Backend: `cd backend && go run ./cmd/api/main.go`; check with `go build ./... && go vet ./...`.
- Web: `cd web && npm run dev | build | lint` (oxlint). Mobile: `cd mobile && npm run dev | build`.

## UI icons (web and mobile)
`web/src/components/Icon.tsx` (same file in `mobile/src/components/`) maps semantic names to lucide-react icons (`size` defaults to 1em, colour inherits). Lists/maps that hold icons store elements (`icon: <Icon name="cart" />`, typed `React.ReactNode`), so renderers just print `{item.icon}`. Crop lookups keep emoji and carry a `// emoji-ok: crop` marker. `scripts/check-emoji.mjs` is the guard (CI).

## Tenants (SaaS)
- Roles: `super_admin` (Platform Admin), `tenant_admin` (Municipal/City Admin), `lgu_staff` (permissions: users.approve, users.invite, programs.manage, applications.review, prices.record, audit.view; presets in `models.PermissionPresets`), `farmer`/`buyer`/`supplier`.
- Tenant = `tenants` collection, unique place key (region|province|municipality). Users/programs/applications/prices/audit carry `tenant_id`. Registration resolves the tenant from the chosen place; creating a tenant attaches earlier registrations.
- `User.Position` is an optional job title for staff/admins (set by the tenant admin, or by a tenant admin on their own profile); it never grants access. `AuditEntry.ActorPosition` and `Post/Comment.AuthorPosition` snapshot it; chat participants get the current value on read.
- Learn & Field Guides (`guides` collection, `service/guide_service.go`, `models/guide.go`): municipality-scoped (needs `guides.manage`, tenant-isolated, 404 across tenants) or platform-scoped; see docs/FEATURES.md "Learn & Field Guides". Web `components/community/guides/`, `pages/GuideEditorPage.tsx`; mobile `screens/GuidesScreen.tsx` (read-only).
- Enforcement lives in `service/access.go` (`canGovern`, `authorize`) plus `AccountActive` (suspended tenant blocks its team within the 15 s cache). Invites: `InviteService` (token purpose `invite` in `password_reset_tokens`), emailed via Brevo; the link is returned to the inviter only when no email was delivered.
- API: `/api/platform/*` (Platform Admin), `/api/tenant/*` (the tenant's team). Web pages: `/platform/tenants`, `/team`, `/accept-invite` (also in the mobile PWA).
- Tests: `service/tenant_test.go` (cross-tenant denial, invites, lifecycle, migration); a live scenario script lived in the session scratchpad, not in the repo.

## Crop catalog and price governance
`models/crop.go` (categories fixed server-side, units, `NormalizeCropKey`), `repository/{crop,crop_request,price}_repository.go`, `service/{crop_service,crop_migration,price_service}.go`, `handler/{crop,price}_handler.go`. Collections `crops` (unique multikey index on `keys`), `crop_requests` (partial unique index: one pending per tenant+key), `market_prices` (+ `crop_id`, `edited`, soft-delete `deleted_at`). Routes: public `GET /api/crops`; Platform Admin `/api/platform/crops[...]` and `PUT /api/crop-requests/{id}/approve|reject`; staff `POST/GET /api/crop-requests`, `PUT/DELETE /api/market-prices/{id}`. Prices list/latest accept `cropId`, `tenantId`. Web: `pages/CropCatalogPage.tsx`, `components/CropPicker.tsx`, `components/crop/RequestCropModal.tsx`, `pages/ManageMarketPricesPage.tsx`; crop emoji are data (`web/src/data/cropEmoji.ts` is in the emoji guard's data list).

Price quality (`service/price_quality.go`, `components/prices/{PriceHint,EditedNote,BulkPriceEntry}.tsx`): outlier check via `checkOutlier` (median computed in Go from `PriceRepository.RecentPrices`, constants at the top of the file), `Reference` endpoint, edit snapshot fields on `MarketPrice`, bulk entry `CreatePriceRecordsBulk` (per-row results; table draft kept in localStorage).

## Price alerts, overview, export, e2e
`models/price_watch.go`, `repository/price_watch_repository.go`, `service/price_alert_service.go` (hooked from `PriceService` via `SetAlerts`), `handler/price_watch_handler.go`; web `components/prices/PriceAlerts.tsx`, mobile `screens/PricesScreen.tsx`. Overview: `service/overview_service.go`, `repository/overview_repository.go`, web `components/PlatformOverview.tsx`. Audit export: `service/audit_export.go` (shares `filterConds` with `List`). Browser tests: `e2e/` (Playwright, `run-stack.mjs` starts the stack; helpers in `e2e/helpers`).

## Places (PSGC)
`internal/psgc` (embedded dataset, `Normalize`, `Locate`, `Match`), `cmd/psgcimport`, `handler/location_handler.go`, `service/location.go` (code helpers), `models/place.go`. Places are compared and filtered by code only (see docs/FEATURES.md, "Places (PSGC)"). Web: `api/location.ts` (cached lists), `components/LocationSelector.tsx` (drill-down picker), `hooks/usePlaceLists.ts` (filters, with `regionCodeOf`/`provinceCodeOf`/`municipalityCodeOf`). Mobile: `api/location.ts`, `components/LocationPicker.tsx` (sheet; the user's own area is prefetched at sign-in).

## Billing, jobs, export
Backend: `models/{plan,invoice,job}.go`, `repository/{plan,invoice,job_run,export}_repository.go`, `service/{billing_quote,billing_service,billing_reminders,jobs,tenant_export}.go`, `handler/{billing,jobs,export}_handler.go`. Web: `api/billing.ts`, `pages/{PlatformBillingPage,BillingPage,InvoicePage}.tsx`, `components/billing/{BillingUi,SubscriptionPanel}.tsx` (the panel sits in the tenant dialog of `PlatformTenantsPage`), `utils/money.ts`. Scheduler: `.github/workflows/jobs.yml`. Env: see `backend/.env.example` (BILLING_*, SELLER_*, JOBS_SECRET).

## AI assistant
Backend: `internal/{secret,netguard}`, `internal/ai/{types,provider,anthropic,openai,gemini,sse,errors,loop,help}.go` (+ `help/platform.md`, `testdata/`), `models/ai.go`, `repository/ai_repository.go`, `service/{ai_settings_service,ai_service,ai_prompt,ai_tools}.go`, `handler/ai_handler.go`. Web: `api/ai.ts` (settings, SSE client), `components/ai/{AiSettingsSection,AssistantDrawer,Markdown,AiPlatformPanel,useAiStatus}.tsx` (the drawer is opened from `HeaderBar`, rendered in a portal), `types/ai.ts`. E2E: `e2e/fake-ai.mjs` (a fake OpenAI-compatible provider run as its own process by `run-stack.mjs`; it must not run inside run-stack, whose event loop `spawnSync` blocks), `e2e/tests/13-ai.spec.ts`.

## Audit trail
`models/audit.go`, `repository/audit_repository.go` (insert-only), `service/audit_service.go` (`Log`, `List`), `handler/audit_handler.go`, `middleware/auditmeta.go`. Services call `s.audit.Log(ctx, actor, entry)` after a privileged action succeeds (nil-safe, never fails the caller). Tenant staff (with `audit.view`) see only their tenant's entries (`tenant_id`; entries written before tenants are matched by the tenant's place); the Platform Admin sees all and may filter by tenant. Web page: `web/src/pages/AuditTrailPage.tsx`.

## Beneficiary-list programs
`ProgramType` (`application` | `beneficiary_list`) on `Program`; list metadata in `Program.ListFile` (file ID and uploader are `json:"-"`). Backend: `service/program_list.go` (`UploadList`, `OpenList`, `RemoveList`, `canViewList`, notifications), GridFS methods in `repository/program_repository.go`, routes `PUT/GET/DELETE /api/programs/{id}/list`. Web: `components/ProgramListViewer.tsx` (fetches the PDF as a Blob with the login token), staff UI in `ManageGovernmentProgramsPage.tsx`, farmer UI in `GovernmentProgramsPage.tsx`. Audit actions: `program.list_upload|list_replace|list_remove`.

## Phone marketplace (`mobile/src`)
Screens: `MarketplaceScreen` (`/marketplace`, `/market/:id`), `SupplyStoreScreen` (`/supply`, `/store/:id`), `SellerScreen`, `ProduceCartScreen`, `OrdersScreen` (crop and supply orders), `OrderDetailScreen`, `ConversationsScreen`, `ChatScreen`. Logic lives in `utils/access.ts` (`isPurchaser`), `utils/orders.ts` (one order shape, `actionsFor`), `utils/produceCart.ts`, `utils/usePolling.ts`, `db/apiCache.ts` (saved copies for offline), `api/chat.ts`; shared UI in `components/` (`Sheet`, `Gallery`, `StatusPill`, `CheckoutFields`, `OrderPayment`, `MessageButton`, `CacheNote`). Orders, payments, chat sends and edits are online only. Also: `AssistantScreen` (member AgriBot), `PushCard` + `api/push.ts` + `public/push-sw.js` (notifications on the phone, sign-out removes the device). Specs: `e2e/tests/mobile/m8` to `m17`. Rules and details: docs/FEATURES.md "Phone marketplace".

## Adding a backend feature
Model → repository → service → handler → register route in `router/router.go` (apply auth/rbac middleware) → add the call to `web/src/api` and/or `mobile/src/api`.
