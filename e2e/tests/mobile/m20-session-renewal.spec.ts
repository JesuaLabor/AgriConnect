import { expect, test, signIn } from '../../helpers/fixtures';
import { readState } from '../../helpers/state';

// The phone app: a bad moment of network must not sign people out (see tests/47-session-renewal for the web app). Renewing the session
// that fails TEMPORARILY leaves the person signed in and is tried again; only a real refusal (401) ends it.
test.setTimeout(120_000);

const MARKED_401 = {
  status: 401,
  contentType: 'application/json',
  headers: { 'WWW-Authenticate': 'Bearer error="invalid_token"', 'Access-Control-Expose-Headers': 'WWW-Authenticate' },
  body: '{"error":"token expired"}',
};
const goInApp = (page: import('@playwright/test').Page, path: string) => page.evaluate((to) => { window.history.pushState({}, '', to); window.dispatchEvent(new PopStateEvent('popstate')); }, path);

test('opening the app without a connection shows "Reconnecting", not the sign-in screen, and continues when the server answers', async ({ page, context }) => {
  await signIn(context, readState().tokens.farmerA);
  let calls = 0;
  await page.route('**/api/auth/refresh', (route) => (route.request().method() === 'POST' && ++calls <= 3 ? route.abort('failed') : route.fallback()));
  await page.goto('/dashboard');
  await expect(page.getByRole('heading', { name: 'Reconnecting…' })).toBeVisible({ timeout: 30_000 });
  await expect(page).not.toHaveURL(/\/login/);
  await page.getByRole('button', { name: 'Try again now' }).click();
  await expect(page.getByRole('button', { name: /^Chat/ })).toBeVisible(); // signed in, nothing lost
});

test('a temporary failure while using the app keeps the person signed in, says so, and recovers on its own', async ({ page, context }) => {
  await signIn(context, readState().tokens.farmerA);
  await page.goto('/dashboard');
  await expect(page.getByRole('button', { name: /^Chat/ })).toBeVisible();
  let refreshCalls = 0;
  await page.route('**/api/auth/refresh', (route) => (route.request().method() === 'POST' && ++refreshCalls <= 3 ? route.abort('failed') : route.fallback()));
  let listed = 0;
  await page.route('**/api/produce/listings*', (route) => (route.request().method() === 'GET' && ++listed === 1 ? route.fulfill(MARKED_401) : route.fallback()));
  await goInApp(page, '/marketplace');
  await expect(page.getByRole('status').filter({ hasText: 'Reconnecting… you are still signed in.' })).toBeVisible({ timeout: 30_000 });
  await expect(page).not.toHaveURL(/\/login/);
  await expect(page.getByRole('status').filter({ hasText: 'Reconnecting…' })).toBeHidden({ timeout: 45_000 });
  await expect(page).not.toHaveURL(/\/login/);
  expect(refreshCalls).toBeGreaterThanOrEqual(4);
});

test('a real refusal (401) still ends the session, with the same message as before', async ({ page, context }) => {
  await signIn(context, readState().tokens.farmerA);
  await page.goto('/dashboard');
  await expect(page.getByRole('button', { name: /^Chat/ })).toBeVisible();
  await page.route('**/api/auth/refresh', (route) => (route.request().method() === 'POST'
    ? route.fulfill({ status: 401, contentType: 'application/json', headers: { 'access-control-allow-origin': route.request().headers()['origin'] ?? '*', 'access-control-allow-credentials': 'true' }, body: '{"error":"session not found"}' })
    : route.fallback()));
  let listed = 0;
  await page.route('**/api/produce/listings*', (route) => (route.request().method() === 'GET' && ++listed === 1 ? route.fulfill(MARKED_401) : route.fallback()));
  await goInApp(page, '/marketplace');
  await expect(page).toHaveURL(/\/login/, { timeout: 15_000 });
  await expect(page.getByText('Your session ended. Please sign in again.')).toBeVisible();
});
