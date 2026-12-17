import { expect, test, signInAs } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState } from '../helpers/state';
import type { Page } from '@playwright/test';

// My Crop Listings (farmer) and Manage Products (supplier) are the same design built from components/manage/ManageList.tsx:
// identical styles at desktop width, and on a phone nothing scrolls sideways, every control is big enough to tap, the first item is
// on the first screen (the supplier's stock summary used to push the list 1,100 px down) and a long name stays inside its card.
test.describe.configure({ mode: 'serial' });
const run = Date.now().toString(36);
const LONG = `Extra long product name for the narrow phone check ${run} with many words that must wrap inside the card`;

test('seed: a farmer with listings and a supplier with products', async () => {
  const s = readState();
  for (const l of [
    { cropName: `Plan Tomato ${run}`, quantity: 120, pricePerUnit: 42, unit: 'kg', description: 'Fresh from the field. Red and firm, picked this week and ready for pickup in the morning.' },
    { cropName: LONG, quantity: 5, pricePerUnit: 18, unit: 'kg', description: '' },
  ]) {
    expect((await call('POST', '/produce/listings', { category: 'Vegetables', harvestDate: '2026-10-01', location: 'Poblacion, Talakag', ...l }, s.tokens.farmerA)).status).toBeLessThan(300);
  }
  for (const p of [
    { name: `Plan Urea ${run}`, category: 'fertilizer', price: 2000, stockQuantity: 40, unit: 'sack (50kg)', description: 'Urea 46-0-0 for rice and corn, packed in 50 kg sacks.' },
    { name: LONG, category: 'tools', price: 900, stockQuantity: 5, unit: 'piece', description: '' },
    { name: `Plan Seeds ${run}`, category: 'seeds_seedlings', price: 150, stockQuantity: 0, unit: 'pack', description: 'Sold out.' },
    { name: `Plan Feed ${run}`, category: 'animal_feeds', price: 60, stockQuantity: 50, unit: 'kg', description: 'Feed by the kilo.' },
  ]) {
    expect((await call('POST', '/supply/products', { location: 'Poblacion, Talakag', ...p }, s.tokens.supplierA)).status).toBeLessThan(300);
  }
});

const PAGES = [
  { who: 'farmerA', path: '/produce/manage', h1: /^My Listings$/ },
  { who: 'supplierA', path: '/supply/manage', h1: /^My Products$/ },
] as const;

async function open(browser: import('@playwright/test').Browser, who: string, path: string, width: number, height = 844) {
  const ctx = await browser.newContext({ viewport: { width, height }, isMobile: width < 700, hasTouch: width < 700 });
  await signInAs(ctx, who);
  const page = await ctx.newPage();
  await page.goto(path);
  await expect(page.locator('.manage-listing-card').first()).toBeVisible();
  return { ctx, page };
}

const styleOf = (page: Page, selector: string, props: string[]) =>
  page.locator(selector).first().evaluate((el, ps) => { const cs = getComputedStyle(el); return Object.fromEntries(ps.map((p) => [p, cs.getPropertyValue(p)])); }, props);

test('desktop: the two pages are styled identically', async ({ browser }) => {
  const looks: Record<string, Record<string, Record<string, string>>> = {};
  for (const pg of PAGES) {
    const { ctx, page } = await open(browser, pg.who, pg.path, 1280, 900);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(pg.h1);
    looks[pg.who] = {
      title: await styleOf(page, '.manage-title', ['font-size', 'font-weight', 'color']),
      primary: await styleOf(page, '.manage-add-btn', ['height', 'background-color', 'border-radius', 'font-size']),
      search: await styleOf(page, '.manage-search-card', ['border-radius', 'padding', 'background-color', 'border-top-color']),
      input: await styleOf(page, '.manage-search-input', ['height', 'border-radius', 'font-size']),
      chip: await styleOf(page, '.manage-category-chip', ['height', 'border-radius', 'font-size']),
      card: await styleOf(page, '.manage-listing-card', ['border-radius', 'padding', 'box-shadow', 'background-color']),
      cardTitle: await styleOf(page, '.manage-listing-title', ['font-size', 'font-weight', 'color']),
      price: await styleOf(page, '.manage-listing-price', ['font-size', 'font-weight', 'color']),
      edit: await styleOf(page, '.manage-btn-action', ['height', 'border-radius', 'font-size']),
      del: await styleOf(page, '.manage-btn-delete', ['width', 'height', 'color', 'background-color']),
    };
    await ctx.close();
  }
  expect(looks.supplierA, 'the supplier page must look like the farmer page').toEqual(looks.farmerA);
});

