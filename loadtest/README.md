# Load tests (k6)

1. Fill a load-test database: `MONGO_URI=... go run ./cmd/loadseed -users 100000 -drop` in `backend/` (prints the shared password; writes `loadtest/accounts.csv` (run it from `backend/`), which is gitignored).
2. Start the API on that database. Staging copy: `JWT_ACCESS_MINUTES=120` (the setup signs in a pool slowly because sign-in is limited to 20 a minute per address).
3. Run a script with Docker (k6 is not installed here):

```
docker run --rm -i --user "$(id -u)" --network host -v "$PWD/loadtest:/lt" -w /lt \
  -e BASE_URL=http://localhost:8080 -e LOAD_PASSWORD=<password> -e TOKEN_POOL=30 \
  grafana/k6 run browse.js
```

- `browse.js`: marketplace, prices, community and programs reads (ramping virtual users; override with `STAGES`).
- `polling.js`: idle clients polling the bell, unread counts and conversations (`VUS`, `DURATION`). Keep it as the before/after for server-sent events.

- `streams.mjs` (Node, not k6, which has no streaming client): holds live-event streams open (`node streams.mjs [users] [perUser] [holdSeconds]`, needs `LOAD_PASSWORD` and `METRICS_TOKEN`) and prints the open-streams gauge, goroutines and heap before, during and after. Locally 12 streams cost about 24 goroutines and 5 MB. The Phase 2 exit (polling requests gone from the mix at 5,000 users) still needs a staging run of `polling.js` next to it.

Thresholds: under 1 % failures, p95 under 300 ms. Watch `GET /api/internal/metrics` (Bearer `METRICS_TOKEN`) during a run. Record results in `SCALING_STATUS.md`.
Run small and `nice`d on a laptop; the real numbers come from the production-sized staging environment.
