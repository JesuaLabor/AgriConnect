import { expect, test } from '../../helpers/fixtures';
import { call } from '../../helpers/api';
import { readState, storage } from '../../helpers/state';

test.use({ storageState: storage('farmerA') });

test('a farmer edits and then deletes their own crop listing', async ({ page }) => {
  const s = readState();
  const made = await call('POST', '/produce/listings', { cropName: 'Edit Corn', category: 'Grains & Cereals', quantity: 10, unit: 'kg', pricePerUnit: 15, location: 'Poblacion' }, s.tokens.farmerA);
  const id = made.body.id as string;
  await page.goto('/marketplace');
  await page.getByRole('button', { name: 'Edit Edit Corn' }).click();
  await page.getByLabel('Price per Unit (₱) *').fill('17.5');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('₱17.5')).toBeVisible();
  expect((await call('GET', `/produce/listings/${id}`, undefined, s.tokens.farmerA)).body.pricePerUnit).toBe(17.5);

  await page.getByRole('button', { name: 'Delete Edit Corn' }).click();
  await page.getByRole('button', { name: 'Keep it' }).click();
  await expect(page.getByText('Edit Corn', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Delete Edit Corn' }).click();
  await page.getByRole('button', { name: 'Delete listing' }).click();
  await expect(page.getByText('Listing deleted.')).toBeVisible();
  expect((await call('GET', `/produce/listings/${id}`, undefined, s.tokens.farmerA)).status).toBeGreaterThanOrEqual(400);
});

test('offline: supplies, orders and chats stay readable from a saved copy', async ({ page, context }) => {
  await page.goto('/messages');
  await expect(page.getByText(/No messages yet|Chat Buyer/).first()).toBeVisible();
  await page.goto('/produce/orders');
  await expect(page.getByRole('tablist')).toBeVisible();
  await page.goto('/supply');
  await expect(page.getByLabel('Search supplies')).toBeVisible();
  await page.waitForTimeout(500); // the answers are saved in the background

  await context.setOffline(true);
  await page.getByRole('button', { name: /^Chat/ }).click();
  await expect(page.getByText(/Saved copy from/)).toBeVisible();
  await page.getByRole('button', { name: 'Market', exact: true }).click();
  await page.getByRole('button', { name: /Orders/ }).click();
  await expect(page.getByText(/Saved copy from/)).toBeVisible();
  await context.setOffline(false);
});
