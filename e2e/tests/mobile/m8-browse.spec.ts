import { expect, test } from '../../helpers/fixtures';
import { storage } from '../../helpers/state';

test.describe('farmer browsing the phone marketplace', () => {
  test.use({ storageState: storage('farmerA') });

  test('filters are announced, can be cleared, and an unknown listing link goes back to the list', async ({ page }) => {
    await page.goto('/marketplace');
    await page.getByRole('button', { name: /Filters/ }).click();
    await page.getByLabel('Place (town or province)').fill('zzz-no-such-place');
    await expect(page.getByRole('status').filter({ hasText: 'listings' })).toContainText('0 listings');
    await page.getByRole('button', { name: 'Clear' }).click();
    await expect(page.getByLabel('Place (town or province)')).toHaveValue('');
    await page.goto('/market/000000000000000000000000');
    await expect(page).toHaveURL(/\/marketplace$/);
  });
});

test.describe('municipal admin browsing', () => {
  test.use({ storageState: storage('adminA') });

  test('sees no order form on a listing', async ({ page }) => {
    await page.goto('/marketplace');
    const open = page.getByRole('button', { name: /View Details/ }).first();
    if (!(await open.count())) test.skip(true, 'no listings in this run');
    await open.click();
    await expect(page.getByText(/Only registered/)).toBeVisible();
    await expect(page.getByRole('button', { name: /Submit Order Request/ })).toHaveCount(0);
  });
});
