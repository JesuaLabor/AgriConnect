# AgriConnect

Monorepo: `backend/` (Go API + MongoDB), `web/` (Vite React 19), `mobile/` (Vite React 18 PWA, not Expo), `packages/api-client/` (shared TS client). Details: `.claude/skills/project-knowledge/SKILL.md`.

## Commands
- All services: `./run_mobile_web_backend_locally.sh`
- Backend: `cd backend && go run ./cmd/api/main.go`; verify with `go build ./... && go vet ./... && go test ./...`
- Mongo-backed Go tests are skipped unless `TEST_MONGO_URI` is set (e.g. a local `mongod`); always run them with it and check for no SKIP lines.
- Web/mobile: `npm run dev|build` in each dir; web also `npm run lint`

## Conventions
- Programs have a type: `application` (default; farmers apply) or `beneficiary_list` (staff attach a PDF of beneficiaries; no applications). The PDF lives in MongoDB GridFS (`program_lists` bucket), is never public, and is served only by `GET /api/programs/{id}/list` after `canViewList` (approved farmers of the program's town, staff of that jurisdiction, Super Admin). Size limit: `PROGRAM_LIST_MAX_MB` (default 10).
- Audit trail: privileged actions (LGU staff / Super Admin) are recorded via `AuditService.Log` in the service layer into the insert-only `audit_logs` collection (never add update/delete). Viewer: `/lgu/audit`, `/admin/audit`; API `GET /api/audit-logs`. New privileged action → add a `Log` call and a test.
- Backend layering: router → handler → service → repository → models. No DB access in handlers.
- Web and mobile each use their own `src/api/`; `packages/api-client` is currently unused by either (adopt or delete — undecided).
- Never commit `backend/.env`, `node_modules`, `dist`, `uploads/`, `backend/bin`, or logs (no `.gitignore` yet — add one before committing).
- Secrets (`MONGO_URI`, `JWT_SECRET`, S3 keys) come from env only.
