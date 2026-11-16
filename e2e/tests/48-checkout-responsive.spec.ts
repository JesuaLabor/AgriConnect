import { expect, test, signInAs } from '../helpers/fixtures';

// Checkout on a phone: one column, nothing cut off at the right, and the total with Place Order in reach (it used to keep a 360 px summary column and spill off the screen).
const ITEMS = [
  { id: 'i1', quantity: 5, listing: { id: 'l1', farmerId: 'f1', farmerName: 'JUNNARD CORONEL', cropName: 'Corn', variety: 'Standard', pricePerUnit: 19, unit: 'kg', location: 'Quezon, Bukidnon' } },
  { id: 'i2', quantity: 12, listing: { id: 'l2', farmerId: 'f1', farmerName: 'JUNNARD CORONEL', cropName: 'Ginger', variety: 'Native', pricePerUnit: 88, unit: 'kg', location: 'Quezon, Bukidnon' } },
];

async function openCheckout(browser: import('@playwright/test').Browser, width: number, height: number) {
  const ctx = await browser.newContext({ viewport: { width, height }, hasTouch: width < 900, isMobile: width < 900 });
  await signInAs(ctx, 'farmerA'); // a farmer shops like a buyer
  const page = await ctx.newPage();
  await page.goto('/dashboard');
  await page.evaluate((items) => { history.pushState({ usr: { type: 'produce', selectedProduceItems: items }, key: 'co', idx: 1 }, '', '/checkout'); window.dispatchEvent(new PopStateEvent('popstate', { state: history.state })); }, ITEMS);
  await expect(page.getByRole('heading', { name: 'Check Out' })).toBeVisible();
  return { ctx, page };
}
const noSideScroll = (page: import('@playwright/test').Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);

test('on a phone the checkout is one column that fits, with the total and Place Order in a bar', async ({ browser }) => {
  for (const width of [360, 390, 430]) {
    const { ctx, page } = await openCheckout(browser, width, 800);
    expect(await noSideScroll(page), `${width}px wide`).toBe(true);
    const summary = (await page.locator('.co-summary-card').boundingBox())!;
    expect(summary.x + summary.width, `the order summary is inside a ${width}px screen`).toBeLessThanOrEqual(width + 0.5);
    for (const row of await page.locator('.co-item').all()) {
      const r = (await row.boundingBox())!;
      expect(r.x + r.width).toBeLessThanOrEqual(width + 0.5);
    }
    // one Place Order button, in the bar, with the total
    const bar = page.locator('.co-bar');
    await expect(bar).toBeVisible();
    await expect(bar).toContainText('₱1,151');
    await expect(page.getByRole('button', { name: 'Place Order', exact: true })).toHaveCount(1);
    await expect(page.getByRole('button', { name: 'Place Order Now' })).toHaveCount(0); // the summary card's own button is hidden on a phone
    const b = (await bar.boundingBox())!;
    expect(b.y + b.height).toBeLessThanOrEqual(800); // inside the screen, above the bottom navigation
    await ctx.close();
  }
});

test('on a tablet it is one column with its own button, on a computer the summary sits beside the items', async ({ browser }) => {
  const tablet = await openCheckout(browser, 820, 1000);
  expect(await noSideScroll(tablet.page)).toBe(true);
  await expect(tablet.page.locator('.co-bar')).toBeHidden(); // no bottom navigation here, so no bar
  await expect(tablet.page.getByRole('button', { name: 'Place Order Now' })).toBeVisible();
  await tablet.ctx.close();

  const desk = await openCheckout(browser, 1280, 900);
  const items = (await desk.page.locator('.co-item').first().boundingBox())!;
  const summary = (await desk.page.locator('.co-summary-card').boundingBox())!;
  expect(summary.x).toBeGreaterThan(items.x + items.width); // beside, not below
  await expect(desk.page.locator('.co-bar')).toBeHidden();
  await expect(desk.page.getByRole('button', { name: 'Place Order Now' })).toBeVisible();
  await desk.ctx.close();
});
