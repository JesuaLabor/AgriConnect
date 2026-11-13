import { expect, test, signInAs } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState } from '../helpers/state';

// A crop listing without a photo shows its own crop's emoji on a plain tile, never a photo of some other crop (it used to be a tomato for everything).
test('a listing without a photo gets a tile that matches its crop, in the list and in the details', async ({ browser }) => {
  const s = readState();
  const make = async (cropName: string, category: string) => {
    const r = await call('POST', '/produce/listings', { cropName, category, quantity: 10, unit: 'kg', pricePerUnit: 50, location: 'Poblacion' }, s.tokens.farmerA);
    expect(r.status, JSON.stringify(r.body)).toBeLessThan(300);
  };
  await make('Placeholder Ginger', 'Vegetables');
  await make('Placeholder Cassava', 'Root Crops');

  const ctx = await browser.newContext();
  await signInAs(ctx, 'supplierA'); // a person who only browses
  const page = await ctx.newPage();
  await page.goto('/produce');

  const ginger = page.locator('.marketplace-card').filter({ hasText: 'Placeholder Ginger' });
  await expect(ginger).toBeVisible();
  const tile = ginger.locator('.marketplace-card-emoji');
  await expect(tile).toHaveAttribute('aria-label', 'Placeholder Ginger, no photo yet');
  await expect(tile).toContainText('🫚');
  await expect(ginger.locator('.marketplace-card-image-box img')).toHaveCount(0); // no photo of anything else
  // a crop with no emoji of its own gets the plain seedling, with its own name on the card
  await expect(page.locator('.marketplace-card').filter({ hasText: 'Placeholder Cassava' }).locator('.marketplace-card-emoji')).toContainText('🌱');

  await ginger.click();
  await expect(page.locator('.lg-empty')).toBeVisible();
  await expect(page.locator('.lg-empty')).toContainText('🫚');
  await expect(page.locator('.lg-img')).toHaveCount(0);
  await ctx.close();
});
