import { expect, test , signInAs } from '../helpers/fixtures';
import type { Browser } from '@playwright/test';
import { readState, storage } from '../helpers/state';

const letters = (n: number): string => Array.from({ length: n }, () => String.fromCharCode(97 + Math.floor(Math.random() * 26))).join('');
const cropName = `Kangkong ${letters(6)}`;

async function asPlatformAdmin(browser: Browser) {
  const context = await browser.newContext({ storageState: storage('super') });
  await signInAs(context, 'super');
  return { page: await context.newPage(), context };
}

test.describe('staff request a crop', () => {
  test.use({ storageState: storage('staffA') });

  test('the Platform Admin approves it and the staff member can price it', async ({ page, browser }) => {
    readState();
    await page.goto('/market-prices/manage');
    await page.getByRole('button', { name: 'Request a crop' }).first().click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('Crop name').fill(cropName);
    await dialog.getByRole('button', { name: 'Send request' }).click();
    await expect(page.getByText('Request sent')).toBeVisible();
    await expect(page.getByText(cropName).first()).toBeVisible();

    const admin = await asPlatformAdmin(browser);
    await admin.page.goto('/platform/crops');
    await admin.page.getByRole('tab', { name: /Requests/ }).click();
    const row = admin.page.getByTestId('catalog-row').filter({ hasText: cropName });
    await expect(row).toBeVisible();
    await row.getByRole('button', { name: 'Approve' }).click();
    await admin.page.getByRole('dialog').getByLabel('Note to the municipality (optional)').fill('Added by e2e');
    await admin.page.getByRole('dialog').getByRole('button', { name: 'Approve' }).click();
    await expect(admin.page.getByText('Request approved')).toBeVisible();
    await admin.context.close();

    await page.reload();
    await page.getByRole('combobox', { name: 'Crop' }).fill(cropName);
    await expect(page.getByRole('option', { name: new RegExp(cropName) })).toBeVisible();
  });
});

test.describe('another municipality', () => {
  test.use({ storageState: storage('staffB') });

  test('does not see the request', async ({ page }) => {
    await page.goto('/market-prices/manage');
    await expect(page.getByText(cropName)).toHaveCount(0);
  });
});
