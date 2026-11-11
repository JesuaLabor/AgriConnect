import { expect, test } from '../helpers/fixtures';
import { ONE_COPY as API } from '../helpers/api'; // the numbers are per API copy, so ask one copy both times

// The metrics route: off without the token, and the numbers carry route patterns only (no ids, no addresses).
const TOKEN = 'e2e-metrics-token-e2e-metrics-token-12';

test('metrics need the bearer token and show route patterns, never real addresses', async () => {
  expect((await fetch(`${API}/api/internal/metrics`)).status).toBe(401);
  expect((await fetch(`${API}/api/internal/metrics`, { headers: { Authorization: 'Bearer wrong' } })).status).toBe(401);

  await fetch(`${API}/api/produce/listings/000000000000000000000000?secret=ONE-TIME-TOKEN`);
  const res = await fetch(`${API}/api/internal/metrics`, { headers: { Authorization: `Bearer ${TOKEN}` } });
  expect(res.status).toBe(200);
  expect(res.headers.get('cache-control')).toBe('no-store');
  const text = await res.text();
  expect(text).toContain('agriconnect_http_request_duration_seconds_bucket');
  expect(text).toContain('route="/api/produce/listings/{id}"');
  expect(text).not.toContain('000000000000000000000000');
  expect(text).not.toContain('ONE-TIME-TOKEN');
  expect(text).toMatch(/agriconnect_go_goroutines \d+/);
});
