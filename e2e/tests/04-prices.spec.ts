import { expect, test } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState, storage } from '../helpers/state';
import { publishPrice } from '../helpers/ui';

test.use({ storageState: storage('staffA') });

test('staff record a price and it shows in the list', async ({ page }) => {
  await page.goto('/market-prices/manage');
  await publishPrice(page, { crop: 'Garlic', price: '111.11', market: 'E2E Price Market' });
  await expect(page.getByText('Price recorded')).toBeVisible();
  await expect(page.getByTestId('price-row').filter({ hasText: 'E2E Price Market' }).getByText('₱111.11')).toBeVisible();
});

test('a price far from the usual one asks for confirmation', async ({ page }) => {
  const s = readState();
  const crops = (await call('GET', '/crops')).body as { id: string; name: string }[];
  const tomato = crops.find((c) => c.name === 'Tomato')!;
  for (const p of [40, 42, 44]) {
    const r = await call('POST', '/market-prices', { cropId: tomato.id, price: p, unit: 'kg', marketLocation: 'Outlier Seed Market' }, s.tokens.staffB);
    expect(r.status).toBe(201);
  }

  await page.goto('/market-prices/manage');
  await publishPrice(page, { crop: 'Tomato', price: '999.99', market: 'E2E Outlier Market' });
  await expect(page.getByText(/far from the usual/).first()).toBeVisible();
  await expect(page.getByText('Price recorded')).toHaveCount(0);
  await page.getByRole('button', { name: 'Save anyway' }).click();
  await expect(page.getByText('Price recorded')).toBeVisible();
  await expect(page.getByTestId('price-row').filter({ hasText: 'E2E Outlier Market' }).getByText('₱999.99')).toBeVisible();
});
