import { expect, test } from '../helpers/fixtures';
import type { Page } from '@playwright/test';
import { call } from '../helpers/api';
import { readState, storage } from '../helpers/state';

test.use({ storageState: storage('staffA') });

async function editPrice(page: Page, market: string, price: string) {
  await page.getByTestId('price-row').filter({ hasText: market }).getByRole('button', { name: /^Edit / }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Price (₱)').fill(price);
  await dialog.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Price updated')).toBeVisible();
}

test('an edited price shows what it was, on the staff and the public page', async ({ page }) => {
  const s = readState();
  const crops = (await call('GET', '/crops')).body as { id: string; name: string }[];
  const cabbage = crops.find((c) => c.name === 'Cabbage')!;
  const made = await call('POST', '/market-prices', { cropId: cabbage.id, price: 50, unit: 'kg', marketLocation: 'History Market' }, s.tokens.staffA);
  expect(made.status).toBe(201);

  await page.goto('/market-prices/manage');
  await editPrice(page, 'History Market', '55');
  await expect(page.getByTestId('price-row').filter({ hasText: 'History Market' }).getByText(/was ₱50\.00 per kg when first published, edited 1 time/)).toBeVisible();
  await page.getByText('Price updated').waitFor({ state: 'hidden' });
  await editPrice(page, 'History Market', '58');
  await expect(page.getByTestId('price-row').filter({ hasText: 'History Market' }).getByText(/edited 2 times/)).toBeVisible();

  await page.goto('/market-prices');
  await page.getByRole('button', { name: /Cabbage/ }).click();
  await expect(page.getByText(/was ₱50\.00 per kg when first published, edited 2 times/)).toBeVisible();

  // The editor is not part of the public record.
  const pub = JSON.stringify((await call('GET', `/market-prices?cropId=${cabbage.id}`)).body);
  expect(pub).not.toMatch(/lastEditedBy|last_edited_by/);
});
