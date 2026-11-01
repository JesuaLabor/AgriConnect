import { expect, test } from '../helpers/fixtures';
import type { Page } from '@playwright/test';
import { call } from '../helpers/api';
import { readState, storage } from '../helpers/state';

test.use({ storageState: storage('staffA') });

// Types a price into the bulk row whose crop is `crop`.
async function priceRow(page: Page, crop: string, price: string) {
  const rows = page.getByRole('dialog').locator('tbody tr');
  const n = await rows.count();
  for (let i = 0; i < n; i++) {
    if ((await rows.nth(i).getByPlaceholder('Search a crop (name or local name)').inputValue()) === crop) {
      await rows.nth(i).getByLabel(/^Price for row/).fill(price);
      return;
    }
  }
  throw new Error(`no bulk row for ${crop}`);
}

test('a market survey is saved in one go, and a rerun asks about duplicates', async ({ page }) => {
  const s = readState();
  const crops = (await call('GET', '/crops')).body as { id: string; name: string }[];
  for (const name of ['Red Onion', 'Eggplant']) {
    const crop = crops.find((c) => c.name === name)!;
    expect((await call('POST', '/market-prices', { cropId: crop.id, price: 100, unit: 'kg', marketLocation: 'Old Survey Market' }, s.tokens.staffA)).status).toBe(201);
  }

  await page.goto('/market-prices/manage');
  await page.getByRole('button', { name: /Record many/ }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Market / trading post').fill('E2E Bulk Market');
  await dialog.getByRole('button', { name: /Start from my last survey/ }).click();
  await priceRow(page, 'Red Onion', '101.5');
  await priceRow(page, 'Eggplant', '58');
  await dialog.getByRole('button', { name: /^Save \d+ price/ }).click();
  await expect(page.getByText('Survey saved').last()).toBeVisible();

  await expect(page.getByTestId('price-row').filter({ hasText: 'E2E Bulk Market' }).getByText('₱101.50')).toBeVisible();
  await expect(page.getByTestId('price-row').filter({ hasText: 'E2E Bulk Market' }).getByText('₱58.00')).toBeVisible();

  // The same survey again: the same crop, day and market must be confirmed.
  await page.getByRole('button', { name: /Record many/ }).click();
  const again = page.getByRole('dialog');
  await again.getByLabel('Market / trading post').fill('E2E Bulk Market');
  await again.getByRole('button', { name: /Start from my last survey/ }).click();
  await priceRow(page, 'Red Onion', '102');
  await again.getByRole('button', { name: /^Save \d+ price/ }).click();
  await expect(again.getByRole('alert').filter({ hasText: /already recorded for this day and market/ })).toBeVisible();
  await again.getByRole('button', { name: 'Save anyway' }).click();
  await again.getByRole('button', { name: /^Save \d+ price/ }).click();
  await expect(page.getByText('Survey saved').last()).toBeVisible();
});
