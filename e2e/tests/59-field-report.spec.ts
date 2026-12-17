import type { Browser, Page } from '@playwright/test';
import { expect, test, signIn } from '../helpers/fixtures';
import { call, ONE_COPY, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

// The Field Report reads a drawn field from satellite photos. The stack points it at a fake image host (backend/cmd/fakeimagery) that
// serves a year of rice-like photos around the map's default centre, so no test touches the real internet.
test.setTimeout(180_000);

const IMAGERY = process.env.E2E_IMAGERY_URL ?? 'http://127.0.0.1:8098';
const imagery = (path: string) => fetch(`${IMAGERY}${path}`, { method: 'POST' });

async function member(role: 'farmer' | 'buyer', tag: string) {
  const s = readState();
  const email = `${tag}.${Date.now()}.${Math.floor(Math.random() * 1e6)}@e2e.test`;
  const inv = await call('POST', '/tenant/invites', { email, firstName: tag, lastName: 'Field', role }, s.tokens.adminB);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const accepted = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  expect(accepted.status, JSON.stringify(accepted.body)).toBeLessThan(300);
  return accepted.body.token as string;
}

// About one hectare around the map's default centre (8.15 N, 125.13 E), which the fake host covers: 0.0004 degrees is about 45 m.
const D = 0.00045;
const SQUARE: [number, number][] = [[125.13 - D, 8.15 - D], [125.13 + D, 8.15 - D], [125.13 + D, 8.15 + D], [125.13 - D, 8.15 + D]];

async function open(browser: Browser, token: string, viewport?: { width: number; height: number }) {
  const ctx = await browser.newContext(viewport ? { viewport } : undefined);
  await ctx.route('**/api.mapbox.com/**', (r) => r.abort()); // no real map tiles in a test (and the free allowance is never spent)
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto('/field-report');
  await expect(page.getByRole('heading', { name: 'Field Report', level: 1 })).toBeVisible();
  return { ctx, page };
}

// Zoom in to street level (the map starts on the fake host's centre), then tap the corners of a square about 100 m wide.
async function drawSquare(page: Page, order: number[] = [0, 1, 2, 3]) {
  const zoomIn = page.getByRole('button', { name: 'Zoom in' });
  for (let i = 0; i < 8; i++) {
    await zoomIn.click();
    await page.waitForTimeout(450); // Leaflet ignores a zoom click that arrives while the last zoom is still animating
  }
  const box = (await page.locator('.fr-map').boundingBox())!;
  const cx = box.x + box.width / 2;
  const cy = box.y + box.height / 2;
  const at: [number, number][] = [[-85, -85], [85, -85], [85, 85], [-85, 85]];
  for (const i of order) {
    await page.mouse.click(cx + at[i][0], cy + at[i][1]);
    await page.waitForTimeout(120);
  }
}

test('only farmers may read a field; everyone else is refused and anonymous callers are signed out', async () => {
  const buyer = await member('buyer', 'fldbuy');
  const s = readState();
  const body = { polygon: SQUARE };
  expect((await call('POST', '/field-report/analyze', body, buyer)).status).toBe(403);
  expect((await call('POST', '/field-report/analyze', body, s.tokens.adminB)).status).toBe(403);
  expect((await call('POST', '/field-report/analyze', body)).status).toBe(401);
});

test('a bad outline is refused with the reason and never echoes a coordinate', async () => {
  const farmer = await member('farmer', 'fldbad');
  const bowTie: [number, number][] = [[125.13, 8.15], [125.1309, 8.1509], [125.1309, 8.15], [125.13, 8.1509]];
  const cases: [unknown, RegExp][] = [
    [{ polygon: [[125.13, 8.15], [125.131, 8.15]] }, /at least 3 corners/],
    [{ polygon: bowTie }, /crosses itself/],
    [{ polygon: [[10, 10], [10.001, 10], [10.001, 10.001]] }, /outside the Philippines/],
    [{ polygon: [[125.13, 8.15], [125.1301, 8.15], [125.1301, 8.1501]] }, /smaller than/],
  ];
  for (const [body, reason] of cases) {
    const r = await call('POST', '/field-report/analyze', body, farmer);
    expect(r.status, JSON.stringify(body)).toBe(400);
    expect(String(r.body.error)).toMatch(reason);
    expect(JSON.stringify(r.body)).not.toMatch(/125\.13|8\.15/);
  }
  const unknown = await call('POST', '/field-report/analyze', { polygon: SQUARE, extra: 1 }, farmer);
  expect(unknown.status).toBe(400); // STRICT_JSON is on in the stack: our clients must send only what the API knows
});

test('a drawn field is read from the photos: the answer says rice, carries the pilot notice and no coordinate', async () => {
  const farmer = await member('farmer', 'fldread');
  const r = await call('POST', '/field-report/analyze', { polygon: SQUARE }, farmer);
  expect(r.status, JSON.stringify(r.body)).toBe(200);
  expect(r.body.reviewed).toBe(false);
  expect(r.body.disclaimer).toMatch(/not an official advisory/);
  expect(r.body.areaHa).toBeGreaterThan(0.5);
  expect(r.body.areaHa).toBeLessThan(1.5);
  expect(r.body.scenesUsed).toBeGreaterThanOrEqual(8);
  expect(r.body.analysis.crop.crop).toBe('rice');
  expect(['good', 'needs_a_look', 'stressed', 'resting', 'unknown']).toContain(r.body.analysis.health.status);
  expect(r.body.analysis.rotation.previousCrop).toBe('palay');
  expect(JSON.stringify(r.body)).not.toMatch(/125\.1[23]|8\.1[45]\d{2}/); // no corner comes back
});

// The one-at-a-time lock lives in each API copy, so both requests go to the same copy (behind a round-robin proxy the second could land on
// the other copy and run).
const onCopy = async (token: string) => {
  const res = await fetch(`${ONE_COPY}/api/field-report/analyze`, { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }, body: JSON.stringify({ polygon: SQUARE }) });
  return { status: res.status, body: await res.json().catch(() => ({})) };
};

