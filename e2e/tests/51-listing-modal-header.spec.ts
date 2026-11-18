import { expect, test, signInAs } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState } from '../helpers/state';

// The crop and supply pop-ups: price, seller (with picture) and place are one wrapping row, with no "•" separators left alone on a line, and nothing spills sideways on a phone.
test('the listing and product pop-ups keep price, seller and place tidy on a phone', async ({ browser }) => {
  const s = readState();
  const run = Date.now().toString(36);
  await call('POST', '/produce/listings', { cropName: `Modal Corn ${run}`, category: 'Grains', quantity: 100, unit: 'kg', pricePerUnit: 20, harvestDate: '2026-10-01', location: 'Puntian, Quezon, Bukidnon' }, s.tokens.farmerA);
  await call('POST', '/supply/products', { name: `Modal Urea ${run}`, category: 'fertilizer', description: 'Urea.', price: 2000, stockQuantity: 10, unit: 'sack (50kg)', location: 'Quezon, Bukidnon' }, s.tokens.supplierA);
  const ctx = await browser.newContext({ viewport: { width: 390, height: 800 }, isMobile: true, hasTouch: true });
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();

  for (const [path, search, tab] of [['/produce', `Modal Corn ${run}`, /crop name/i], ['/supply', `Modal Urea ${run}`, /fertilizers, seeds/i]]) {
    await page.goto(path);
    await page.getByPlaceholder(tab as RegExp).fill(search);
    await page.getByText(search).first().click();
    const meta = page.locator('.listing-meta');
    await expect(meta).toBeVisible();
    await expect(meta.locator('.listing-meta-price')).toContainText('₱');
    await expect(meta.locator('.listing-meta-seller img')).toBeVisible();
    await expect(meta.locator('.listing-meta-place')).toBeVisible();
    expect(await meta.innerText(), 'no separator dots').not.toContain('•');
    const box = (await meta.boundingBox())!;
    expect(box.x + box.width, 'inside the screen').toBeLessThanOrEqual(390);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    if (process.env.CAPTURE) await page.screenshot({ path: `${process.env.CAPTURE}/modal-${path.slice(1)}.png` });
    await page.keyboard.press('Escape');
  }
  await ctx.close();
});
