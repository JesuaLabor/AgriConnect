import { expect, test, signInAs } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState } from '../helpers/state';

// A post's author line: the round role picture and the word "Farmer" sit together in one pill, centred on the same line.
test('the role pill next to an author name is one tidy row', async ({ browser }) => {
  const s = readState();
  const body = `Pill post ${Date.now().toString(36)}`;
  await call('POST', '/community/posts', { body, category: 'crop_advice' }, s.tokens.farmerA);
  for (const width of [1280, 360]) {
    const ctx = await browser.newContext({ viewport: { width, height: 800 }, isMobile: width < 700, hasTouch: width < 700 });
    await signInAs(ctx, 'farmerA');
    const page = await ctx.newPage();
    await page.goto('/community');
    await expect(page.getByText(body)).toBeVisible();
    const chip = page.locator('.role-chip').first(); // the newest post is the one just made
    const name = (await page.getByText('Farmer E2E').first().boundingBox())!;
    const pill = (await chip.locator('xpath=..').boundingBox())!;
    expect(Math.abs((name.y + name.height / 2) - (pill.y + pill.height / 2)), `the pill is level with the name at ${width}px`).toBeLessThanOrEqual(2);
    await expect(chip).toContainText('Farmer');
    const img = (await chip.locator('img').boundingBox())!;
    const text = (await chip.boundingBox())!;
    expect(Math.abs((img.y + img.height / 2) - (text.y + text.height / 2)), `picture centred in the pill at ${width}px`).toBeLessThanOrEqual(2);
    expect(text.height, 'a compact pill').toBeLessThanOrEqual(22);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    if (process.env.CAPTURE) await page.screenshot({ path: `${process.env.CAPTURE}/post-header-${width}.png` });
    await ctx.close();
  }
});