test('one reading at a time per farmer: a second one is refused with a wait while the first runs', async () => {
  const farmer = await member('farmer', 'fldbusy');
  await imagery('/__delay?ms=1500');
  try {
    const first = onCopy(farmer);
    await new Promise((r) => setTimeout(r, 700));
    const second = await onCopy(farmer);
    expect(second.status).toBe(429);
    expect(String(second.body.error)).toMatch(/already running/);
    expect((await first).status).toBe(200);
  } finally {
    await imagery('/__delay?ms=0');
  }
});

test('when the image host is down the farmer gets a plain 503 that names no address and no place', async () => {
  const farmer = await member('farmer', 'fldown');
  await imagery('/__fail?on=1');
  try {
    const r = await call('POST', '/field-report/analyze', { polygon: SQUARE }, farmer);
    expect(r.status).toBe(503);
    expect(JSON.stringify(r.body)).not.toMatch(/127\.0\.0\.1|8098|125\.13|8\.15/);
  } finally {
    await imagery('/__fail?on=0');
  }
});

test('readings are limited to 6 an hour per farmer, counted per person and not per address', async () => {
  const farmer = await member('farmer', 'fldrate');
  const other = await member('farmer', 'fldrate2');
  const statuses: number[] = [];
  for (let i = 0; i < 7; i++) statuses.push((await call('POST', '/field-report/analyze', { polygon: SQUARE }, farmer)).status);
  expect(statuses.slice(0, 6)).toEqual([200, 200, 200, 200, 200, 200]);
  expect(statuses[6]).toBe(429);
  expect((await call('POST', '/field-report/analyze', { polygon: SQUARE }, other)).status).toBe(200); // same address, another person
  const refused = await call('POST', '/field-report/analyze', { polygon: SQUARE }, farmer);
  expect(refused.status).toBe(429);
  expect(String(refused.body.error)).toMatch(/many fields this hour/);
});

