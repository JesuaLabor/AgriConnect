# AgriConnect

Monorepo: `backend/` (Go API + MongoDB), `web/` (Vite React 19), `mobile/` (Vite React 18 PWA, not Expo), `packages/api-client/` (shared TS client). Details: `.claude/skills/project-knowledge/SKILL.md`.

## Commands
- All services: `./run_mobile_web_backend_locally.sh`
- Backend: `cd backend && go run ./cmd/api/main.go`; verify with `go build ./... && go vet ./...`
- Web/mobile: `npm run dev|build` in each dir; web also `npm run lint`

## Conventions
- Backend layering: router → handler → service → repository → models. No DB access in handlers.
- Web and mobile each use their own `src/api/`; `packages/api-client` is currently unused by either (adopt or delete — undecided).
- Never commit `backend/.env`, `node_modules`, `dist`, `uploads/`, `backend/bin`, or logs (no `.gitignore` yet — add one before committing).
- Secrets (`MONGO_URI`, `JWT_SECRET`, S3 keys) come from env only.
