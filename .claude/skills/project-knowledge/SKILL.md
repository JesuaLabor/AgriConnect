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
- `packages/api-client/` — shared TS API client, currently NOT imported by web or mobile (they have their own `src/api/`). Undecided: adopt or delete.
- `render.yaml` — Render deploy (Docker backend, Singapore; `MONGO_URI` set in dashboard).

## Run / build
- Everything: `./run_mobile_web_backend_locally.sh` (frees ports 8080/5173/8081, checks MongoDB on 27017, starts API on 8080, optional cloudflared tunnel, writes `mobile/.env` `VITE_API_URL`).
- Backend: `cd backend && go run ./cmd/api/main.go`; check with `go build ./... && go vet ./...`.
- Web: `cd web && npm run dev | build | lint` (oxlint). Mobile: `cd mobile && npm run dev | build`.

## Audit trail
`models/audit.go`, `repository/audit_repository.go` (insert-only), `service/audit_service.go` (`Log`, `List`), `handler/audit_handler.go`, `middleware/auditmeta.go`. Services call `s.audit.Log(ctx, actor, entry)` after a privileged action succeeds (nil-safe, never fails the caller). Staff visibility = entries whose stored region/province/municipality match the staff profile. Web page: `web/src/pages/AuditTrailPage.tsx`.

## Beneficiary-list programs
`ProgramType` (`application` | `beneficiary_list`) on `Program`; list metadata in `Program.ListFile` (file ID and uploader are `json:"-"`). Backend: `service/program_list.go` (`UploadList`, `OpenList`, `RemoveList`, `canViewList`, notifications), GridFS methods in `repository/program_repository.go`, routes `PUT/GET/DELETE /api/programs/{id}/list`. Web: `components/ProgramListViewer.tsx` (fetches the PDF as a Blob with the login token), staff UI in `ManageGovernmentProgramsPage.tsx`, farmer UI in `GovernmentProgramsPage.tsx`. Audit actions: `program.list_upload|list_replace|list_remove`.

## Adding a backend feature
Model → repository → service → handler → register route in `router/router.go` (apply auth/rbac middleware) → add the call to `web/src/api` and/or `mobile/src/api`.
