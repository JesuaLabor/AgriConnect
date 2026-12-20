#!/usr/bin/env node
// Checks a DEPLOYED API against the staging checklist (pilot/HOSTING_STAGING_PLAN.md, section 4) from the outside, over HTTP only.
//
//   node scripts/check-staging.mjs https://staging-api.example.com
//
// Optional environment (values are never printed):
//   STAGING_ORIGIN  an address listed in CORS_ORIGINS (for example https://staging-app.example.com): proves it is allowed
//   METRICS_TOKEN   the API's METRICS_TOKEN: proves the metrics route answers with it and holds no personal data
//   STAGING_TOKEN   a signed-in member's ACCESS token: proves the malware scanner works (sends the harmless EICAR test string as a video)
// Flags: --allow-http (local runs only; a real staging address must be https).
//
// Exit code 0 = every check passed or was skipped on purpose; 1 = at least one failed. What a script cannot see (a redeploy keeping pictures,
// the restore drill, the alert e-mail, the load test) stays in the manual checklist.
const args = process.argv.slice(2);
const allowHttp = args.includes('--allow-http');
const base = (args.find((a) => !a.startsWith('--')) ?? '').replace(/\/+$/, '');
if (!base) {
  console.error('usage: node scripts/check-staging.mjs <API address> [--allow-http]');
  process.exit(2);
}
const { STAGING_ORIGIN, METRICS_TOKEN, STAGING_TOKEN } = process.env;

const results = [];
const record = (status, name, detail = '') => {
  results.push(status);
  console.log(`${status.padEnd(5)} ${name}${detail ? `: ${detail}` : ''}`);
};
const pass = (n, d) => record('PASS', n, d);
const fail = (n, d) => record('FAIL', n, d);
const skip = (n, d) => record('SKIP', n, d);

async function call(path, init = {}) {
  try {
    const res = await fetch(base + path, { redirect: 'manual', signal: AbortSignal.timeout(20000), ...init });
    return { res, text: await res.text() };
  } catch (e) {
    return { err: e instanceof Error ? e.message : String(e) };
  }
}
async function check(name, fn) {
  try {
    await fn();
  } catch (e) {
    fail(name, e instanceof Error ? e.message : String(e));
  }
}
const need = (cond, message) => { if (!cond) throw new Error(message); };

// 1. Transport
await check('the address is https', async () => {
  const u = new URL(base);
  if (u.protocol === 'https:') return pass('the address is https');
  need(allowHttp, 'a staging address must be https (use --allow-http only for a local run)');
  skip('the address is https', 'plain http allowed for a local run');
});

// 2. Liveness and readiness
await check('GET /healthz answers "ok"', async () => {
  const r = await call('/healthz');
  need(!r.err, `no answer (${r.err})`);
  need(r.res.status === 200 && r.text.trim() === 'ok', `status ${r.res.status}, body ${JSON.stringify(r.text.slice(0, 40))}`);
  pass('GET /healthz answers "ok"');
});
await check('GET /readyz answers "ok" (the database is reachable)', async () => {
  const r = await call('/readyz');
  need(!r.err, `no answer (${r.err})`);
  need(r.res.status === 200 && r.text.trim() === 'ok', `status ${r.res.status}`);
  pass('GET /readyz answers "ok" (the database is reachable)');
});

// 3. Baseline headers on an API answer
await check('security headers and a request reference on API answers', async () => {
  const r = await call('/api/health');
  need(!r.err, `no answer (${r.err})`);
  const h = r.res.headers;
  const missing = [];
  if (h.get('x-content-type-options') !== 'nosniff') missing.push('X-Content-Type-Options');
  if (h.get('x-frame-options') !== 'DENY') missing.push('X-Frame-Options');
  if (!/max-age=\d{7,}/.test(h.get('strict-transport-security') ?? '')) missing.push('Strict-Transport-Security');
  if (!(h.get('content-security-policy') ?? '').includes("default-src 'none'")) missing.push('Content-Security-Policy');
  if (!(h.get('cache-control') ?? '').includes('no-store')) missing.push('Cache-Control: no-store');
  if (!h.get('x-request-id')) missing.push('X-Request-ID');
  need(missing.length === 0, `missing: ${missing.join(', ')}`);
  pass('security headers and a request reference on API answers');
});

// 4. CORS: a stranger's origin is not allowed; the real web address is
await check('CORS does not allow a stranger\'s origin', async () => {
  const r = await call('/api/health', { method: 'OPTIONS', headers: { Origin: 'https://evil.example', 'Access-Control-Request-Method': 'GET' } });
  need(!r.err, `no answer (${r.err})`);
  const allowed = r.res.headers.get('access-control-allow-origin');
  need(allowed !== '*' && allowed !== 'https://evil.example', `allows ${allowed}`);
  need(r.res.headers.get('access-control-allow-credentials') !== 'true', 'sends credentials permission to a stranger');
  pass('CORS does not allow a stranger\'s origin');
});
if (STAGING_ORIGIN) {
  await check('CORS allows STAGING_ORIGIN', async () => {
    const r = await call('/api/health', { method: 'OPTIONS', headers: { Origin: STAGING_ORIGIN, 'Access-Control-Request-Method': 'GET' } });
    need(!r.err, `no answer (${r.err})`);
    need(r.res.headers.get('access-control-allow-origin') === STAGING_ORIGIN, 'the web address is not in CORS_ORIGINS');
    pass('CORS allows STAGING_ORIGIN');
  });
} else skip('CORS allows STAGING_ORIGIN', 'STAGING_ORIGIN not set');

