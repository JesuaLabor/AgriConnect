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

## Phase 1: after (same dataset and scenario: 20,020 users, `browse.js`, 20 virtual users, 4m30s, API `nice`d)

| Measure | Before | After |
|---|---|---|
| p95 / avg / max | 213 ms / 45 ms / 1.01 s | **7.7 ms / 5.1 ms / 219 ms** |
| Data received by k6 (on the wire, gzip) | 2.2 GB | **409 MB** |
| Requests / failures | 2,285 / 0 % | 2,335 / 0 % |

| Route (451 to 461 calls each) | Avg time before | after | One answer before | after (plain / gzip) |
|---|---|---|---|---|
| `GET /api/community/posts?limit=20` | 197 ms | **2.5 ms** | 3.9 MB (all 10,000 posts) | 7.9 KB / **1.0 KB** |
| `GET /api/market-prices/?cropName=Tomato` | 8 ms | 6.7 ms | 860 KB | 860 KB / **34 KB** (1,800 rows, under the 2,000 cap) |
| `GET /api/produce/listings?limit=20` | 0.7 ms | 0.2 ms | 8.6 KB | 8.6 KB / 1.2 KB |
| `GET /api/supply/products?limit=20` | 0.7 ms | 0.2 ms | 7.6 KB | 7.6 KB / 1.2 KB |
| `GET /api/programs` | 1 ms | 0.7 ms | 3 B | 3 B |

What each step did:
- **1.1** removed the 3.9 MB feed answer (the 197 ms was mostly decoding and sending 10,000 posts).
- **1.2** (explain on the same data, before then after): the **bell and the unread count every client polls were a collection scan over 463,527 notifications (165 to 194 ms each)**; there was no index on `notifications` at all. Now `{user_id, created_at}` and `{user_id, is_read}`. The feed, produce listings and supply products scanned 10,000 to 40,000 documents (or all posts, sorted in memory) to return 20; now each reads 20 index keys. The k6 scenario does not poll notifications, so this is not in the table above: it is the biggest win for the 1,000-user pilot and is pinned by `TestHotQueriesUseAnIndex` (20 queries).
- **1.3** MongoDB client: pool, idle time, selection and connect timeouts, majority write concern (no effect on a laptop; it matters on Atlas).
- **1.4** gzip (25 times smaller prices, 8 times smaller lists) and ETag/304 on the public GETs (a browser repeat costs a hash, no body).
- **1.5** jittered, backed-off polling that pauses in hidden tabs; lazy routes (the main web chunk is 447 KB, was one chunk above 500 KB; every page now loads its own code the first time); 2 MB login picture to 230 KB.

Still true: this is one laptop and 20 users; the point is the shape (what grew with the data is gone), not capacity. Not measured: `polling.js` (Phase 2's baseline), 100,000 users, the browser (Lighthouse).

Remaining query plans that sort in memory (small, bounded by one person or one conversation): price history by crop-name text (case-insensitive regex), chat messages of a conversation, a person's conversations, sessions, a municipality's users by role.

## Phase 3: more than one API copy (built; verified locally with two copies)

- Redis (optional, `REDIS_URL`) carries live events, session and account cache invalidation, the rate-limit counter and the push burst guard between copies; every one of them has a slower fallback if Redis is down (see CLAUDE.md). Start-up work takes a MongoDB lock so copies take turns. SIGTERM drains (`/readyz` 503, streams closed, requests finished) instead of cutting requests. `E2E_COPIES=2 npm test` runs the suite against two copies behind a round-robin proxy.
- Proven by tests: events delivered once on each copy and only to the right person; a revocation on one copy refused by the other within 2 s (without Redis the e2e setup itself breaks on a stale cache); one rate limit across copies; the lock never lets two copies run the start-up work at once; a real SIGTERM was checked by hand (readyz 503 while draining, healthz 200, clean exit), not by an automated test.
- Not proven: behavior of a managed Redis (tested with a local Redis 7 and an in-process fake), failover of Redis, a copy killed mid-request, more than two copies, the Render deployment. The AI limiter, the per-person stream limit and the metrics are still per copy. A first two-copy run showed the in-process list and price caches going stale across copies (a posted price missing on the next request), which is why `Clear()` is now broadcast.

## Phase 2: one event stream instead of polling (built; not yet measured under load)

- `GET /api/events` (server-sent events), fed by the one existing hook every notification already passes through (chat messages, order and payment changes, price alerts). Per person: 3 streams at most, session re-checked every 10 s, 25 s heartbeat, 1 h lifetime. Web and phone open it while signed in, fetch what changed when told, and keep their polls only as a slow safety net (8 times slower while the stream is up). Tested: the hub (isolation, cap, never blocks), the handler (only your events, kind only and never text, 429 on the fourth, ends on a revoked session and frees its slot, heartbeat, resync of a slow reader), the real stack (`38-event-stream`) and a phone (`m18-live-events`, with a mutation check: without the subscription it fails).
- Not measured yet: the request mix at 5,000 virtual users (the Phase 2 exit). `loadtest/polling.js` still polls, so it needs a stream-holding variant, and the hub is per process, so Phase 3's Redis fan-out must come before running more than one API copy.

## Phase 1.1: mandatory limits (done on the server and the two feeds)

- Community feed: paged in the database query (default newest 100, apps ask for 20 and show "Show older posts"). Blocked people and the Following filter are `$nin`/`$in` on the author, so a page is never short because of them (test `TestFeedPaging`, with a mutation check).
- Price history: newest 2,000 records at most (was every match: 860 KB for one crop); analytics asks for 6 instead of reading the whole history.
- Marketplace listings, supply products, produce transactions, supply orders: ceiling of 1,000 when no limit is sent (not 100: the web screens read these lists whole and filter on the client, and the cart refresh checks items against the list, so a low default would silently hide items; lower it when those screens page).
- Comments: 500 per post. Chat pages: 100.
- `internal/archtest` now fails a repository `Find` with no limit unless it says `// unbounded: <reason>`. It found `FindUsers` on its first run, which the manual scan above had missed.

### Still unbounded on purpose (each has its reason in the code; these are the next paging jobs)

| Where | Why it is left | Needed |
|---|---|---|
| `UserRepository.FindUsers` (the staff list in `user_service`, farmer analytics; about 15 other callers match a handful) | The staff screens show a whole municipality | Paging in those screens. (The admin user list, `GET /api/admin/users`, is now a page: `limit`, `before`, newest first, a ceiling of 1,000 without a limit; both web approvals screens now send `limit=100` and a "Load more" button passes `before`; the home dashboard counts still read without a limit.) |
| `ProgramRepository.ListPrograms` | Public list of every municipality's programs; AgriBot tools filter by tenant after the read | Paging plus a tenant filter |
| `ListApplicationsByProgram` | Resolved: a page (`limit` max 100, `before`, newest first, index `program_id, submitted_at, _id`; no limit = newest 1,000). The review screen loads 50 and has "Load older applications"; program cards count the newest 100 ("100+"). | None |
| `FinancialRepository.ListEntries` | The summary sums the whole ledger; a cap gives wrong totals | An aggregation |
| `ListPostsByAuthor` ("my posts") | One person's posts | Paging |
| `FarmRepository.Funnel` (platform overview, every refresh, cached 60 s) | Groups all farms and all `program_applications` per tenant; applications use the covered index `tenant_id, farm_id`, farms the `tenant_id, status` one | Per-tenant counters if either grows into the millions |

Not touched: the web screens still call `listListings()`/`listProducts()` without a limit (see ceiling above).

