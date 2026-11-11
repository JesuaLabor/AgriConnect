// Holds live-event streams open (GET /api/events) and reports what the API did, for the Phase 2 exit of SCALING_PLAN.md: with streams
// up, the polling requests should no longer dominate the request mix. k6 has no streaming client, so this is a small Node script.
//
//   LOAD_PASSWORD=<password loadseed printed> METRICS_TOKEN=<token> node streams.mjs [users=20] [perUser=3] [holdSeconds=60]
//   BASE_URL (default http://localhost:8080), run from loadtest/ after backend/cmd/loadseed has written accounts.csv.
//
// Sign-in is limited to 20 a minute per address, so users are signed in slowly (one every 3.2 s) and each holds `perUser` streams (the
// per-person cap is 3 on an API copy). The report reads /api/internal/metrics before, during and after.
import { readFileSync } from 'node:fs';

const BASE = process.env.BASE_URL || 'http://localhost:8080';
const PASSWORD = process.env.LOAD_PASSWORD;
const METRICS = process.env.METRICS_TOKEN;
const [users = 20, perUser = 3, hold = 60] = process.argv.slice(2).map(Number);
if (!PASSWORD) throw new Error('set LOAD_PASSWORD to the password loadseed printed');
if (perUser > 3) throw new Error('an API copy allows at most 3 streams per person');

const accounts = readFileSync(new URL('./accounts.csv', import.meta.url), 'utf8').trim().split('\n').slice(1).map((l) => l.split(',')[0]);

async function gauges() {
  if (!METRICS) return null;
  const res = await fetch(`${BASE}/api/internal/metrics`, { headers: { Authorization: `Bearer ${METRICS}` } });
  const text = await res.text();
  const pick = (name) => Number((new RegExp(`^${name} ([0-9.e+-]+)$`, 'm').exec(text) ?? [])[1]);
  return { streams: pick('agriconnect_event_streams'), goroutines: pick('agriconnect_go_goroutines'), heapMB: Math.round(pick('agriconnect_go_heap_alloc_bytes') / 1e6) };
}

const ctrl = new AbortController();
let ready = 0, ended = 0, events = 0, refused = 0;

async function hold1(token) {
  try {
    const res = await fetch(`${BASE}/api/events`, { headers: { Authorization: `Bearer ${token}`, Accept: 'text/event-stream' }, signal: ctrl.signal });
    if (res.status === 429) { refused++; return; }
    if (!res.ok) { ended++; return; }
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    for (;;) {
      const { value, done } = await reader.read();
      if (done) { ended++; return; }
      const chunk = decoder.decode(value, { stream: true });
      if (chunk.includes('event: ready')) ready++;
      events += (chunk.match(/^event: /gm) ?? []).length;
    }
  } catch { /* aborted at the end of the run */ }
}

console.log('before:', await gauges());
for (let i = 0; i < users; i++) {
  const email = accounts[i % accounts.length];
  const res = await fetch(`${BASE}/api/auth/login`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ email, password: PASSWORD }) });
  if (!res.ok) { console.log(`sign-in ${i} failed: ${res.status}`); continue; }
  const { token } = await res.json();
  for (let s = 0; s < perUser; s++) void hold1(token);
  await new Promise((r) => setTimeout(r, 3200));
}
console.log(`${users * perUser} streams requested; holding ${hold} s`);
await new Promise((r) => setTimeout(r, hold * 1000));
console.log('during:', await gauges());
console.log(`ready ${ready}, ended early ${ended}, refused ${refused}, events seen ${events}`);
ctrl.abort();
await new Promise((r) => setTimeout(r, 1500));
console.log('after:', await gauges());
process.exit(ended > 0 || refused > 0 ? 1 : 0);