// 5. Closed doors
await check('a protected route refuses a request with no sign-in', async () => {
  const r = await call('/api/users/me');
  need(!r.err, `no answer (${r.err})`);
  need(r.res.status === 401, `status ${r.res.status}`);
  pass('a protected route refuses a request with no sign-in');
});
await check('the Platform Admin API is closed to a stranger', async () => {
  const r = await call('/api/platform/overview');
  need(!r.err, `no answer (${r.err})`);
  need([401, 403, 404].includes(r.res.status), `status ${r.res.status}`);
  pass('the Platform Admin API is closed to a stranger');
});
await check('the daily jobs route refuses an unsigned request', async () => {
  const r = await call('/api/internal/jobs/run', { method: 'POST' });
  need(!r.err, `no answer (${r.err})`);
  need([401, 403, 404, 429].includes(r.res.status), `status ${r.res.status}`);
  pass('the daily jobs route refuses an unsigned request');
});
await check('the uploads folder is not listed', async () => {
  const r = await call('/uploads/');
  need(!r.err, `no answer (${r.err})`);
  need(r.res.status === 404, `status ${r.res.status}`);
  pass('the uploads folder is not listed');
});
await check('the metrics route needs its token', async () => {
  const r = await call('/api/internal/metrics');
  need(!r.err, `no answer (${r.err})`);
  need([401, 403, 404].includes(r.res.status), `status ${r.res.status}`);
  pass('the metrics route needs its token');
});
if (METRICS_TOKEN) {
  await check('the metrics route answers to its token with numbers only', async () => {
    const r = await call('/api/internal/metrics', { headers: { Authorization: `Bearer ${METRICS_TOKEN}` } });
    need(!r.err, `no answer (${r.err})`);
    need(r.res.status === 200, `status ${r.res.status}`);
    need(r.text.includes('agriconnect_'), 'no agriconnect_ metrics in the answer');
    need(!/[\w.+-]+@[\w-]+\.[\w.]+/.test(r.text), 'the answer contains something that looks like an e-mail address');
    pass('the metrics route answers to its token with numbers only');
  });
} else skip('the metrics route answers to its token', 'METRICS_TOKEN not set');

// 6. Public data and caching
await check('public data is served with a shared-cache lifetime and an ETag', async () => {
  const r = await call('/api/programs');
  need(!r.err, `no answer (${r.err})`);
  need(r.res.status === 200, `status ${r.res.status}`);
  need((r.res.headers.get('cache-control') ?? '').includes('s-maxage'), 'no s-maxage on a public list');
  need(!!r.res.headers.get('etag'), 'no ETag');
  pass('public data is served with a shared-cache lifetime and an ETag');
});
await check('places (PSGC) are served', async () => {
  const r = await call('/api/locations/version');
  need(!r.err, `no answer (${r.err})`);
  need(r.res.status === 200, `status ${r.res.status}`);
  pass('places (PSGC) are served');
});

// 7. The malware scanner (needs a signed-in member's access token)
if (STAGING_TOKEN) {
  await check('the malware scanner refuses the EICAR test file', async () => {
    // The standard harmless antivirus test string, built from pieces so this file is not itself flagged by scanners.
    const eicar = ['X5O!P%@AP[4\\PZX54(P^)7CC)7}$', 'EICAR-STANDARD-ANTIVIRUS-TEST-FILE', '!$H+H*'].join('');
    const header = Buffer.from([0, 0, 0, 24, 0x66, 0x74, 0x79, 0x70, 0x69, 0x73, 0x6f, 0x6d, 0, 0, 2, 0, 0x69, 0x73, 0x6f, 0x6d, 0x6d, 0x70, 0x34, 0x31]); // "....ftypisom....isommp41"
    const form = new FormData();
    form.append('video', new Blob([header, Buffer.from(eicar)], { type: 'video/mp4' }), 'eicar-test.mp4');
    const r = await call('/api/upload', { method: 'POST', headers: { Authorization: `Bearer ${STAGING_TOKEN}` }, body: form });
    need(!r.err, `no answer (${r.err})`);
    need(r.res.status !== 503, 'the scanner is unreachable or too slow (503): check VIRUS_SCAN_ADDR and the ClamAV service');
    need(r.res.status !== 401, 'STAGING_TOKEN was not accepted (it expires after minutes: sign in again)');
    need(r.res.status === 422, `status ${r.res.status}: the infected file was not refused`);
    pass('the malware scanner refuses the EICAR test file');
  });
} else skip('the malware scanner refuses the EICAR test file', 'STAGING_TOKEN not set');

const failed = results.filter((s) => s === 'FAIL').length;
console.log(`\n${results.filter((s) => s === 'PASS').length} passed, ${failed} failed, ${results.filter((s) => s === 'SKIP').length} skipped`);
console.log('Not covered here (do by hand): pictures survive a redeploy, the restore drill, the alert e-mail, the daily job in GitHub, the load test.');
process.exit(failed ? 1 : 0);
