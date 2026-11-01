import { execFileSync } from 'node:child_process';
import { join } from 'node:path';
import { expect, test } from '../helpers/fixtures';
import { API, call } from '../helpers/api';
import { readState } from '../helpers/state';

// The demo seed (backend/cmd/seed) must keep working against the real API: it only makes the calls the apps make, so any change
// that breaks one of them breaks this. It runs last because it adds two more municipalities to the shared database.
test.describe.configure({ mode: 'serial' });
test.setTimeout(240_000);

const seed = (extra: string[] = []) =>
  execFileSync('go', ['run', './cmd/seed', '-api', API, '-admin-email', process.env.E2E_ADMIN_EMAIL ?? 'e2e-admin@agriconnect.local',
    '-admin-password', process.env.E2E_ADMIN_PASSWORD ?? 'E2e-Admin-Pass-1', '-admin-totp-secret', readState().secrets.super ?? '', '-places', 'Talakag,Kibawe', ...extra],
  { cwd: join(import.meta.dirname, '..', '..', 'backend'), encoding: 'utf8' });

test('the seed fills two municipalities through the API, and a second run does nothing', async () => {
  const out = seed();
  expect(out).toContain('Done.');
  expect(out).toContain('Municipal/City Admin');

  const s = readState();
  const tenants = (await call('GET', '/platform/tenants', undefined, s.tokens.super)).body as { name: string; memberCount: number; municipalityCode: string }[];
  const demo = tenants.filter((t) => t.name.endsWith('(demo)'));
  expect(demo).toHaveLength(2);
  for (const t of demo) {
    expect(t.municipalityCode).toBeTruthy(); // every governed record is tied to a place by code
    expect(t.memberCount).toBeGreaterThan(5);
  }
  const prices = (await call('GET', '/market-prices?regionCode=1000000000')).body as unknown[];
  expect(prices.length).toBeGreaterThan(100);

  expect(seed()).toContain('Already seeded');
});

test('the seed refuses an API that is not on this machine', async () => {
  let failed = false;
  try {
    execFileSync('go', ['run', './cmd/seed', '-api', 'https://api.example.com', '-admin-email', 'a@b.c', '-admin-password', 'x'], { cwd: join(import.meta.dirname, '..', '..', 'backend'), encoding: 'utf8', stdio: 'pipe' });
  } catch (e) {
    failed = true;
    expect(String((e as { stderr?: string }).stderr)).toContain('refusing to seed');
  }
  expect(failed).toBe(true);
});
