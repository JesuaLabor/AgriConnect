import { expect, test , signIn } from '../helpers/fixtures';
import type { Page } from '@playwright/test';
import { call, PASSWORD } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// The selected menu item must be highlighted (aria-current="page") on every page of every role, and only one at a time.
// It used to depend on a hand-written list of routes, so new pages (Municipalities, Team & Invites) were never highlighted.
test.describe.configure({ mode: 'serial' });

const selected = (page: Page) => page.locator('.app-sidebar button[aria-current="page"]');

/** Clicks every menu item and checks that exactly that item is selected afterwards. Returns how many items it clicked. */
async function everyItemIsSelectedWhenOpened(page: Page): Promise<number> {
  await page.goto('/dashboard');
  await expect(page.locator('.app-sidebar [data-guide^="nav:"]').first()).toBeVisible(); // the menu renders after the page loads: wait for it before reading it
  const keys = await page.locator('.app-sidebar [data-guide^="nav:"]').evaluateAll((els) => els.map((el) => el.getAttribute('data-guide') as string));
  expect(keys.length).toBeGreaterThan(1);
  for (const key of keys) {
    await page.locator(`.app-sidebar [data-guide="${key}"]`).click();
    await expect(page.locator(`.app-sidebar [data-guide="${key}"]`), `${key} should be selected`).toHaveAttribute('aria-current', 'page');
    await expect(selected(page), `only ${key} should be selected`).toHaveCount(1);
  }
  return keys.length;
}

async function opened(page: Page, path: string, key: string) {
  await page.goto(path);
  await expect(page.locator(`.app-sidebar [data-guide="${key}"]`), `${path} should select ${key}`).toHaveAttribute('aria-current', 'page');
  await expect(selected(page)).toHaveCount(1);
}

test.describe('Platform Admin', () => {
  test.use({ storageState: storage('super') });
  test('Municipalities, Billing and the rest', async ({ page }) => {
    expect(await everyItemIsSelectedWhenOpened(page)).toBeGreaterThanOrEqual(10);
    await opened(page, '/platform/tenants', 'nav:/platform/tenants');
  });
});

test.describe('Municipal Admin', () => {
  test.use({ storageState: storage('adminA') });
  test('Team & Invites, Billing & Plan and the rest', async ({ page }) => {
    expect(await everyItemIsSelectedWhenOpened(page)).toBeGreaterThanOrEqual(7);
    await opened(page, '/team', 'nav:/team');
  });
});

test.describe('Staff', () => {
  test.use({ storageState: storage('staffA') });
  test('every item of a price encoder', async ({ page }) => {
    await everyItemIsSelectedWhenOpened(page);
  });
});

test.describe('Farmer', () => {
  test.use({ storageState: storage('farmerA') });
  test('every item, and shopping and community detail pages keep their parent selected', async ({ page }) => {
    expect(await everyItemIsSelectedWhenOpened(page)).toBeGreaterThanOrEqual(8);
    await opened(page, '/supply', 'nav:/produce');
    await opened(page, '/supply/cart', 'nav:/produce');
    await opened(page, '/checkout', 'nav:/produce');
    await opened(page, '/community/posts/000000000000000000000000', 'nav:/community');
    await opened(page, '/price-trends', 'nav:/market-prices');
    await opened(page, '/guides', 'nav:/community');
    await opened(page, '/market-prices', 'nav:/market-prices');
  });
});

test.describe('Supplier', () => {
  test('every item', async ({ browser }) => {
    const s = readState();
    const inv = await call('POST', '/tenant/invites', { email: `side.${Date.now()}@e2e.test`, firstName: 'Side', lastName: 'Supplier', role: 'supplier' }, s.tokens.adminA);
    const acc = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD });
    const ctx = await browser.newContext({ baseURL: process.env.E2E_WEB_URL ?? 'http://localhost:4181' });
    await signIn(ctx, acc.body.token as string);
    const page = await ctx.newPage();
    await page.goto('/dashboard');
    await expect(page.locator('.app-sidebar')).toBeVisible();
    await everyItemIsSelectedWhenOpened(page);
    await ctx.close();
  });
});
