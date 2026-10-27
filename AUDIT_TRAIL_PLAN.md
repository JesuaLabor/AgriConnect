# Audit Trail (Super Admin + LGU Staff) — Full Implementation Plan

Status: **implemented (not committed), see section 13 for deviations from this plan.** Date: 2026-10-27.
Scope: backend (Go) + web app. Mobile PWA is out of scope.

---

## 1. Goal and scope

Give the platform a tamper-resistant record of **who did what, to whom, when and from where** for the two privileged roles, and a sidebar page to browse it.

| In scope | Out of scope (v1) |
|---|---|
| Insert-only `audit_logs` collection written by the backend | Logging reads/page views, chat, community posts, farmer/buyer/supplier activity |
| Events from LGU staff and Super Admin actions (section 4.3) | CSV/PDF export, email alerts, log shipping to an external SIEM |
| `GET /api/audit-logs` with filters, cursor pagination, server-enforced visibility | Mobile PWA screen |
| "Audit Trail" page + sidebar item for `lgu_staff` and `super_admin` | Backfilling history from before launch (impossible) |
| Fixing two jurisdiction gaps that the log would otherwise merely record (section 6) | |

## 2. Decisions (defaults I will use unless you change them)

| # | Question | Default | Why |
|---|---|---|---|
| D1 | What can LGU staff see? | All entries in **their own municipality** (own and colleagues' actions) | Same boundary `ListUsers` uses; colleagues stay accountable to each other |
| D2 | What can Super Admin see? | Everything, plus municipality and actor-role filters | Top role, nobody above it |
| D3 | If the log write fails? | Action **succeeds**, error is logged loudly. `AUDIT_STRICT=true` env flips it to fail-closed | Demo should not break; production can opt in |
| D4 | Login events? | Yes, for `lgu_staff` and `super_admin` accounts only (success + failure) | Detects password guessing against privileged accounts without flooding the log |
| D5 | Denied attempts? | Yes: authorization failures are logged with `outcome: "denied"` | Shows attempts to act outside jurisdiction |
| D6 | Retention | Keep forever; optional `AUDIT_RETENTION_DAYS` creates a TTL index when set | Government data may have legal retention rules |
| D7 | Fix the two jurisdiction gaps in the same change? | Yes (section 6) | Otherwise the log records actions that should have been blocked |
| D8 | Export | Not in v1 | Add when asked |

---

## 3. Architecture

```
HTTP request
  └─ middleware.AuditMeta        puts {ip, userAgent, requestId} into ctx   (new)
      └─ handler                 unchanged except 2 new handlers
          └─ service (admin / program / price / auth)
                ├─ does the action
                └─ s.audit.Log(ctx, entry)        ← NEW: one call per event, after the action
                       └─ AuditRepository.Insert  (insert-only, no update/delete methods)

GET /api/audit-logs ─ handler ─ AuditService.List(requester, filters)
                                   └─ repository.Find with server-built jurisdiction filter
```

Logging happens in the **service layer** (not a generic HTTP middleware) because only the service knows the before/after state and the target's name. The service layer cannot see `http.Request`, so request metadata travels in `context`.

---

## 4. Backend design

### 4.1 Data model — `backend/internal/models/audit.go` (new)

```go
type AuditEntry struct {
    ID           bson.ObjectID  `bson:"_id,omitempty" json:"id"`
    Timestamp    time.Time      `bson:"ts"            json:"timestamp"`
    ActorID      bson.ObjectID  `bson:"actor_id,omitempty"   json:"actorId,omitempty"` // zero for system events
    ActorName    string         `bson:"actor_name"    json:"actorName"`
    ActorRole    string         `bson:"actor_role"    json:"actorRole"`
    Action       string         `bson:"action"        json:"action"`        // e.g. "user.suspend"
    TargetType   string         `bson:"target_type"   json:"targetType"`    // user | program | application | price | session
    TargetID     string         `bson:"target_id,omitempty"  json:"targetId,omitempty"`
    TargetLabel  string         `bson:"target_label,omitempty" json:"targetLabel,omitempty"` // name snapshot
    Region       string         `bson:"region,omitempty"       json:"region,omitempty"`
    Province     string         `bson:"province,omitempty"     json:"province,omitempty"`
    Municipality string         `bson:"municipality,omitempty" json:"municipality,omitempty"`
    Changes      map[string][2]string `bson:"changes,omitempty" json:"changes,omitempty"` // field → [before, after]
    Note         string         `bson:"note,omitempty" json:"note,omitempty"`  // truncated to 500 chars
    Outcome      string         `bson:"outcome"       json:"outcome"`       // success | denied | failed
    IP           string         `bson:"ip,omitempty"  json:"ip,omitempty"`
    UserAgent    string         `bson:"user_agent,omitempty" json:"userAgent,omitempty"` // truncated to 200
    RequestID    string         `bson:"request_id,omitempty" json:"requestId,omitempty"`
}

type AuditMeta struct{ IP, UserAgent, RequestID string }
func WithAuditMeta(ctx context.Context, m AuditMeta) context.Context
func AuditMetaFrom(ctx context.Context) AuditMeta
```
Helpers live in `models` (not `middleware`) so services can read them without an import cycle.

Never stored: passwords, tokens, hashes, full request bodies.

**Indexes** (created in the repository constructor, like the other repos):
`{ts:-1,_id:-1}`, `{municipality:1,ts:-1}`, `{actor_id:1,ts:-1}`, `{action:1,ts:-1}`, plus a TTL index on `ts` only if `AUDIT_RETENTION_DAYS` > 0.

### 4.2 New backend files

| File | Content |
|---|---|
| `internal/models/audit.go` | structs above, `AuditMeta` context helpers, action constants |
| `internal/repository/audit_repository.go` | `NewAuditRepository(db)`, `Insert`, `Find(filter, cursor, limit)`. **No update or delete methods.** |
| `internal/service/audit_service.go` | `Log(ctx, entry)` (fills timestamp and meta, truncates fields, applies D3), `List(ctx, requesterID, query)` (builds the visibility filter) |
| `internal/handler/audit_handler.go` | `ListAuditLogs` |
| `internal/middleware/auditmeta.go` | `AuditMeta` middleware: IP from `r.RemoteAddr` (after RealIP), UA, `chimiddleware.GetReqID` |

### 4.3 Events and where they are raised

| Action key | Raised in | Actor | Target label | `changes` / note |
|---|---|---|---|---|
| `user.approve` `user.reject` `user.suspend` `user.unsuspend` | `AdminService.changeStatus` (after `UpdateStatus` succeeds; `denied` on the role/jurisdiction checks) | staff/admin | target full name + role | `status: [old,new]` |
| `program.create` | `ProgramService.CreateProgram` | staff/admin | program title | jurisdiction from the program |
| `program.status` | `ProgramService.UpdateProgramStatus` (needs the actor ID — signature change, handler passes it) | staff/admin | program title | `status: [old,new]` |
| `application.review` | `ProgramService.ReviewApplication` | staff/admin | applicant name + program title | `status: [old,new]`, remarks in `note` |
| `price.record` | `PriceService.CreatePriceRecord` | staff | crop name | `price`, `region`; jurisdiction = recorder's profile |
| `auth.login` `auth.login_failed` | `AuthService.Login` — **only when the account's role is `lgu_staff` or `super_admin`** | the account | email | for failures, `actor` = account found by email (unknown emails are not logged) |
| `auth.password_reset` `auth.password_change` | `AuthService.ResetPassword`, `UserService.ChangePassword` — privileged roles only | the account | — | — |
| `system.seed_admin` | `AuthService.SeedSuperAdmin` when it creates the account | system | email | — |

Every call is one line, e.g. `s.audit.Log(ctx, models.AuditEntry{Action: "user.suspend", ...})`. Services get a new `audit *AuditService` constructor parameter (wired in `cmd/api/main.go`).

### 4.4 Read API

`GET /api/audit-logs` — auth required, roles `lgu_staff`, `super_admin`.

Query parameters (all optional): `action` (exact, or group like `user.*`), `actorId`, `role`, `outcome`, `from`, `to` (`YYYY-MM-DD`, inclusive), `q` (matches actor name or target label, case-insensitive, regex-escaped), `municipality` (**super admin only**, ignored for staff), `limit` (default 25, max 100), `cursor`.

Response:
```json
{ "items": [ { ...AuditEntry } ], "nextCursor": "base64(ts|id)" }   // nextCursor is "" on the last page
```
Sort: `ts` desc, `_id` desc. Cursor pagination, not page numbers, because the log only grows.

**Visibility is built on the server and cannot be overridden by query parameters:**
- `super_admin`: no restriction.
- `lgu_staff`: `region` = staff region; `province` and `municipality` added when the staff profile has them. Same semantics as `ListUsers`. Only entries whose actor role is `lgu_staff`, `super_admin` or whose target is in that jurisdiction are included, so a staff member can **see** Super Admin actions that touched their municipality but cannot browse Super Admin's other activity.

Router: add `r.Get("/api/audit-logs", ...)` inside a `JWTAuth` + `RequireRole(lgu_staff, super_admin)` group in `router.go`. **No POST/PUT/DELETE exist.**

### 4.5 Config
- `AUDIT_STRICT` (default `false`) — D3.
- `AUDIT_RETENTION_DAYS` (default `0` = keep forever) — D6.
Both added to `config.go`, `.env.example`, and optionally `render.yaml`.

---

## 5. Frontend design (web)

### 5.1 Files

| File | Change |
|---|---|
| `web/src/api/audit.ts` (new) | `auditApi.list(params)`, following `admin.ts` style |
| `web/src/types/audit.ts` (new) | `AuditEntry`, `AuditQuery` |
| `web/src/pages/AuditTrailPage.tsx` (new) | one page used by both roles; Super Admin sees two extra filters |
| `web/src/components/Sidebar.tsx` | add `icons.audit` and an "Audit Trail" item: LGU staff group (after "Account Approvals", line ~263) → `/lgu/audit`; Super Admin group (after "Staff & Approvals", line ~240) → `/admin/audit`. Add both to `isItemActive` |
| `web/src/App.tsx` | two routes wrapped in `ProtectedRoute` + `AppLayout`, same pattern as `/lgu/approvals`; the page redirects non-privileged roles to `/dashboard` |
| `web/src/components/BreadcrumbTrail.tsx` | entries for `/lgu/audit` ("LGU Governance › Audit Trail") and `/admin/audit` ("Platform Governance › Audit Trail") |

### 5.2 Page
- **Filters bar:** action group (All, Accounts, Programs, Applications, Prices, Sign-ins), staff member (text search → `q`), outcome, date range. Super Admin also gets municipality and role filters.
- **Table:** time (local, relative on hover), actor (avatar, name, role badge), action (human label, e.g. "Suspended account"), target, outcome badge (success = green, denied = amber, failed = red).
- **Detail drawer** (click a row): full before → after, note, IP, user agent, request ID, jurisdiction.
- **Pagination:** "Load more" button using `nextCursor` (no page numbers).
- **States:** skeleton rows while loading (existing `Skeleton`), empty state ("No activity matches these filters"), error toast (existing `useToast`).
- **Responsive:** table collapses to cards under 640 px; drawer becomes a bottom sheet. Accessible: table semantics, focus trap and Esc in the drawer, status not conveyed by color alone (badge text).

---

## 6. Prerequisite fixes (same change)

1. **`AdminService.changeStatus` jurisdiction.** Currently compares **region** only; `ListUsers` uses **municipality**. Extract one `jurisdictionMatches(requester, target)` (and the filter builder used by `ListUsers`) so both use the same rule. Out-of-jurisdiction attempts are logged as `denied`.
2. **`ProgramService.UpdateProgramStatus`** has no jurisdiction or ownership check. Staff may only change programs in their own municipality; Super Admin may change any. Needs the actor ID (handler already has it from the context).

Both get regression tests (section 7).

---

## 7. Testing plan

**Go unit/integration tests** (use the in-process mongod approach from the QA run, or a fake repository interface where possible):
1. `audit_service`: `Log` truncates note/UA, fills timestamp and meta; strict mode returns the error, non-strict swallows it.
2. `List` visibility: staff in town A never receive town B entries, even with `municipality=B` in the query; Super Admin receives all; staff cannot see Super Admin entries outside their jurisdiction.
3. Cursor pagination returns each entry exactly once across pages, newest first.
4. Each instrumented action produces exactly **one** entry with the right action, actor, target, jurisdiction and `changes` (approve, reject, suspend, unsuspend, program create/status, application review, price record).
5. Denied path: out-of-jurisdiction suspend returns an error **and** logs `outcome: denied`.
6. Auth events only for privileged roles; failed login for an unknown email logs nothing.
7. Router: `GET /api/audit-logs` → 401 without a token, 403 for farmer/buyer/supplier; no write method is routable (`POST/PUT/DELETE` → 404/405).
8. Regression for section 6 fixes (staff cannot suspend a user in another municipality; staff cannot close another town's program).

**Smoke script** (`backend/scripts/smoke.sh`): add `audit-logs no token → 401`.

**Web:** `tsc -b` and `oxlint` stay clean.

**Manual QA matrix** (web, each role): LGU staff A suspends a user → entry appears for staff A and a colleague in the same town, not for staff B; Super Admin sees it with municipality filter; farmer gets no sidebar item and `/lgu/audit` redirects; deep-link reload of `/lgu/audit` works; mobile width layout.

---

## 8. Work breakdown (ordered, each step leaves the build green)

| # | Task | Output | Est. |
|---|---|---|---|
| 1 | Model, repository, service, config flags, `AuditMeta` middleware; wire in `main.go` and `router.go` | compiles, no behavior change | 0.5 d |
| 2 | Section 6 fixes + their tests | gaps closed | 0.5 d |
| 3 | Instrument all events (section 4.3) + tests 1, 4, 5, 6 | events recorded | 0.75 d |
| 4 | Read API, visibility filter, pagination + tests 2, 3, 7 | `GET /api/audit-logs` | 0.5 d |
| 5 | Web: types, API client, page, drawer, sidebar, routes, breadcrumbs | UI | 1 d |
| 6 | Smoke script, docs (`CLAUDE.md`/skill/README env vars), QA matrix pass | release-ready | 0.5 d |
| **Total** | | | **~3.75 days** |

**Commit plan:** (a) backend core, (b) jurisdiction fixes, (c) instrumentation, (d) read API, (e) web UI, (f) docs/smoke. Each is independently revertable. Steps 1-4 can ship before the UI.

---

## 9. Rollout

- **Migration:** none. The collection and indexes are created on first start. The trail starts empty at deploy time.
- **Render:** no new required variables. Optional `AUDIT_STRICT`, `AUDIT_RETENTION_DAYS`.
- **Order:** deploy backend first (the web page just 404s harmlessly before it), then the frontend.
- **Rollback:** revert the web commit to hide the page; the backend keeps recording. The collection is never dropped.

## 10. Risks and limits

- **Not tamper-proof against database access.** Anyone with Mongo credentials can edit entries. Real protection needs a separate insert-only DB user (not available on Atlas free) or shipping entries to an external store.
- **Single Super Admin = weak independence.** Optional mitigation: mirror each entry to the server log (Render keeps it separately). It is one extra `log.Printf` in `Log`; I would include it.
- **IP accuracy:** relies on `RealIP`, which trusts `X-Forwarded-For`; correct behind Render's proxy, spoofable if the API is ever exposed directly.
- **Size:** about 0.5 KB per entry; Atlas free (512 MB) holds hundreds of thousands. Set a retention policy before large-scale use.
- **Privacy:** entries contain citizens' names. Access is limited to the two roles above, and the jurisdiction filter is covered by tests.
- **Noticed, unrelated:** `web/src/api/admin.ts` has `deleteUser` calling `DELETE /api/admin/users/{id}`, which does not exist in the router. Not touched by this plan.

## 11. Definition of done

- Every event in 4.3 produces exactly one correct entry (test-verified).
- LGU staff cannot read another municipality's entries by any query (test-verified); farmer/buyer/supplier get 403.
- No endpoint or repository method can modify or delete an entry.
- The page works for both roles on desktop and phone width; `tsc`, `oxlint`, `go vet`, `go test` clean; smoke script passes.
- Docs and env example updated.

## 12. What I need from you

Reply **"approved"** to use the defaults in section 2, or tell me which of D1-D8 to change. Then I start at step 1 of section 8.

---

## 13. Implementation notes (deviations from the plan above)

- **D3 / `AUDIT_STRICT` dropped.** The log is written *after* the action commits, so a "strict" mode that returned an error would tell the client an action failed when it had already happened. Failed writes are logged loudly (`❌ AUDIT WRITE FAILED ...`) and the action succeeds. A true fail-closed mode would need to write the entry before the mutation; not built.
- **Visibility rule simplified (section 4.4):** staff see entries whose stored jurisdiction matches theirs (region always; province and municipality when their profile has them; no region = nothing). The "actor role" clause was removed. Super Admin logins carry the admin's own jurisdiction, so they never appear to staff.
- **Jurisdiction per event:** user, program and application events use the target's/program's jurisdiction; price and auth events use the actor's.
- **Section 6 fixes:** `changeStatus` now also enforces province/municipality (via `inJurisdiction`, new error prefix `unauthorized to` so it maps to 403). `UpdateProgramStatus` takes the actor ID, enforces jurisdiction for staff, and now rejects status values other than open/closed.
- **Found, not fixed (outside D7):** `ReviewApplication` and `CreatePriceRecord` have no jurisdiction check (any LGU staff can review any application or record prices for any region). The audit trail records them but does not prevent them. `deleteUser` in `web/src/api/admin.ts` still calls a route that does not exist.
- **Tests:** Mongo-backed Go tests (`TEST_MONGO_URI`), router RBAC test, middleware test; CI runs a `mongo` service container.
- **Application reviews are filed under the applicant's jurisdiction** (not the program's), because Super Admin-created region-wide programs have no municipality and would otherwise be invisible to the staff who reviewed them. Covered by a test.
- **Denied attempts** are filed under the *target's* jurisdiction, so a staff member's cross-town attempt is visible to that town's staff and to Super Admin, not to the person who tried.
- **Behavior changes:** LGU staff can no longer open/close programs outside their municipality (including region-wide ones); `program.status` rejects values other than `open`/`closed`. The web app has no caller for that endpoint, so no UI breaks.
- **Not verified in a browser:** the page type-checks, builds and follows the existing dark-theme variables, but has not been viewed. CI has not been run.
