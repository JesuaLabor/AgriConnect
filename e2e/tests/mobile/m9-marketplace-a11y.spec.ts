import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '../../helpers/fixtures';
import { call } from '../../helpers/api';
import { readState, storage } from '../../helpers/state';

// axe (WCAG 2.1 A and AA) on the phone marketplace screens; serious and critical findings fail.
test.use({ storageState: storage('farmerA') });

test('phone marketplace screens have no serious accessibility findings', async ({ page }) => {
  const s = readState();
  const made = await call('POST', '/produce/listings', { cropName: 'Axe Corn', category: 'Grains & Cereals', quantity: 50, unit: 'kg', pricePerUnit: 21, location: 'Poblacion' }, s.tokens.farmerA);
  const id = made.body?.id as string;
  const me = (await call('GET', '/users/me', undefined, s.tokens.farmerA)).body;
  const paths = ['/profile', '/supply/orders', '/messages', '/produce/orders', '/supply/orders', '/produce/cart', '/marketplace', `/market/${id}`, '/supply', `/seller/${me.id}`, '/farms', '/farms/new'];
  for (const path of paths) {
    await page.goto(path);
    await page.waitForLoadState('networkidle');
    const bad = (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()).violations
      .filter((v) => v.impact === 'serious' || v.impact === 'critical')
      .map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 120)}`);
    expect(bad, path).toEqual([]);
  }
});

test('a supply search with no match says so', async ({ page }) => {
  const s = readState();
  await call('POST', '/produce/listings', { cropName: 'Esc Corn', category: 'Grains & Cereals', quantity: 5, unit: 'kg', pricePerUnit: 9, location: 'Poblacion' }, s.tokens.farmerA);
  await page.goto('/supply');
  await page.getByLabel('Search supplies').fill('zzz-none');
  await expect(page.getByText('No products found')).toBeVisible();
});
