import { expect, test } from '../../helpers/fixtures';
import { storage } from '../../helpers/state';

// The mobile PWA is served and a signed-in person lands on their dashboard (the same token works in both apps).
test.use({ storageState: storage('farmerA') });

test('the mobile app opens signed in, on a phone screen', async ({ page }) => {
  await page.goto('/dashboard');
  await expect(page.getByRole('button', { name: /Community/ }).first()).toBeVisible();
  expect(page.viewportSize()?.width).toBe(390);
});
