import { expect, test } from '@playwright/test';

// Phone app: the sign-up role cards show the farmer, buyer and supplier pictures.
test('the phone sign-up role cards show the three role pictures', async ({ page }) => {
  await page.goto('/register');
  const pics = page.locator('.role-icon img');
  await expect(pics).toHaveCount(3);
  for (const img of await pics.all()) await expect.poll(() => img.evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth > 0), { message: 'the picture loaded' }).toBe(true);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  if (process.env.CAPTURE) await page.screenshot({ path: `${process.env.CAPTURE}/register-phone-app.png` });
});
