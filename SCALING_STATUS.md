# Scaling status

Record of measured numbers for `SCALING_PLAN.md`. Honest scope: a small, local, `nice`d run (one laptop, API, MongoDB in Docker tmpfs and k6 all on the same machine). These numbers show *shapes* (which route is heavy), not capacity. Real numbers come from the production-sized staging environment.

## Phase 0: baseline (2026-11-11, before any Phase 1 change)

Data: `go run ./cmd/loadseed -users 20000 -tenants 20` (20,020 users, 18,000 prices, 35,091 listings, 40,380 supply products, 24,881 supply orders, 205,924 chat messages, 463,527 notifications, 10,000 posts). `loadtest/browse.js`, up to 20 virtual users, 4m30s, 30 signed-in members.

| Measure | Result |
|---|---|
| Requests / failures | 2,285 / 0.00 % |
| p95 / avg / max | 213 ms / 45 ms / 1.01 s (threshold 300 ms met) |
| Data received | 2.2 GB (about 1 MB per request) |

Per route (server side, `/api/internal/metrics`), 451 calls each:

| Route | Avg time | Size of one answer |
|---|---|---|
| `GET /api/community/posts?limit=20` | 197 ms | **3.9 MB: returns all 10,000 posts, `limit` is ignored** |
| `GET /api/market-prices/?cropName=Tomato` | 8 ms | **860 KB: every matching record, no limit** |
| `GET /api/produce/listings?limit=20` | 0.7 ms | 8.6 KB |
| `GET /api/supply/products?limit=20` | 0.7 ms | 7.6 KB |
| `GET /api/programs` | 1 ms | 3 B (no programs seeded) |

Reading: p95 passes only because the load is tiny. The two unbounded routes cost 99 % of the bytes and nearly all the server time; they grow with the data, so they are the first Phase 1.1 targets.

Not yet measured: `polling.js` baseline (kept for Phase 2), the 100,000-user dataset, per-query `explain` (Phase 1.2).

## Inventory: repository lists with no limit (first pass, to be confirmed in Phase 1.1)

Found by scanning every `.Find(` in `backend/internal/repository`; a list is marked unbounded when its method has no limit at all.

| Grows with users or activity (fix first) | Small or admin-only (cap or mark `Unbounded`) |
|---|---|
| `community.ListPosts`, `ListCommentsByPost`, `ListPostsByAuthor` | `crop.List`, `crop.FindByKeys` |
| `price.ListPriceHistory` | `plan.List`, `tenant.List` |
| `financial.ListEntries` | `program.ListPrograms`, `ListDrafts`, `ProgramsWithLists` |
| `program.ListApplicationsByProgram`, `ListApplicationsByFarmer` | `push.ForUser`, `push.Save` (max 5 devices a person) |
| `user.FindByIDs`, `social.others` | `audit.StreamChain`, `anonymize.deletePrivateFiles`, `ai.WithOtherKeyVersion` (background jobs) |

Methods with an optional limit (`ListListings`, `ListProducts`, `ListOrders`, `ListTransactions`, chat) return everything when a caller sends no limit; Phase 1.1 makes a default cap apply there too.
