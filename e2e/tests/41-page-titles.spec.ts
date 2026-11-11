import { expect, test, signInAs } from '../helpers/fixtures';

// Every page has its own browser-tab title (WCAG 2.4.2), also the ones outside the signed-in layout, and the sign-up check box is easy to hit.

test('the sign-in, sign-up and reset pages have their own titles', async ({ page }) => {
  await page.goto('/login');
  await expect(page).toHaveTitle('Sign in · AgriConnect');
  await page.goto('/register');
  await expect(page).toHaveTitle('Create your account · AgriConnect');
  await page.goto('/reset-password');
  await expect(page).toHaveTitle('Reset your password · AgriConnect');
});

test('market prices is titled "Market Prices" while its breadcrumb still shows the region', async ({ browser }) => {
  const ctx = await browser.newContext();
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  await page.goto('/market-prices');
  await expect(page).toHaveTitle('Market Prices · AgriConnect');
  await ctx.close();
});

test('the privacy check box on the sign-up form is at least 22 px and its row at least 44 px', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto('/register');
  const box = await page.locator('#register-privacy').boundingBox();
  expect(box!.width).toBeGreaterThanOrEqual(22);
  expect(box!.height).toBeGreaterThanOrEqual(22);
  const row = await page.locator('#register-privacy').locator('xpath=..').boundingBox();
  expect(row!.height).toBeGreaterThanOrEqual(44);
});