for (const width of [360, 390, 768]) {
  for (const pg of PAGES) {
    test(`phone ${width}px, ${pg.who}: fits, is tappable and shows the first item at once`, async ({ browser }) => {
      const { ctx, page } = await open(browser, pg.who, pg.path, width);
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), 'no sideways scroll').toBeLessThanOrEqual(0);

      // controls are big enough to tap
      const sizes = async (sel: string) => page.locator(sel).evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return { w: Math.round(r.width), h: Math.round(r.height), l: Math.round(r.left), r: Math.round(r.right) }; }));
      for (const b of await sizes('.manage-add-btn')) expect(b.h).toBeGreaterThanOrEqual(44);
      for (const b of await sizes('.manage-search-input')) expect(b.h).toBeGreaterThanOrEqual(44);
      for (const b of await sizes('.manage-category-chip')) expect(b.h).toBeGreaterThanOrEqual(36);
      for (const b of await sizes('.manage-listing-card .manage-btn-action')) expect(b.h).toBeGreaterThanOrEqual(44);
      for (const b of await sizes('.manage-listing-card .manage-btn-delete')) { expect(b.h).toBeGreaterThanOrEqual(44); expect(b.w).toBeGreaterThanOrEqual(44); }

      // every card and every button inside it stays within the screen
      for (const c of await sizes('.manage-listing-card, .manage-listing-card button')) { expect(c.l).toBeGreaterThanOrEqual(0); expect(c.r).toBeLessThanOrEqual(width); }

      // the list is not hidden below a tall header: the first card starts on the first screen
      expect((await page.locator('.manage-listing-card').first().boundingBox())!.y, 'first card on the first screen').toBeLessThan(520);

      // no text smaller than 12px
      const tiny = await page.locator('.manage-header-wrap *, .manage-search-card *, .manage-stats *, .manage-listing-card *').evaluateAll((els) =>
        els.filter((e) => e.childNodes.length && Array.from(e.childNodes).some((n) => n.nodeType === 3 && (n.textContent || '').trim()) && parseFloat(getComputedStyle(e).fontSize) < 12 && getComputedStyle(e).display !== 'none').map((e) => `${e.className} ${getComputedStyle(e).fontSize}`));
      expect(tiny, 'text under 12px').toEqual([]);
      await ctx.close();
    });
  }
}

test('a long name wraps inside its card on a phone', async ({ browser }) => {
  for (const pg of PAGES) {
    const { ctx, page } = await open(browser, pg.who, pg.path, 360);
    const card = page.locator('.manage-listing-card', { hasText: 'Extra long product name' }).first();
    await expect(card).toBeVisible();
    expect(await card.evaluate((el) => el.scrollWidth - el.clientWidth), `${pg.who}: nothing sticks out of the card`).toBeLessThanOrEqual(1);
    await ctx.close();
  }
});

test('farmer: search, pause and the add form work on a phone, and Publish stays in view', async ({ browser }) => {
  const { ctx, page } = await open(browser, 'farmerA', '/produce/manage', 390);
  const cards = page.locator('.manage-listing-card');
  const all = await cards.count(); // other specs add listings for this farmer too
  await page.getByLabel('Search your listings').fill(`Plan Tomato ${run}`);
  await expect(cards).toHaveCount(1);
  await expect(page.getByRole('status').filter({ hasText: new RegExp(`Showing 1 of ${all}`) })).toBeVisible();
  await page.getByRole('button', { name: 'Pause Sale' }).click();
  await expect(page.getByText('Temporarily Paused')).toBeVisible();
  await page.getByRole('button', { name: 'Resume Sale' }).click();
  await expect(page.getByText('Live & Selling')).toBeVisible();
  await page.getByRole('button', { name: 'Clear search' }).click();
  await expect(cards).toHaveCount(all);

  await page.getByRole('button', { name: '+ Add' }).click();
  const publish = page.getByRole('button', { name: /Publish Listing/ });
  await expect(publish).toBeVisible();
  const box = (await publish.boundingBox())!;
  expect(box.y + box.height, 'the Publish button is on the screen without scrolling the form').toBeLessThanOrEqual(844);
  await ctx.close();
});

