# Plan: running AgriConnect for 100,000+ registered users (web and phone app)

Status: a plan for review. Nothing here is built. **Nothing about capacity has been measured yet**: every claim below about where the system will hurt is a reading of the code, to be confirmed by Phase 0.

## 0. What "100,000 users" means here
- Registered users are not concurrent users. Planning assumption: 10% active per day, 5,000 to 10,000 online at the peak (a morning spike, a price announcement), 100 to 500 municipalities. **These numbers are the first thing to confirm** (decision 1 at the end).
- Targets (to confirm): API p95 under 300 ms and p99 under 1 s for ordinary reads, under 0.5% errors, sign-in under 1 s p95, no data loss, and a single instance or a single database node failing must not take the service down.

## 1. What the code does today that limits scale (found by reading, not by testing)

| # | Finding | Where | Why it matters at 100k |
|---|---|---|---|
| 1 | **Clients poll.** Phone: chat every 10 s, conversations every 15 s, notification bell every 15 s, unread count every 30 s. Web: bell, chat context, floating chat, messages page, produce and supply order pages each run an interval. | `mobile/src/screens/ChatScreen.tsx`, `ConversationsScreen.tsx`, `components/BottomTabBar.tsx`, `NotificationBell.tsx`; `web/src/components/NotificationBell.tsx`, `contexts/ChatContext.tsx`, `pages/MessagesPage.tsx`, `ProduceTransactionsPage.tsx`, `SupplyOrdersPage.tsx` | 10,000 online with 3 pollers each at about 15 s is about 2,000 requests per second of "nothing new", each doing a database read |
| 2 | **State in the server's memory**: session cache (15 s), in-process rate-limit buckets, AI rate limiter, push burst map and queue, list cache | `middleware/ratelimit.go`, `middleware` JWT cache, `service/ai_service.go`, `service/push_service.go`, `internal/cache/cache.go` | A second API copy would disagree with the first: a revoked session stays valid for up to 15 s on the other copy, limits are per copy, pushes can be duplicated |
| 3 | **Every rate-limited request writes to MongoDB** (`rateStore.Fail`, an upsert per request) | `middleware/ratelimit.go` | A write per request on the busiest routes (sends, uploads, orders) puts load on the primary |
| 4 | **About 50 `Find` calls**, many without a limit | `backend/internal/repository/*.go` | A list that grows (a big tenant's users, notifications, listings) returns thousands of rows per request |
| 5 | **Default MongoDB client settings** (no pool sizes, no timeouts beyond the driver's) | `database/mongo.go` | Under load the pool and queueing are untuned |
| 6 | **Heavy work inside the request**: image decode and re-encode (up to 40 megapixels), virus scan of 60 MB videos (buffered in memory), tenant export zips, e-mail and alert sends | `internal/media`, `handler/upload_handler.go`, `service/*export*.go` | CPU and memory spikes block other requests on the same copy |
| 7 | **Startup work runs on every instance** (migrations, seat recount, seed) | `cmd/api/main.go` | Several copies starting together repeat it |
| 8 | **Free hosting plan** (sleeps, ephemeral disk), local `uploads/` | `render.yaml`, `UPLOAD_DIR` | Not usable for production at any size; uploaded pictures are lost on deploy |
| 9 | **One audit hash-chain per tenant** (read end, write `seq+1`, retry on conflict) | `repository/audit_repository.go` | A very busy tenant serialises its own audit writes |
| 10 | **Large web bundle** (the build warns about chunks over 500 kB), unpaged lists on the phone | `web`, `mobile/src/screens/*` | Slow first load on mobile data; large responses |

## 2. Principles
1. **Measure, then fix the first real bottleneck.** No optimisation without a number before and after.
2. **Stateless API.** Any copy can serve any request; shared state lives in Redis or MongoDB.
3. **Do less work per request and fewer requests.** Cache, page, and push instead of poll.
4. **Slow work leaves the request path** (queue and worker), with retries and idempotency.
5. **Every change keeps today's security rules** (tenant isolation, audit, private pictures, generic push text). Each phase re-runs the full Go and browser suites.
6. **Small, reversible steps** behind feature flags; each phase is its own commit.

## 3. Phases

### Phase 0: baseline and guardrails (1 to 2 weeks)
Goal: numbers before any change.
- **0.1 Targets** written into this file once you confirm them.
- **0.2 Load-data generator** `backend/cmd/loadseed` (new): fills a staging database directly (not through the public API, which is rate limited) with realistic volumes: 100 to 500 tenants, 100,000 users, 200,000 listings, 300,000 orders, 2 million chat messages, 5 million notifications, 50,000 community posts. Refuses any database that is not marked as a load-test one (same spirit as the demo seed's guards).
- **0.3 Load scenarios** `loadtest/` (new, k6): sign-in and refresh; marketplace browse and search with filters; listing detail; place an order and the quote and pay steps; chat send and poll; community feed and posting; price list and alerts; AgriBot message (against the fake provider); upload a picture. Each with a realistic user mix and think time.
- **0.4 Observability** added to the API: request metrics (rate, errors, latency by route pattern) on a protected `/metrics`, Go profiling on a protected port, slow-query logging (MongoDB profiler at 100 ms), request id already exists.
- **0.5 Environment:** a staging copy of production (same Atlas tier family, same API size), never the developer's laptop.
- **0.6 Baseline report** `SCALING_STATUS.md`: results per scenario at 100, 1,000 and 5,000 virtual users, with the top three bottlenecks named.
- **Exit:** a reproducible command runs the baseline; the report exists.

### Phase 1: quick wins in the existing design (1 to 2 weeks)
- **1.1 Mandatory limits.** A `repository.MaxPage` cap applied inside `repository.Page` and every list method that has no limit; an architecture test (like `archtest`) fails a new unbounded `Find` on a growing collection. Paging added where the apps currently load whole lists.
- **1.2 Index review.** For the top 25 queries (from Phase 0), run `explain`, add missing indexes, drop unused ones. A Go test asserts the plan is an index scan (not a collection scan) for each pinned query.
- **1.3 MongoDB client.** Set pool size, `maxIdleTime`, timeouts, retryable reads and writes, write concern majority for money and audit, read preference `secondaryPreferred` only for public, staleness-tolerant lists.
- **1.4 HTTP.** gzip for JSON, `ETag` and `Cache-Control` on public GETs (programs, prices, crops, locations, guides, listings), always `private, no-store` on anything that depends on the person (the optional-auth feeds are personal, so they stay private).
- **1.5 Clients.** Random jitter on refresh and poll timers, exponential backoff on errors, stop polling while hidden (the phone does; add to web), lazy routes and code splitting for the web (41 pages), image `loading="lazy"`, `srcset` and thumbnail URLs from the image host.
- **Exit:** the Phase 0 scenarios rerun; each change shows its before and after; no suite regression.

### Phase 2: replace polling with one event stream (2 to 3 weeks)
- **2.1 Server:** `GET /api/events` (server-sent events, authenticated by the same bearer token via `fetch` streaming as AgriBot already does, because `EventSource` cannot send a header). One connection per client; events: `unread` (chat, notifications), `chat.message`, `order.changed`, `payment.changed`, `notification`. Heartbeat every 25 s, per-person cap of 3 connections, write deadline extended with `http.NewResponseController` (as the AI chat does), the stream ends within seconds of a revoked session (already true for AI chat; reuse).
- **2.2 Fan-out across instances:** Redis pub/sub (decision 2) so an event published on any copy reaches the copy holding the person's stream. Alternative: MongoDB change streams (no new infrastructure, needs the replica set Atlas already is; heavier per copy).
- **2.3 Source of events:** the existing `NotificationRepository.SetOnCreated` hook (already feeds push) plus the chat service, order services; payload carries ids and counts only, never message text (the client then fetches what it needs).
- **2.4 Clients:** web (`ChatContext`, bell, orders, messages) and phone (`usePolling` call sites) subscribe; on a dropped stream fall back to a slow poll (60 s with jitter) and reconnect with backoff.
- **2.5 Tests:** Go tests for the hub (cap, heartbeat, revocation, no cross-person events); e2e: a message appears without a poll and the unread count updates; two API instances (Phase 3 harness) deliver across copies.
- **Exit:** at 5,000 virtual users the polling requests are gone from the request mix; p95 unchanged or better.

### Phase 3: stateless and multi-instance (2 to 3 weeks)
- **3.1 Redis** (managed) for: the session-validity cache and its invalidation channel (revoking on one copy clears the others within a second), the broad rate limiter (token bucket, replaces the per-request MongoDB write; MongoDB `login_attempts` stays only for sign-in lockouts), the AI limiter, the push burst map, the list cache (`internal/cache`).
- **3.2 Failure rules decided once:** Redis down means sign-in lockouts still work (MongoDB), rate limits fall back to a per-copy limit (fail open, logged and alerted), the session cache falls back to reading MongoDB (slower, correct).
- **3.3 Startup lock.** One-time startup work (migrations, seat recount, `Migrate*`) takes a `startup_lock` document so only one copy runs it.
- **3.4 Graceful shutdown and probes:** readiness (`/readyz` checks MongoDB and Redis), liveness stays `/healthz`, drain streams and requests on SIGTERM.
- **3.5 Two-copy test harness:** a compose file with two API copies behind a proxy and the e2e suite pointed at it; plus targeted tests: revoke a session on copy A and see it rejected on copy B within 2 s; a rate limit counted across copies; one push for one event.
- **Exit:** the full e2e suite passes against two copies; killing one copy mid-test loses no data.

### Phase 4: slow work off the request path (2 weeks)
- **4.1 Worker** `cmd/worker` (same module and services) consuming a Redis stream or a MongoDB-backed job collection, with retries, backoff, a dead-letter list and idempotency keys.
- **4.2 Moved to the worker:** price-alert evaluation (`OnPricesRecorded`), e-mail sends, security alerts, push sends (the push queue becomes a job), tenant and personal export zips (the person gets a download link), audit export.
- **4.3 Media:** uploads go directly to object storage with a signed upload URL (Cloudinary or R2, decision 3); the worker re-encodes pictures (`media.Clean`) and scans videos and PDFs from storage, then marks the file ready. Thumbnails generated once. Videos served through the CDN. The local `uploads/` folder is retired.
- **4.4 Guarantees kept:** pictures still decoded and re-encoded, videos and lists still scanned and fail closed (a file is not visible until its scan passes), private payment pictures stay sealed.
- **Exit:** p95 of the order and upload routes drops; a worker crash mid-job retries safely (test).

### Phase 5: data layer at scale (2 to 3 weeks)
- **5.1 Atlas sizing** from Phase 0/1 numbers (start at M30 class, same region as the API, Singapore), connection limits, alerts on opcounters, replication lag, cache eviction, connections.
- **5.2 Per-collection checklist:** `users` (email, phone, tenant, status), `produce_listings` and `supply_products` (status, created, farmer), `produce_transactions` and `supply_orders` (buyer, seller, status, created), `chat_messages` (conversation, created), `notifications` (user, created, TTL), `sessions` and `login_attempts` (TTL), `community_posts` (category, created), `audit_logs`.
- **5.3 Retention and size:** chat 2 years and notifications 90 days already exist; add a size alert and an archive plan for orders and audit beyond retention.
- **5.4 Hot spots:** the per-tenant audit chain (batch or shorten the critical section if the load test shows contention), the invoice counter (single document, fine), unique indexes under write bursts.
- **5.5 Sharding is out of scope** until a collection nears hundreds of millions of documents; the plan records the likely shard key (`tenant_id` or a hashed id) so it is not a surprise later.
- **Exit:** query plans pinned in tests; the 100k dataset runs the scenarios within target.

### Phase 6: edge, web and phone clients (2 weeks)
- **6.1 Cloudflare:** cache rules for the public GETs from 1.4, WAF managed rules, rate limiting on `/api/auth/*`, Turnstile on sign-up, sign-in and password reset.
- **6.2 Web:** route-level code splitting, image sizes, fewer inline styles shipped on first paint, a performance budget checked in CI (bundle size per route).
- **6.3 Phone (Expo app):** built paged from the start (lists load 20 at a time), the event stream instead of polling, SQLite caches with size limits, request coalescing. This lands in the Expo plan's screens (`EXPO_APP_PLAN.md`), not as a separate rewrite.
- **Exit:** first load and list scrolling meet a mobile-data budget (to set in Phase 0).

### Phase 7: operations (continuous, starts in Phase 0)
- Dashboards: request rate, errors and latency per route, MongoDB and Redis health, queue depth, open streams. Alerts on SLO burn, queue growth, replication lag, error spikes.
- Runbooks added to `INCIDENT_RESPONSE.md`: a copy dies, Redis down, MongoDB failover, a slow-query storm, a worker backlog.
- Backups at size: re-run `RESTORE_TEST.md` on the large dataset; write RPO and RTO.
- Autoscaling policy for API copies (on CPU and in-flight requests), a cost table kept in `SCALING_STATUS.md`.

### Phase 8: prove it (2 weeks)
- Staged load tests at 1,000, 10,000, 50,000 and 100,000 registered users with the matching concurrency; a 4-hour soak; spike tests (a morning sign-in storm, a price-alert fan-out to many followers, a big tenant import); failure tests (kill a copy, stop Redis, MongoDB failover).
- **Go / no-go:** all targets met at the stage, no data loss in the failure tests, the full Go and browser suites green against two copies. Results written to `SCALING_STATUS.md`; a stage that fails stays at the previous user limit.

## 4. Order, size and dependencies

| Phase | Depends on | Rough effort (one developer with me) |
|---|---|---|
| 0 Baseline | none | 1 to 2 weeks |
| 1 Quick wins | 0 | 1 to 2 weeks |
| 2 Event stream | 0, partly 3 (Redis) | 2 to 3 weeks |
| 3 Stateless | 0 | 2 to 3 weeks |
| 4 Worker and media | 3 | 2 weeks |
| 5 Data layer | 0, 1 | 2 to 3 weeks |
| 6 Edge and clients | 1, 2 | 2 weeks |
| 8 Prove it | all above | 2 weeks |
Total about 14 to 20 weeks if done in sequence; phases 1, 5 and the Expo screens can overlap. Staged go-live: pilot (1,000 users) after Phase 1, 10,000 after Phases 2 and 3, 100,000 after Phase 8.

## 5. Rough monthly cost (order of magnitude only; check current prices)
Managed MongoDB M30 or larger: a few hundred dollars. API copies (two or more, always on): tens to a couple of hundred. Redis: tens. Cloudflare Pro: about 20. Object storage and CDN: grows with media (videos dominate). Cloudinary or R2: by usage. Staging environment: about the same as production while it runs; can be turned off between tests.

## 6. Risks
- **A phase finds the real bottleneck elsewhere.** That is why Phase 0 comes first and the order can change.
- **Realtime adds long-lived connections** (memory, load-balancer idle timeouts): covered by caps, heartbeats and the fallback poll.
- **Caching personal data by mistake.** Only anonymous, public GETs are cacheable; a test asserts personal routes send `no-store`.
- **Redis becomes a new single point of failure:** failure rules in 3.2 and a managed, replicated Redis.
- **Direct-to-storage uploads change the upload security model:** the worker's re-encode and scan must finish before a file is visible; tests for that.
- **Cost.** Staging and managed services cost money from day one of the work.

## 7. Decisions (made by the owner)
1. **Targets:** yes: about 10,000 online at the peak (100,000 registered, 100 to 500 municipalities), API p95 under 300 ms.
2. **Redis:** yes, managed Redis for shared state (sessions cache and invalidation, the broad rate limiter, the AI limiter, push burst, list cache, event fan-out).
3. **Media:** Cloudinary (resizing and CDN built in).
4. **Hosting:** stay on Render with paid plans (several always-on API copies, a worker, managed Redis there too). Revisit if Phase 8 shows Render's limits.
5. **Realtime:** server-sent events.
6. **Staging:** a production-sized staging environment may be run for load tests, turned off between runs.
7. **Order:** start with Phases 0 and 1 and ship a pilot (about 1,000 users); Phases 2 and 3 follow.

## 8. What changes in the repository
New: `backend/cmd/loadseed`, `backend/cmd/worker`, `backend/internal/events` (hub), `backend/internal/redisx` (client and limiter), `loadtest/` (k6 scripts), a two-copy compose file for the e2e harness, `SCALING_STATUS.md`. Changed: `middleware/ratelimit.go`, the session cache in `middleware`, `service/push_service.go`, `service/ai_service.go`, `internal/cache`, `database/mongo.go`, `repository/*` (limits, indexes), `handler/upload_handler.go` (direct uploads), web and phone clients (event stream, paging, bundles). Docs: `CLAUDE.md` rules for the new pieces, `DATA_INVENTORY.md` for anything that stores personal data in Redis or queues (job payloads carry ids, not personal data), `SECURITY_STATUS.md` rows re-run after each phase.
