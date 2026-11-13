import { expect, test, signInAs } from '../helpers/fixtures';

// A bad moment of network must not sign people out. Renewing the session (POST /api/auth/refresh) that fails TEMPORARILY (no answer, 503, 429)
// leaves the person signed in and is tried again; only a real refusal (401) ends the session. This is what an iPhone meets when the Home
// Screen app comes back from the background before the network is up.
test.setTimeout(120_000);

/** Moves to another screen without reloading the page (the app keeps its in-memory session), as a click on a menu link does. */
const goInApp = (page: import('@playwright/test').Page, path: string) => page.evaluate((to) => { window.history.pushState({}, '', to); window.dispatchEvent(new PopStateEvent('popstate')); }, path);

const MARKED_401 = {
  status: 401,
  contentType: 'application/json',
  headers: { 'WWW-Authenticate': 'Bearer error="invalid_token"', 'Access-Control-Expose-Headers': 'WWW-Authenticate' },
  body: '{"error":"token expired"}',
};

test('opening the app without a connection shows "Reconnecting", not the sign-in page, and continues when the server answers', async ({ browser }) => {
  const ctx = await browser.newContext();
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  let calls = 0;
  await page.route('**/api/auth/refresh', (route) => (route.request().method() === 'POST' && ++calls <= 3 ? route.abort('failed') : route.fallback())); // all three tries of the first renewal fail
  await page.goto('/dashboard');
  await expect(page.getByRole('heading', { name: 'Reconnecting…' })).toBeVisible({ timeout: 30_000 });
  await expect(page).not.toHaveURL(/\/login/);
  await page.getByRole('button', { name: 'Try again now' }).click();
  await expect(page.getByText(/Hello, /)).toBeVisible(); // signed in, nothing lost
  await ctx.close();
});

test('a temporary failure while using the app keeps the person signed in, says so, and recovers on its own', async ({ browser }) => {
  const ctx = await browser.newContext();
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  await page.goto('/dashboard');
  await expect(page.getByText(/Hello, /)).toBeVisible();

  let refreshCalls = 0;
  await page.route('**/api/auth/refresh', (route) => (route.request().method() === 'POST' && ++refreshCalls <= 3 ? route.abort('failed') : route.fallback()));
  let listed = 0;
  await page.route('**/api/produce/listings*', (route) => (route.request().method() === 'GET' && ++listed === 1 ? route.fulfill(MARKED_401) : route.fallback())); // the access token "expired"
  await goInApp(page, '/produce'); // the screen asks for listings, is told the token expired, and renewing it fails

  await expect(page.getByRole('status').filter({ hasText: 'Reconnecting… you are still signed in.' })).toBeVisible({ timeout: 30_000 });
  await expect(page).not.toHaveURL(/\/login/); // still signed in
  // the renewal is tried again by itself and works: the line goes away, and the person was never signed out
  await expect(page.getByRole('status').filter({ hasText: 'Reconnecting…' })).toBeHidden({ timeout: 45_000 });
  await expect(page).not.toHaveURL(/\/login/);
  expect(refreshCalls).toBeGreaterThanOrEqual(4);
  await ctx.close();
});

test('a real refusal (401) still ends the session, with the same message as before', async ({ browser }) => {
  const ctx = await browser.newContext();
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  await page.goto('/dashboard');
  await expect(page.getByText(/Hello, /)).toBeVisible();
  const cors = { 'access-control-allow-origin': 'http://localhost:4181', 'access-control-allow-credentials': 'true' };
  await page.route('**/api/auth/refresh', (route) => (route.request().method() === 'POST'
    ? route.fulfill({ status: 401, contentType: 'application/json', headers: cors, body: '{"error":"session not found"}' })
    : route.fallback()));
  let listed = 0;
  await page.route('**/api/produce/listings*', (route) => (route.request().method() === 'GET' && ++listed === 1 ? route.fulfill(MARKED_401) : route.fallback()));
  await goInApp(page, '/produce');
  await expect(page).toHaveURL(/\/login/, { timeout: 15_000 });
  await expect(page.getByText('Your session ended. Please sign in again.')).toBeVisible();
  await ctx.close();
});

test('a server that is busy (429) or starting (503) is waited for, not treated as the end of the session', async ({ browser }) => {
  for (const status of [429, 503]) {
    const ctx = await browser.newContext();
    await signInAs(ctx, 'farmerA');
    const page = await ctx.newPage();
    let calls = 0;
    const cors = { 'access-control-allow-origin': 'http://localhost:4181', 'access-control-allow-credentials': 'true', 'access-control-expose-headers': 'Retry-After' };
    await page.route('**/api/auth/refresh', (route) => (route.request().method() === 'POST' && ++calls <= 2
      ? route.fulfill({ status, contentType: 'application/json', headers: { ...cors, 'Retry-After': '1' }, body: '{"error":"later"}' })
      : route.fallback()));
    await page.goto('/dashboard');
    await expect(page.getByText(/Hello, /)).toBeVisible({ timeout: 30_000 }); // the third try went through: signed in after a short wait
    expect(calls).toBe(3);
    await ctx.close();
  }
});
