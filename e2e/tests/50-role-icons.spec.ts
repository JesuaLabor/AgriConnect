import { expect, test } from '../helpers/fixtures';

// The sign-up role cards show the farmer, buyer and supplier pictures (they used to be small line icons).
test('the sign-up role cards show the three role pictures, and they fit a small phone', async ({ page }) => {
  for (const [w, h] of [[1280, 800], [360, 740]]) {
    await page.setViewportSize({ width: w, height: h });
    await page.goto('/register');
    const pics = page.locator('img[src*="/assets/"][width="44"]');
    await expect(pics).toHaveCount(3);
    for (const img of await pics.all()) await expect.poll(() => img.evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth > 0), { message: 'the picture loaded' }).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), `${w}px wide`).toBe(true);
    if (process.env.CAPTURE) await page.screenshot({ path: `${process.env.CAPTURE}/register-${w}.png` });
  }
});
