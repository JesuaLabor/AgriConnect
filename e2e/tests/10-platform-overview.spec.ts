import { expect, test } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState, storage } from '../helpers/state';

test.describe('Platform Admin', () => {
  test.use({ storageState: storage('super') });

  test('sees the platform overview with both municipalities', async ({ page }) => {
    const s = readState();
    await page.goto('/dashboard');
    const overview = page.getByRole('region', { name: 'Platform overview' });
    await expect(overview.getByRole('heading', { name: 'Platform overview' })).toBeVisible();
    await expect(overview.getByText(s.tenants.A.name)).toBeVisible();
    await expect(overview.getByText(s.tenants.B.name)).toBeVisible();
    await expect(overview.getByRole('img', { name: /Prices recorded per day/ })).toBeVisible();

    const api = (await call('GET', '/platform/overview', undefined, s.tokens.super)).body;
    expect(api.tenants.total).toBeGreaterThanOrEqual(2);
    expect(api.prices.perDay).toHaveLength(30);
    expect(api.people.activeStaff30d).toBeGreaterThan(0); // the staff signed in during setup
  });
});

test.describe('everyone else', () => {
  test('cannot read the overview', async () => {
    const s = readState();
    for (const role of ['adminA', 'staffA', 'farmerA'] as const) {
      expect((await call('GET', '/platform/overview', undefined, s.tokens[role])).status).toBe(403);
    }
  });
});
