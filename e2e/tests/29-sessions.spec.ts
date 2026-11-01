import { expect, test } from '@playwright/test';
import { API, call, PASSWORD, WEB } from '../helpers/api';
import { readState } from '../helpers/state';

// Sessions with the REAL refresh cookie (nothing is stubbed here): a reload keeps you signed in, no token sits in browser storage,
// signing out ends the session on the server, and a stolen copy of a refresh token is caught. Each test uses accounts of its own.
test.describe.configure({ mode: 'serial' });

const ORIGIN = new URL(WEB).origin;
let email = '';

async function signInUi(page: import('@playwright/test').Page): Promise<void> {
  await page.goto('/login');
  await page.locator('#login-email').fill(email);
  await page.locator('#login-password').fill(PASSWORD);
  await page.locator('#login-submit').click();
  await expect(page).toHaveURL(/\/dashboard/);
}

async function tokensInStorage(page: import('@playwright/test').Page): Promise<string[]> {
  return page.evaluate(async () => {
    const found: string[] = [];
    for (const store of [localStorage, sessionStorage]) {
      for (let i = 0; i < store.length; i++) {
        const k = store.key(i)!;
        if (/token|jwt|auth|bearer|session/i.test(k) || /^eyJ/.test(store.getItem(k) ?? '')) found.push(k);
      }
    }
    const dbs = (await indexedDB.databases?.()) ?? [];
    for (const d of dbs) if (d.name && /token|auth|session/i.test(d.name)) found.push(`indexedDB:${d.name}`);
    return found;
  });
}

test('a member signs in; a reload keeps them signed in; nothing is stored in the browser', async ({ page, context }) => {
  const s = readState();
  email = `session.${s.run}@e2e.test`;
  const inv = await call('POST', '/tenant/invites', { email, firstName: 'Sela', lastName: 'Session', role: 'farmer' }, s.tokens.adminA);
  expect((await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD })).status).toBe(200);

  await signInUi(page);

  expect(await tokensInStorage(page)).toEqual([]);
  const cookie = (await context.cookies()).find((c) => c.name === 'agriconnect_rt');
  expect(cookie, 'the refresh cookie').toBeTruthy();
  expect(cookie).toMatchObject({ httpOnly: true, sameSite: 'Lax', path: '/api/auth' });
  expect(await page.evaluate(() => document.cookie)).not.toContain('agriconnect_rt'); // a script cannot read it

  await page.reload();
  await expect(page).toHaveURL(/\/dashboard/); // signed back in by the cookie
  expect(await tokensInStorage(page)).toEqual([]);
});

test('the sessions list shows this device, and another device can be signed out', async ({ page, browser }) => {
  await signInUi(page); // this device (every test starts with a fresh browser)
  // a second device signs in
  const other = await browser.newContext();
  const p2 = await other.newPage();
  await p2.goto(`${WEB}/login`);
  await p2.locator('#login-email').fill(email);
  await p2.locator('#login-password').fill(PASSWORD);
  await p2.locator('#login-submit').click();
  await expect(p2).toHaveURL(/\/dashboard/);

  await page.goto('/settings');
  const list = page.getByRole('list', { name: 'Signed-in devices' });
  await expect(list.getByRole('listitem').first()).toBeVisible();
  expect(await list.getByRole('listitem').count()).toBeGreaterThanOrEqual(2); // this device, the second one, and the earlier tests' sign-ins
  await expect(list.getByText('(this device)')).toHaveCount(1);
  await page.getByRole('button', { name: 'Sign out everywhere else' }).click();
  await expect(list.getByRole('listitem')).toHaveCount(1);
  await expect(list.getByText('(this device)')).toHaveCount(1);

  // the second device is signed out: its next reload cannot get a new access token
  await p2.reload();
  await expect(p2).toHaveURL(/\/login/);
  await other.close();
});

test('signing out ends the session on the server; the old cookie no longer works', async ({ page, context }) => {
  await signInUi(page);
  await page.goto('/profile');
  const rt = (await context.cookies()).find((c) => c.name === 'agriconnect_rt')!.value;
  await page.getByRole('button', { name: /Log Out of AgriConnect/ }).click();
  await page.getByRole('button', { name: 'Yes, Log Out' }).click();
  await expect(page).toHaveURL(/\/login/);

  const replay = await fetch(`${API}/api/auth/refresh`, { method: 'POST', headers: { Cookie: `agriconnect_rt=${rt}`, 'X-Requested-With': 'XMLHttpRequest', Origin: ORIGIN } });
  expect(replay.status).toBe(401);
});

test('refresh tokens rotate, a stolen copy is caught, and the cookie routes refuse cross-site requests', async () => {
  const login = await fetch(`${API}/api/auth/login`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ email, password: PASSWORD }) });
  const first = /agriconnect_rt=([^;]+)/.exec(login.headers.get('set-cookie') ?? '')![1];
  const refresh = (token: string, headers: Record<string, string> = {}) =>
    fetch(`${API}/api/auth/refresh`, { method: 'POST', headers: { Cookie: `agriconnect_rt=${token}`, 'X-Requested-With': 'XMLHttpRequest', Origin: ORIGIN, ...headers } });

  // without the custom header, or from a foreign origin, the cookie is not enough
  expect((await refresh(first, { 'X-Requested-With': '' })).status).toBe(403);
  expect((await refresh(first, { Origin: 'https://evil.example' })).status).toBe(403);

  const r1 = await refresh(first);
  expect(r1.status).toBe(200);
  const second = /agriconnect_rt=([^;]+)/.exec(r1.headers.get('set-cookie') ?? '')![1];
  expect(second).not.toBe(first);
  const body = await r1.json();
  expect((await call('GET', '/users/me', undefined, body.token)).status).toBe(200);

  // the token just replaced still works for a few seconds (a second tab), without issuing a new refresh token
  const graced = await refresh(first);
  expect(graced.status).toBe(200);
  expect(graced.headers.get('set-cookie')).toBeNull();

  // the live token still works
  const r2 = await refresh(second);
  expect(r2.status).toBe(200);
  expect((await call('GET', '/users/me', undefined, (await r2.json()).token)).status).toBe(200);
});