test('supplier: filter, sort and the confirm-delete work on a phone', async ({ browser }) => {
  const { ctx, page } = await open(browser, 'supplierA', '/supply/manage', 390);
  const cards = page.locator('.manage-listing-card');
  const all = await cards.count();
  await page.getByRole('button', { name: /^Seeds & Planting Materials/ }).click();
  await expect(cards.filter({ hasText: `Plan Seeds ${run}` })).toContainText('Out of Stock');
  await expect(cards.filter({ hasText: `Plan Urea ${run}` })).toHaveCount(0);
  await page.getByRole('button', { name: /^All/ }).click();
  await expect(cards).toHaveCount(all);
  await page.getByLabel('Sort').selectOption('price_desc');
  const prices = async () => (await page.locator('.manage-listing-price').allInnerTexts()).map((t) => Number(/₱([\d,]+)/.exec(t)![1].replace(/,/g, '')));
  const desc = await prices();
  expect(desc, 'highest price first').toEqual([...desc].sort((x, y) => y - x));
  await page.getByRole('button', { name: `Delete product: Plan Seeds ${run}` }).click();
  await expect(page.getByRole('button', { name: /Cancel, Keep Product/ })).toBeVisible();
  await page.getByRole('button', { name: /Cancel, Keep Product/ }).click();
  await expect(cards).toHaveCount(all);
  await ctx.close();
});

test('the search clear button sits inside the box, on both pages', async ({ browser }) => {
  for (const pg of PAGES) {
    const { ctx, page } = await open(browser, pg.who, pg.path, 390);
    const box = page.locator('.manage-search-box');
    const before = (await box.boundingBox())!.height;
    await page.getByRole('textbox', { name: /^Search your/ }).fill('zzz');
    const clear = page.getByRole('button', { name: 'Clear search' });
    await expect(clear).toBeVisible();
    const input = (await page.locator('.manage-search-input').boundingBox())!;
    const x = (await clear.boundingBox())!;
    expect(x.y + x.height / 2, `${pg.who}: the X is level with the input`).toBeGreaterThan(input.y);
    expect(x.y + x.height / 2).toBeLessThan(input.y + input.height);
    expect(x.x + x.width, `${pg.who}: the X is at the right edge of the input`).toBeLessThanOrEqual(input.x + input.width + 1);
    expect((await box.boundingBox())!.height, 'typing does not make the search box taller').toBeLessThanOrEqual(before + 1);
    await ctx.close();
  }
});

test('supplier: the stock summary agrees with the list, warns first, and only takes focus when it scrolls', async ({ browser }) => {
  const { ctx, page } = await open(browser, 'supplierA', '/supply/manage', 1280, 900);
  const cards = page.locator('.manage-listing-card');
  const low = await cards.locator('.manage-listing-status-badge', { hasText: 'Low Stock' }).count();
  const out = await cards.locator('.manage-listing-status-badge', { hasText: 'Out of Stock' }).count();
  expect(low + out).toBeGreaterThan(0);
  const first = page.locator('.manage-stat-card').first();
  await expect(first, 'the warning comes first').toHaveClass(/warn/);
  await expect(first.locator('.manage-stat-value')).toHaveText(String(low + out));
  await expect(first.locator('.manage-stat-hint')).toContainText(`${out} out of stock`);
  expect(await page.locator('.manage-stats').getAttribute('tabindex'), 'does not scroll on a desktop, so no tab stop').toBeNull();
  await ctx.close();

  const phone = await open(browser, 'supplierA', '/supply/manage', 360);
  await expect(phone.page.locator('.manage-stats')).toHaveAttribute('tabindex', '0'); // it scrolls here, so the keyboard can reach it
  await expect(phone.page.locator('.manage-stat-card').first()).toHaveClass(/warn/);
  await phone.ctx.close();
});