test('a farmer draws a field, reads it, and sees the report; the next crop opens in the planner and the spreadsheet downloads', async ({ browser }) => {
  const { ctx, page } = await open(browser, await member('farmer', 'fldui'));
  await expect(page.getByRole('button', { name: 'Read my field' })).toBeDisabled();
  await drawSquare(page);
  await expect(page.getByText(/4 corners, about \d\.\d\d ha/)).toBeVisible();
  await page.getByRole('button', { name: 'Read my field' }).click();
  await expect(page.getByRole('heading', { name: 'Your field report' })).toBeVisible({ timeout: 60_000 });
  await expect(page.getByText('Rice (palay)', { exact: true })).toBeVisible();
  await expect(page.getByText(/Pilot estimate/)).toBeVisible();
  await expect(page.getByRole('img', { name: /Greenness of the field/ })).toBeVisible();

  const [download] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: /Download spreadsheet/ }).click()]);
  const csv = (await (await import('node:fs/promises')).readFile((await download.path())!, 'utf8'));
  expect(csv.startsWith('﻿')).toBe(true);
  expect(csv).toContain('Rice (palay)');
  expect(csv).not.toMatch(/125\.1[23]|8\.1[45]\d{2}/);

  await page.getByRole('button', { name: 'Plan the next crop' }).click();
  await expect(page).toHaveURL(/\/finances#rotation$/);
  await expect(page.getByLabel('What did you harvest last?')).toHaveValue('palay');
  await ctx.close();
});

