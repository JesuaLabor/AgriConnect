import { expect, test } from '../helpers/fixtures';
import { PASSWORD } from '../helpers/api';
import { readState, storage } from '../helpers/state';

test.describe('sign in', () => {
  test.use({ storageState: { cookies: [], origins: [] } });

  test('a wrong password is refused and the right one signs in', async ({ page }) => {
    const { emails } = readState();
    await page.goto('/login');
    await page.locator('#login-email').fill(emails.staffA);
    await page.locator('#login-password').fill('not-the-password');
    await page.locator('#login-submit').click();
    await expect(page.locator('#login-error')).toBeVisible(); // inline and kept on the page, not a toast
    await expect(page.locator('#login-password')).toHaveAttribute('aria-invalid', 'true');
    await expect(page).toHaveURL(/\/login/);

    await page.locator('#login-password').fill(PASSWORD);
    await page.locator('#login-submit').click();
    await expect(page).toHaveURL(/\/dashboard/);
  });
});

test.describe('a farmer', () => {
  test.use({ storageState: storage('farmerA') });

  test('cannot open the Platform Admin pages', async ({ page }) => {
    await page.goto('/platform/tenants');
    await expect(page).not.toHaveURL(/\/platform\//);
    await page.goto('/platform/crops');
    await expect(page).not.toHaveURL(/\/platform\//);
    await page.goto('/market-prices/manage');
    await expect(page).not.toHaveURL(/\/market-prices\/manage/);
  });
});

test.describe('staff without the price permission', () => {
  test.use({ storageState: storage('viewerA') });

  test('are sent away from the price recording page', async ({ page }) => {
    await page.goto('/market-prices/manage');
    await expect(page).not.toHaveURL(/\/market-prices\/manage/);
  });
});