test('supplier: a unit like kg is not made plural, and the add form keeps its Save button in view on a phone', async ({ browser }) => {
  const { ctx, page } = await open(browser, 'supplierA', '/supply/manage', 390);
  await expect(page.locator('.manage-listing-card', { hasText: `Plan Feed ${run}` })).toContainText('50 kg available');
  await expect(page.locator('.manage-listing-card', { hasText: `Plan Urea ${run}` })).toContainText('40 sack (50kg) available');
  await page.getByRole('button', { name: '+ Add' }).click();
  const save = page.getByRole('button', { name: /Add to Inventory/ });
  await expect(save).toBeVisible();
  const b = (await save.boundingBox())!;
  expect(b.y + b.height, 'Save is on the screen without scrolling the form').toBeLessThanOrEqual(844);
  await ctx.close();
});

test('the sidebar and the page title use the same names', async ({ browser }) => {
  for (const [who, path, name] of [['farmerA', '/produce/manage', 'My Listings'], ['supplierA', '/supply/manage', 'My Products']] as const) {
    const { ctx, page } = await open(browser, who, path, 1280, 900);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(name);
    await expect(page.locator('.app-sidebar').getByText(name, { exact: true })).toBeVisible();
    await expect(page.getByRole('navigation', { name: /breadcrumb/i }).getByText(name, { exact: true })).toBeVisible();
    await ctx.close();
  }
});

test('farmer: the sort menu orders the listings', async ({ browser }) => {
  const { ctx, page } = await open(browser, 'farmerA', '/produce/manage', 390);
  const prices = async () => (await page.locator('.manage-listing-price').allInnerTexts()).map((t) => Number(/₱([\d,.]+)/.exec(t)![1].replace(/,/g, '')));
  await page.getByLabel('Sort').selectOption('price_asc');
  const asc = await prices();
  expect(asc.length).toBeGreaterThan(1);
  expect(asc, 'lowest price first').toEqual([...asc].sort((x, y) => x - y));
  await page.getByLabel('Sort').selectOption('price_desc');
  const desc = await prices();
  expect(desc, 'highest price first').toEqual([...desc].sort((x, y) => y - x));
  await ctx.close();
});

test('supplier: Pause Sale hides the product from the store and blocks ordering, Resume brings it back', async ({ browser }) => {
  const s = readState();
  const name = `Plan Feed ${run}`;
  const inStore = async () => ((await call('GET', '/supply/products?q=' + encodeURIComponent(name))).body as { name: string }[]).some((p) => p.name === name);
  const { ctx, page } = await open(browser, 'supplierA', '/supply/manage', 390);
  const card = page.locator('.manage-listing-card', { hasText: name });
  expect(await inStore()).toBe(true);
  try {

    await card.getByRole('button', { name: 'Pause Sale' }).click();
    await expect(card.locator('.manage-listing-status-badge')).toContainText('Temporarily Paused');
    await expect(card.getByRole('button', { name: 'Resume Sale' })).toBeVisible(); // the supplier still sees it
    expect(await inStore(), 'a paused product is not in the store').toBe(false);
    const mine = (await call('GET', '/supply/my-products', undefined, s.tokens.supplierA)).body as { name: string; paused: boolean; id: string }[];
    const p = mine.find((x) => x.name === name)!;
    expect(p.paused).toBe(true);
    const order = await call('POST', '/supply/orders', { items: [{ productId: p.id, quantity: 1 }], deliveryMethod: 'pickup', paymentMethod: 'cod' }, s.tokens.farmerA);
    expect(order.status, 'a paused product cannot be ordered').toBeGreaterThanOrEqual(400);
    expect(JSON.stringify(order.body)).toContain('temporarily unavailable');
    expect((await call('GET', '/supply/my-products', undefined, s.tokens.farmerA)).status, 'only a supplier has this list').toBe(403);

    await card.getByRole('button', { name: 'Resume Sale' }).click();
    await expect(card.locator('.manage-listing-status-badge')).not.toContainText('Paused');
    expect(await inStore(), 'a resumed product is back').toBe(true);
  } finally {
    const p = ((await call('GET', '/supply/my-products', undefined, s.tokens.supplierA)).body as { name: string; id: string }[]).find((x) => x.name === name);
    if (p) await call('PUT', `/supply/products/${p.id}`, { paused: false }, s.tokens.supplierA); // never leave the shared product paused
  }
  await ctx.close();
});
