// Starts a throwaway stack (API on its own database, built web and mobile apps) and runs the Playwright tests against it.
//   npm test                      uses MONGO_URI (default mongodb://localhost:27017)
//   E2E_CHANNEL=chrome npm test   uses the installed Chrome instead of the downloaded Chromium
//   E2E_COPIES=2 npm test         two API copies sharing Redis (a throwaway Docker container) behind a round-robin proxy on the API port;
//                                 specs that look at one copy at a time read E2E_COPY_URLS
import { generateKeyPairSync } from 'node:crypto';
import { spawn, spawnSync } from 'node:child_process';
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const API_PORT = process.env.E2E_API_PORT ?? '8091';
const WEB_PORT = process.env.E2E_WEB_PORT ?? '4181';
const MOBILE_PORT = process.env.E2E_MOBILE_PORT ?? '4182';
const apiUrl = `http://localhost:${API_PORT}`;
const webUrl = `http://localhost:${WEB_PORT}`;
const mobileUrl = `http://localhost:${MOBILE_PORT}`;
const dbName = `e2e_${Date.now()}`;
const mongo = process.env.MONGO_URI ?? 'mongodb://localhost:27017';
const work = mkdtempSync(join(tmpdir(), 'agri-e2e-'));
const children = [];
const AI_PORT = Number(process.env.E2E_AI_PORT ?? 8099);
const IMAGERY_PORT = Number(process.env.E2E_IMAGERY_PORT ?? 8098);
const imageryUrl = `http://127.0.0.1:${IMAGERY_PORT}`;

const run = (cmd, args, opts) => {
  const r = spawnSync(cmd, args, { stdio: 'inherit', ...opts });
  if (r.status !== 0) throw new Error(`${cmd} ${args.join(' ')} failed`);
};
const waitFor = async (url, what) => {
  for (let i = 0; i < 80; i++) {
    try {
      if ((await fetch(url)).ok) return;
    } catch {
      /* not up yet */
    }
    await new Promise((r) => setTimeout(r, 500));
  }
  throw new Error(`${what} did not start at ${url}`);
};
const stop = () => {
  for (const c of children) c.kill();
  spawnSync('docker', ['rm', '-f', 'agri-e2e-redis'], { stdio: 'ignore' });
  try {
    spawnSync('mongosh', ['--quiet', mongo + '/' + dbName, '--eval', 'db.dropDatabase()'], { stdio: 'ignore' });
  } catch {
    /* mongosh is optional: CI discards the database */
  }
  rmSync(work, { recursive: true, force: true });
};

