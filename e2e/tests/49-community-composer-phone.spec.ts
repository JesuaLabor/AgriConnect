import { expect, test, signInAs } from '../helpers/fixtures';

// On a phone the post box is one slim row (avatar, "What's happening..." pill, Photo and Video as round icons), like a social feed; opening it shows the full form.
test('on a phone the post box is one slim row and opens into the full form', async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 800 }, hasTouch: true, isMobile: true });
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  await page.goto('/community');
  const card = page.locator('.community-composer-card');
  await expect(card).toHaveClass(/collapsed/);
  expect((await card.boundingBox())!.height, 'a slim row, not a tall card').toBeLessThan(80);
  await expect(page.getByRole('button', { name: 'Photo', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Video', exact: true })).toBeVisible();
  await expect(page.getByLabel('Post topic')).toBeHidden();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  if (process.env.CAPTURE) await page.screenshot({ path: process.env.CAPTURE + '/composer-collapsed.png' });

  await card.locator('.community-composer-pill').click();
  await expect(card).toHaveClass(/expanded/);
  await expect(page.getByLabel('Post topic')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Post Update' })).toBeVisible();
  if (process.env.CAPTURE) await page.screenshot({ path: process.env.CAPTURE + '/composer-expanded.png' });
  await ctx.close();
});