test('an outline that crosses itself is refused on the screen before anything is sent; undo repairs it', async ({ browser }) => {
  const { ctx, page } = await open(browser, await member('farmer', 'fldx'));
  let sent = 0;
  await page.route('**/api/field-report/**', (r) => { sent++; return r.continue(); });
  await drawSquare(page, [0, 2, 1, 3]); // a bow-tie
  await expect(page.getByRole('alert').filter({ hasText: 'crosses itself' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Read my field' })).toBeDisabled();
  await page.getByRole('button', { name: 'Undo last corner' }).click();
  await expect(page.getByRole('alert').filter({ hasText: 'crosses itself' })).toHaveCount(0);
  expect(sent).toBe(0);
  await ctx.close();
});

test('Cancel stops a reading and lets the farmer try again', async ({ browser }) => {
  const { ctx, page } = await open(browser, await member('farmer', 'fldcancel'));
  await imagery('/__delay?ms=4000');
  try {
    await drawSquare(page);
    await page.getByRole('button', { name: 'Read my field' }).click();
    await expect(page.getByText(/Reading the satellite photos/)).toBeVisible();
    await page.getByRole('button', { name: 'Cancel' }).click();
    await expect(page.getByText(/Reading the satellite photos/)).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Read my field' })).toBeEnabled();
  } finally {
    await imagery('/__delay?ms=0');
    await ctx.close();
  }
});

test('on a 360 px phone nothing scrolls sideways and the buttons are easy to tap', async ({ browser }) => {
  const { ctx, page } = await open(browser, await member('farmer', 'fldphone'), { width: 360, height: 740 });
  await drawSquare(page);
  await page.getByRole('button', { name: 'Read my field' }).click();
  await expect(page.getByRole('heading', { name: 'Your field report' })).toBeVisible({ timeout: 60_000 });
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow).toBeLessThanOrEqual(0);
  for (const name of [/Plan the next crop/, /Print or save/, /Download spreadsheet/, /Draw another field/]) {
    const box = (await page.getByRole('button', { name }).boundingBox())!;
    expect(box.height, String(name)).toBeGreaterThanOrEqual(44);
  }
  await ctx.close();
});

test('the map is Mapbox Satellite (with place names, which can be turned off) on 512 px tiles with a public token, and a visit stops loading pictures after its tile budget', async ({ browser }) => {
  const ctx = await browser.newContext();
  const urls: string[] = [];
  await ctx.route('**/api.mapbox.com/**', (r) => { urls.push(r.request().url()); return r.abort(); });
  await signIn(ctx, await member('farmer', 'fldtiles'));
  const page = await ctx.newPage();
  await page.goto('/field-report');
  await expect(page.locator('.fr-map .leaflet-tile-pane')).toBeAttached();
  await expect.poll(() => urls.length).toBeGreaterThan(0);
  expect(urls[0]).toMatch(/^https:\/\/api\.mapbox\.com\/styles\/v1\/mapbox\/satellite-streets-v12\/tiles\/512\/\d+\/\d+\/\d+\?access_token=pk\./);
  expect(urls.some((u) => /access_token=sk\./.test(u))).toBe(false);
  // the "Place names" button switches between the labelled and the plain satellite style
  const names = page.getByRole('button', { name: /Place names/ });
  await expect(names).toHaveAttribute('aria-pressed', 'true');
  urls.length = 0;
  await names.click();
  await expect(names).toHaveAttribute('aria-pressed', 'false');
  await expect.poll(() => urls.some((u) => u.includes('/mapbox/satellite-v9/tiles/'))).toBe(true);
  const credit = await page.locator('.fr-map .leaflet-control-attribution').innerText();
  expect(credit).toContain('Mapbox'); // the credit Mapbox asks for stays
  expect(credit).toContain('OpenStreetMap');
  expect(credit).not.toContain('Leaflet'); // the library's own optional credit is hidden
  // keep moving and zooming: the budget (30 in this build) must stop the requests
  const zoomIn = page.getByRole('button', { name: 'Zoom in' });
  for (let i = 0; i < 6; i++) {
    await zoomIn.click();
    await page.waitForTimeout(450);
  }
  await page.locator('.fr-map').focus();
  for (let i = 0; i < 30; i++) await page.keyboard.press('Shift+ArrowRight');
  await expect(page.getByText(/map pictures have stopped loading for this visit/)).toBeVisible();
  const atStop = urls.length;
  for (let i = 0; i < 10; i++) await page.keyboard.press('Shift+ArrowDown');
  await page.waitForTimeout(500);
  expect(urls.length, 'no more tile requests once the budget is used').toBe(atStop);
  expect(atStop).toBeLessThanOrEqual(30 + 12); // the budget plus the tiles already on their way
  await ctx.close();
});

test('a buyer who opens the page is told it is for farmers', async ({ browser }) => {
  const ctx = await browser.newContext();
  await signIn(ctx, await member('buyer', 'fldbuyui'));
  const page = await ctx.newPage();
  await page.goto('/field-report');
  await expect(page.getByText('The Field Report is for farmer accounts.')).toBeVisible();
  await ctx.close();
});

test('the place search asks Mapbox only when submitted, lists Philippine places and moves the map', async ({ browser }) => {
  const { ctx, page } = await open(browser, await member('farmer', 'fldfind'));
  const asked: string[] = [];
  await page.route('**/api.mapbox.com/search/geocode/**', (r) => {
    asked.push(r.request().url());
    return r.fulfill({ json: { features: [{ properties: { name: 'Maramag', place_formatted: 'Bukidnon, Philippines', bbox: [124.9, 7.7, 125.1, 7.9], coordinates: { longitude: 125.0, latitude: 7.8 } } }] } });
  });
  const box = page.getByLabel('Find a place');
  await box.fill('Maramag');
  await page.waitForTimeout(600);
  expect(asked, 'typing alone must not ask').toHaveLength(0);
  await box.fill('ab');
  await page.getByRole('button', { name: 'Search' }).click();
  await expect(page.getByText('Type at least 3 letters')).toBeVisible();
  expect(asked).toHaveLength(0);
  await box.fill('Maramag');
  await page.getByRole('button', { name: 'Search' }).click();
  const hit = page.getByRole('list', { name: 'Places found' }).getByRole('button', { name: /Maramag/ });
  await expect(hit).toBeVisible();
  expect(asked).toHaveLength(1);
  expect(asked[0]).toContain('country=ph');
  await hit.click();
  await expect(page.getByRole('list', { name: 'Places found' })).toHaveCount(0);
  // the map moved: the centre corner is now far from the start (8.15 N, 125.13 E), so the live area stays empty but a corner is placed
  await page.getByRole('button', { name: 'Add a corner at the map centre' }).click();
  await expect(page.getByRole('status').filter({ hasText: '1 corner' })).toBeVisible();
  await ctx.close();
});

// A field of about 4 ha is read pixel by pixel. The fake host grows rice up to 150 m east of the map's centre and corn beyond it.
const M = 1 / 110_200; // degrees of longitude per metre at 8.15 N (latitude is 1 / 110_600)
const box = (eastM: number, halfM = 100): [number, number][] => {
  const lon = 125.13 + eastM * M;
  const dx = halfM * M;
  const dy = halfM / 110_600;
  return [[lon - dx, 8.15 - dy], [lon + dx, 8.15 - dy], [lon + dx, 8.15 + dy], [lon - dx, 8.15 + dy]];
};

test('a big field of one crop is read pixel by pixel: shares come back, no corner does', async () => {
  const farmer = await member('farmer', 'fldpix');
  const rice = await call('POST', '/field-report/analyze', { polygon: box(0) }, farmer);
  expect(rice.status, JSON.stringify(rice.body)).toBe(200);
  expect(rice.body.areaHa).toBeGreaterThan(3);
  const a = rice.body.analysis;
  expect(a.pixels.verdict).toBe('field');
  expect(a.pixels.shares.rice).toBeGreaterThan(0.9);
  expect(a.crop.crop).toBe('rice');
  expect(a.crop.reasons.join(' ')).toMatch(/of your field reads as rice/);
  expect(a.stage).toBeTruthy();
  expect(JSON.stringify(rice.body)).not.toMatch(/125\.1[0-9]|8\.1[0-9]\d{2}/);

  const corn = await call('POST', '/field-report/analyze', { polygon: box(500) }, farmer);
  expect(corn.status, JSON.stringify(corn.body)).toBe(200);
  expect(corn.body.analysis.pixels.verdict).toBe('field');
  expect(corn.body.analysis.pixels.shares.corn).toBeGreaterThan(0.9);
  expect(corn.body.analysis.crop.crop).not.toBe('rice');
});

test('a field across two crops names no crop, says what share each has and gives no stage or harvest', async () => {
  const farmer = await member('farmer', 'fldmix');
  const r = await call('POST', '/field-report/analyze', { polygon: box(150) }, farmer);
  expect(r.status, JSON.stringify(r.body)).toBe(200);
  const a = r.body.analysis;
  expect(a.pixels.verdict).toBe('mixed');
  expect(a.pixels.shares.rice).toBeGreaterThan(0.3);
  expect(a.pixels.shares.rice).toBeLessThan(0.7);
  expect(a.pixels.shares.corn).toBeGreaterThan(0.3);
  expect(a.crop.crop).toBe('unclear');
  expect(a.outline.status).toBe('mixed');
  expect(a.outline.message).toMatch(/more than one crop/);
  expect(a.stage ?? null).toBeNull();
  expect(a.harvest ?? null).toBeNull();
  expect(a.health.status).toBe('unknown');
  const rows: string[] = a.pixels.map.rows;
  expect(rows.length).toBeGreaterThan(5);
  expect(rows.every((r) => /^[rcsu. ]+$/.test(r) && r.length === rows[0].length)).toBe(true); // a shape in letters, no number that places it
  expect(rows.join('')).toMatch(/r/);
  expect(rows.join('')).toMatch(/c/);
  const west = rows.map((r) => r.slice(0, 3)).join('');
  expect(west.split('r').length).toBeGreaterThan(west.split('c').length); // rice on the west, corn on the east
});

test('a mixed field drawn on the map shows the shares and the advice to draw each part separately', async ({ browser }) => {
  const { ctx, page } = await open(browser, await member('farmer', 'fldmixui'));
  const zoomIn = page.getByRole('button', { name: 'Zoom in' });
  for (let i = 0; i < 7; i++) {
    await zoomIn.click();
    await page.waitForTimeout(450);
  }
  // One screen pixel is about 1.18 m at this zoom (the square comes out near 5 ha): 190 px wide, centred 127 px (150 m) east of the centre, on the line where rice turns to corn.
  const box_ = (await page.locator('.fr-map').boundingBox())!;
  const cx = box_.x + box_.width / 2 + 127;
  const cy = box_.y + box_.height / 2;
  for (const [dx, dy] of [[-95, -95], [95, -95], [95, 95], [-95, 95]]) {
    await page.mouse.click(cx + dx, cy + dy);
    await page.waitForTimeout(120);
  }
  await expect(page.getByText(/4 corners, about [2-5]\.\d\d ha/)).toBeVisible();
  await page.getByRole('button', { name: 'Read my field' }).click();
  await expect(page.getByRole('heading', { name: 'Your field report' })).toBeVisible({ timeout: 60_000 });
  await expect(page.getByText(/By pixel: .*Rice \d+%/)).toBeVisible();
  await expect(page.getByText(/more than one crop/).first()).toBeVisible();
  const map = page.getByRole('img', { name: /Map of your field's pixels, north at the top\. .*Rice \d+%/ });
  await expect(map).toBeVisible();
  await expect(page.locator('.fr-pixkey').getByText('Rice', { exact: true })).toBeVisible();
  await expect(page.locator('.fr-pixkey').getByText('Corn-like', { exact: true })).toBeVisible();
  expect(await map.locator('rect').count()).toBeGreaterThan(50);
  await ctx.close();
});