let code = 1;
try {
  console.log('building the API, the web app and the mobile app...');
  run('go', ['build', '-o', join(work, 'api'), './cmd/api/main.go'], { cwd: join(root, 'backend') });
  run('go', ['build', '-o', join(work, 'fakeimagery'), './cmd/fakeimagery'], { cwd: join(root, 'backend') });
  run('npx', ['vite', 'build', '--outDir', join(work, 'web'), '--emptyOutDir', '--logLevel', 'warn'], { cwd: join(root, 'web'), env: { ...process.env, VITE_API_URL: apiUrl, VITE_MAPBOX_TOKEN: 'pk.e2e-not-a-real-token', VITE_TILE_BUDGET: '30' } });

  // A fake AI provider in its own process (spawnSync below blocks this one while the tests run).
  children.push(spawn('node', [join(dirname(fileURLToPath(import.meta.url)), 'fake-ai.mjs'), String(AI_PORT)], { stdio: 'ignore' }));
  await waitFor(`http://127.0.0.1:${AI_PORT}/__last`, 'the fake AI provider');

  // A fake Sentinel-2 image host (Go: it builds real GeoTIFFs) for the Field Report.
  children.push(spawn(join(work, 'fakeimagery'), [String(IMAGERY_PORT)], { stdio: 'ignore' }));
  await waitFor(`${imageryUrl}/__searches`, 'the fake imagery host');

  // A sender key pair for notifications on phones (P-256: the public key is the 65-byte uncompressed point, the private one the 32-byte scalar).
  const vapid = (() => {
    const jwk = generateKeyPairSync('ec', { namedCurve: 'prime256v1' }).privateKey.export({ format: 'jwk' });
    return { pub: Buffer.concat([Buffer.from([4]), Buffer.from(jwk.x, 'base64url'), Buffer.from(jwk.y, 'base64url')]).toString('base64url'), priv: jwk.d };
  })();

  const startApi = (port, extra = {}) => {
  const api = spawn(join(work, 'api'), [], {
    cwd: join(root, 'backend'),
    stdio: process.env.E2E_VERBOSE ? 'inherit' : 'ignore', // the request log is noise (set E2E_VERBOSE=1 to see it)
    env: {
      ...process.env, REDIS_URL: '', // never the developer's Redis from backend/.env: its rate-limit counters outlive a run and would answer 429 (E2E_COPIES=2 sets its own below)
      MONGO_URI: mongo, DB_NAME: dbName, PORT: String(port), UPLOAD_DIR: join(work, 'uploads'),
      JWT_SECRET: 'e2e-secret-e2e-secret-e2e-secret-1234', APP_BASE_URL: webUrl, CORS_ORIGINS: `${webUrl},${mobileUrl}`,
      SEED_ADMIN_EMAIL: 'e2e-admin@agriconnect.local', SEED_ADMIN_PASSWORD: 'E2e-Admin-Pass-1', BREVO_API_KEY: '',
      BILLING_PRICES_CONFIRMED: 'true', HIBP_ENABLED: 'false', LOGIN_MAX_FAILURES_IP: '500', AUTH_RATE_LIMIT_PER_MIN: '1000', JWT_ACCESS_MINUTES: '120', STRICT_JSON: 'true', // our own clients must not send fields the API does not know
      CHAT_NEW_CONVERSATIONS_PER_DAY: '5', CHAT_NEW_CONVERSATIONS_PER_DAY_STAFF: '1000', // 43-chat-limits starts 6 conversations with one account; staff reach many members (messages a minute stay at the default 30)
      JOBS_SECRET: 'e2e-jobs-secret', METRICS_TOKEN: 'e2e-metrics-token-e2e-metrics-token-12',
      AI_KEY_ENCRYPTION_KEY: Buffer.alloc(32, 7).toString('base64'), AI_ALLOW_PRIVATE_URLS: 'true', // the fake provider is on localhost
      WEBPUSH_VAPID_PUBLIC_KEY: vapid.pub, WEBPUSH_VAPID_PRIVATE_KEY: vapid.priv, WEBPUSH_SUBJECT: 'mailto:e2e@example.test', WEBPUSH_ALLOW_PRIVATE_URLS: 'true', // the fake push service is on localhost
      FIELD_REPORT_ENABLED: 'true', FIELD_REPORT_PER_HOUR: '6', FIELD_REPORT_MAX_CONCURRENT: '2', FIELD_REPORT_STAC_URL: `${imageryUrl}/v1`, FIELD_REPORT_ASSET_BASE: `${imageryUrl}/cogs/`, FIELD_REPORT_ALLOW_PRIVATE_URLS: 'true', // the fake image host is on localhost
      ...extra,
    },
  });
  children.push(api);
  return api;
  };
  const copies = Number(process.env.E2E_COPIES ?? 1);
  let copyUrls = [apiUrl];
  if (copies > 1) {
    // Several API copies share state through Redis: a throwaway container, removed in stop().
    spawnSync('docker', ['rm', '-f', 'agri-e2e-redis'], { stdio: 'ignore' });
    run('docker', ['run', '-d', '--name', 'agri-e2e-redis', '-p', '127.0.0.1:6391:6379', 'redis:7-alpine'], { stdio: 'ignore' });
    const redisUrl = 'redis://127.0.0.1:6391';
    const ports = Array.from({ length: copies }, (_, i) => Number(API_PORT) + 100 + i);
    await new Promise((r) => setTimeout(r, 1500));
    for (const port of ports) startApi(port, { ...(process.env.E2E_NO_REDIS ? {} : { REDIS_URL: redisUrl }), DRAIN_DELAY_SECONDS: '0' }); // E2E_NO_REDIS=1 proves the two-copy specs really need Redis
    for (const port of ports) await waitFor(`http://localhost:${port}/api/health`, `API copy on ${port}`);
    copyUrls = ports.map((p) => `http://localhost:${p}`);
    // A round-robin proxy on the API port (its own process: this one is blocked while the tests run): every request goes to the next
    // copy, so any two calls may land on different copies.
    children.push(spawn('node', [join(dirname(fileURLToPath(import.meta.url)), 'round-robin-proxy.mjs'), API_PORT, ...ports.map(String)], { stdio: 'ignore' }));
  } else {
    startApi(Number(API_PORT));
  }
  await waitFor(`${apiUrl}/api/health`, 'the API');

  const preview = spawn('npx', ['vite', 'preview', '--outDir', join(work, 'web'), '--port', WEB_PORT, '--strictPort'], { cwd: join(root, 'web'), stdio: 'ignore' });
  children.push(preview);
  await waitFor(webUrl, 'the web app');

  run('npx', ['vite', 'build', '--outDir', join(work, 'mobile'), '--emptyOutDir', '--logLevel', 'warn'], { cwd: join(root, 'mobile'), env: { ...process.env, VITE_API_URL: apiUrl, VITE_MAPBOX_TOKEN: 'pk.e2e-not-a-real-token', VITE_TILE_BUDGET: '30' } });
  children.push(spawn('npx', ['vite', 'preview', '--outDir', join(work, 'mobile'), '--port', MOBILE_PORT, '--strictPort'], { cwd: join(root, 'mobile'), stdio: 'ignore' }));
  await waitFor(mobileUrl, 'the mobile app');

  const test = spawnSync('npx', ['playwright', 'test', ...process.argv.slice(2)], {
    cwd: dirname(fileURLToPath(import.meta.url)),
    stdio: 'inherit',
    env: { ...process.env, E2E_API_URL: apiUrl, E2E_WEB_URL: webUrl, E2E_MOBILE_URL: mobileUrl, E2E_COPY_URLS: copyUrls.join(','), E2E_IMAGERY_URL: imageryUrl },
  });
  code = test.status ?? 1;
  // E2E_HOLD=<file>: keep the stack running after the tests (for a security scan against it) until that file is deleted.
  if (process.env.E2E_HOLD) {
    writeFileSync(process.env.E2E_HOLD, 'delete this file to stop the stack\n');
    console.log(`HOLD: the stack is up (api ${apiUrl}, web ${webUrl}, mobile ${mobileUrl}); delete ${process.env.E2E_HOLD} to stop it`);
    while (existsSync(process.env.E2E_HOLD)) await new Promise((r) => setTimeout(r, 1000));
  }
} catch (e) {
  console.error(String(e));
} finally {
  stop();
}
process.exit(code);
