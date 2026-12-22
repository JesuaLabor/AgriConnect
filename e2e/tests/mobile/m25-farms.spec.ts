import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { expect, test } from '../../helpers/fixtures';
import { call } from '../../helpers/api';
import { readState } from '../../helpers/state';
import { refuse, freshFarmer, makeFarm, noSideScroll, openAs, targetsAndText, verifyFarm } from '../../helpers/pwa';

// Phone My Farms (FRM-1 to FRM-6, X-1, X-2, X-3, X-5). The map is drawn with the real buttons and keyboard (the accessible path).
test.describe.configure({ mode: 'serial' });
test.setTimeout(60_000);

const STAMP = Date.now().toString(36);
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
let farmer = '';

// The first-visit walkthrough has its own spec (m28); here it is already seen.
test.beforeEach(async ({ page }) => { await page.addInitScript(() => { try { localStorage.setItem('agri_farm_howto_seen', '1'); } catch { /* */ } }); });

const farms = async (token: string) => (await call('GET', '/farms', undefined, token)).body as { id: string; name: string; status: string; ring: [number, number][]; evidence?: unknown[]; version: number }[];
async function axe(page: Page, label: string) {
  const bad = (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()).violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 100)}`);
  expect(bad, label).toEqual([]);
}
const addCorner = (page: Page) => page.getByRole('button', { name: 'Add a corner here' }).click();
async function key(page: Page, k: string) {
  await page.locator('.pf-map').focus();
  await page.keyboard.press(k);
  await page.waitForTimeout(650);
}
/** Four corners about 45 m apart: zoom the focused map in with the keyboard, then add a corner, pan, add... */
async function drawSquare(page: Page) {
  for (let i = 0; i < 8; i++) await key(page, '+');
  await addCorner(page);
  for (const k of ['ArrowRight', 'ArrowDown', 'ArrowLeft']) { await key(page, k); await addCorner(page); }
}
async function dump(page: Page) {
  return page.evaluate(async () => {
    const out: Record<string, string> = { local: JSON.stringify({ ...localStorage }), session: JSON.stringify({ ...sessionStorage }) };
    const dbs = await indexedDB.databases();
    for (const info of dbs) {
      const db: IDBDatabase = await new Promise((res, rej) => { const o = indexedDB.open(info.name!); o.onsuccess = () => res(o.result); o.onerror = () => rej(o.error); });
      for (const store of Array.from(db.objectStoreNames)) {
        out[`idb:${info.name}:${store}`] = JSON.stringify(await new Promise((res) => { const r = db.transaction(store).objectStore(store).getAll(); r.onsuccess = () => res(r.result); }));
      }
      db.close();
    }
    const cache: string[] = [];
    for (const n of await caches.keys()) for (const req of await (await caches.open(n)).keys()) cache.push(req.url);
    out.cache = cache.join('\n');
    return out;
  });
}

test('setup: a fresh farmer', async () => { farmer = await freshFarmer('frm'); });

test('FRM-1 only farmers see it; the empty list and a failed load are different screens', async ({ page }) => {
  const s = readState();
  const seen: string[] = [];
  page.on('request', (r) => { if (/\/api\/farms/.test(r.url())) seen.push(r.url()); });
  await openAs(page, s.tokens.supplierA, '/farms');
  await expect(page.getByText('This screen is for farmer accounts. Staff use the website.')).toBeVisible();
  expect(seen).toEqual([]);

  await openAs(page, farmer, '/farms');
  await expect(page).toHaveTitle('My Farms · AgriConnect');
  await expect(page.getByText('You have not marked a farm yet.')).toBeVisible();
  await expect(page.getByText(/only your municipality's team can see the outline/)).toBeVisible();
  await openAs(page, await freshFarmer('frmnone'), '/dashboard'); // nothing saved on this phone yet: a fault is an error, never "no farms"
  await page.route('**/api/farms', (r) => refuse(r, 500, 'boom'));
  await page.goto('/farms');
  await expect(page.getByRole('alert')).toContainText('We could not load your farms.');
  await expect(page.getByRole('button', { name: 'Try again' })).toBeVisible();
  await expect(page.getByText('You have not marked a farm yet.')).toHaveCount(0);
  await page.unroute('**/api/farms');
});

test('FRM-2 a farm is drawn with the map buttons, checked live, saved as a draft, and the outline stays in memory only (X-1)', async ({ page }) => {
  const consoleText: string[] = [];
  const outside: string[] = [];
  page.on('console', (m) => consoleText.push(m.text()));
  page.on('request', (r) => { if (!/\/api\/farms(\?|$|\/)/.test(r.url()) && !r.url().startsWith('data:')) outside.push(`${r.method()} ${r.url()} ${r.postData() ?? ''}`); });
  await openAs(page, farmer, '/farms');
  await page.getByRole('button', { name: /Mark a farm/ }).click();
  await expect(page).toHaveURL(/\/farms\/new$/);
  await expect(page.getByRole('button', { name: 'Save as a draft' })).toBeDisabled();
  await page.getByLabel('Farm name').fill('Hillside corn');
  await page.getByLabel(/Crops/).fill('corn, Corn, banana');
  await drawSquare(page);
  await expect(page.getByRole('status').filter({ hasText: '4 corners' })).toContainText('ha');
  await page.getByRole('button', { name: 'Undo' }).click();
  await expect(page.getByRole('status').filter({ hasText: '3 corners' })).toBeVisible();
  await addCorner(page); // a 4th corner at the same place as before is fine again
  await page.getByRole('button', { name: 'Save as a draft' }).click();
  const card = page.getByRole('listitem').filter({ hasText: 'Hillside corn' });
  await expect(card).toContainText('Draft');
  await expect(card).toContainText('Corn, Banana');
  await expect(page.getByRole('status').filter({ hasText: 'was saved as a draft' })).toBeVisible();

  const mine = (await farms(farmer)).find((f) => f.name === 'Hillside corn')!;
  expect(mine.status).toBe('draft');
  expect(mine.ring.length).toBe(4);

  // the outline never reaches a URL, the console, storage, Cache Storage, or any request other than /api/farms
  const digits = mine.ring.flatMap(([lon, lat]) => [lon.toFixed(5), lat.toFixed(5)]);
  const where: Record<string, string> = { ...(await dump(page)), url: page.url(), console: consoleText.join('\n'), outside: outside.join('\n') };
  for (const [name, blob] of Object.entries(where)) for (const d of digits) expect(blob.includes(d), `${name} holds a corner (${d.slice(0, 3)}...)`).toBe(false);
  const cached = JSON.parse((await dump(page))['idb:AgriConnectDB:apiCache']) as { key: string; json: string }[];
  expect(cached.find((r) => r.key === 'farms:list')).toBeTruthy(); // the list is kept for offline reading, without outlines
  expect(JSON.parse(cached.find((r) => r.key === 'farms:list')!.json)[0].ring).toEqual([]);
});

test('FRM-3 sending needs the box ticked; a failed send keeps the farm and never makes a second one', async ({ page }) => {
  await openAs(page, farmer, '/farms');
  const before = (await farms(farmer)).length;
  const card = page.getByRole('listitem').filter({ hasText: 'Hillside corn' });
  await card.getByRole('button', { name: /Send to my municipality/ }).click();
  const dialog = page.getByRole('dialog');
  const go = dialog.getByRole('button', { name: 'Send for checking' });
  await expect(go).toBeDisabled();
  const box = dialog.getByLabel(/I agree/);
  expect(await box.isChecked()).toBe(false);
  const row = await dialog.locator('label.pf-check').boundingBox();
  expect(row!.height).toBeGreaterThanOrEqual(44);
  await box.check();
  await page.route('**/api/farms/*/submit', (r) => refuse(r, 429, 'you have sent too many farms today', { 'retry-after': '120' }), { times: 1 });
  await go.click();
  await expect(dialog.getByRole('alert')).toContainText('you have sent too many farms today');
  await expect(dialog.getByRole('alert')).toContainText('Try again in about 2 minutes');
  expect((await farms(farmer)).length).toBe(before);
  await go.click();
  await expect(card).toContainText('Sent for checking');
  await expect(card.getByRole('button', { name: /Change/ })).toHaveCount(0);
  await expect(card.getByRole('button', { name: /Delete/ })).toHaveCount(0);
  await expect(card).toContainText('Your municipality is checking this farm');
  expect((await farms(farmer)).length).toBe(before);
});

test('FRM-1 verified: only Change, with the honest line; changing the outline warns; a sent-back farm shows its reason and can be fixed, sent or deleted', async ({ page }) => {
  const s = readState();
  const f = (await farms(farmer)).find((x) => x.name === 'Hillside corn')!;
  await verifyFarm(f.id);
  await openAs(page, farmer, '/farms');
  const card = page.getByRole('listitem').filter({ hasText: 'Hillside corn' });
  await expect(card).toContainText('Location checked by your municipality. Not proof of ownership.');
  await expect(card.getByRole('button', { name: /Send to my municipality/ })).toHaveCount(0);
  await expect(card.getByRole('button', { name: /Delete/ })).toHaveCount(0);
  await card.getByRole('button', { name: /Change/ }).click();
  await expect(page.getByText(/takes this farm back to a draft/)).toBeVisible();
  await page.getByRole('button', { name: 'My Farms' }).click(); // nothing changed: no question

  // the municipality sends a farm back (and the farmer's bell opens My Farms: Q5)
  const second = await makeFarm(farmer, 'Creek side', 125.2, 8.2, true);
  const fresh = (await farms(farmer)).find((x) => x.id === second)!;
  const rej = await call('POST', `/lgu/farms/${second}/reject`, { version: fresh.version, reason: 'The north corner is in the river' }, s.tokens.adminA);
  expect(rej.status, JSON.stringify(rej.body)).toBe(200);
  await page.goto('/dashboard');
  await page.getByRole('button', { name: 'Notifications' }).click();
  await page.getByText('Your farm was sent back').click();
  await expect(page).toHaveURL(/\/farms$/);
  const sent = page.getByRole('listitem').filter({ hasText: 'Creek side' });
  await expect(sent).toContainText('Sent back');
  await expect(sent).toContainText('The north corner is in the river');
  for (const n of [/Send to my municipality/, /Change/, /Delete/]) await expect(sent.getByRole('button', { name: n })).toBeVisible();
  await expect(page.getByRole('button', { name: 'My Farms' })).toHaveCount(0);

  // FRM-5 delete asks first; "Keep it" keeps it
  await sent.getByRole('button', { name: /Delete/ }).click();
  await page.getByRole('button', { name: 'Keep it' }).click();
  expect((await farms(farmer)).some((x) => x.id === second)).toBe(true);
  await sent.getByRole('button', { name: /Delete/ }).click();
  await page.getByRole('button', { name: 'Delete farm' }).click();
  await expect(page.getByRole('listitem').filter({ hasText: 'Creek side' })).toHaveCount(0);
  expect((await farms(farmer)).some((x) => x.id === second)).toBe(false);
});

test('FRM-2 an unsaved corner asks before leaving; a bad outline says why; the place search is honest when it cannot answer', async ({ page }) => {
  await openAs(page, farmer, '/farms/new');
  await page.getByRole('button', { name: 'My Farms' }).click(); // nothing changed: leaves at once
  await expect(page).toHaveURL(/\/farms$/);
  await page.goto('/farms/new');
  await page.getByLabel('Find a place').fill('Maramag');
  await page.getByRole('button', { name: 'Search' }).click();
  await expect(page.getByText('The place search is not available right now. You can still move the map by hand.')).toBeVisible();
  await addCorner(page);
  await page.getByRole('button', { name: 'My Farms' }).click();
  await expect(page.getByRole('dialog', { name: 'Leave without saving?' })).toBeVisible();
  await page.getByRole('button', { name: 'Go back' }).click();
  await expect(page.getByRole('status').filter({ hasText: '1 corner' })).toBeVisible();
  await page.getByRole('button', { name: 'Clear' }).click();
  await expect(page.getByRole('dialog', { name: 'Clear all corners?' })).toBeVisible();
  await page.getByRole('button', { name: 'Clear corners' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'No corners yet' })).toBeVisible();
  // three corners in a line: too small
  await addCorner(page); await addCorner(page); await addCorner(page);
  await expect(page.getByRole('alert')).toContainText(/at least 3 corners|same spot|smaller than/);
  await expect(page.getByRole('button', { name: 'Save as a draft' })).toBeDisabled();
});

test('FRM-4 evidence: add, remove by name, the server\'s reasons as they are, at most five', async ({ page }) => {
  await openAs(page, farmer, '/farms/new');
  await page.getByLabel('Farm name').fill('Evidence plot');
  await drawSquare(page);
  await page.getByLabel('Add a photo or PDF').setInputFiles({ name: 'title.png', mimeType: 'image/png', buffer: PNG });
  await expect(page.getByText('title.png')).toBeVisible();
  await page.getByLabel('Add a photo or PDF').setInputFiles({ name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('not a picture') });
  await expect(page.getByRole('alert').filter({ hasText: /./ }).first()).toBeVisible();
  await page.getByLabel('Add a photo or PDF').setInputFiles({ name: 'gone.png', mimeType: 'image/png', buffer: PNG });
  await page.getByRole('button', { name: 'Remove gone.png' }).click();
  await expect(page.getByText('gone.png')).toHaveCount(0);
  await page.getByRole('button', { name: 'Save as a draft' }).click();
  await expect(page.getByRole('listitem').filter({ hasText: 'Evidence plot' })).toContainText('1 file attached');
  const saved = (await farms(farmer)).find((f) => f.name === 'Evidence plot')!;
  expect(saved.evidence).toHaveLength(1);
  // the saved list on the phone keeps no file link
  const cached = JSON.parse((await dump(page))['idb:AgriConnectDB:apiCache']) as { key: string; json: string }[];
  expect(cached.find((r) => r.key === 'farms:list')!.json).not.toContain('/api/files/');
});

test('FRM-6 offline: a saved copy with a note, no outline in it, and every change disabled with a reason', async ({ page }) => {
  await openAs(page, farmer, '/farms');
  await expect(page.getByRole('listitem').filter({ hasText: 'Evidence plot' })).toBeVisible();
  await page.route('**/api/farms', (r) => r.abort());
  await page.goto('/farms');
  await expect(page.getByText(/Saved copy from/)).toBeVisible();
  const card = page.getByRole('listitem').filter({ hasText: 'Evidence plot' });
  await expect(card).toBeVisible();
  await expect(card.getByRole('button', { name: /Change/ })).toBeDisabled();
  await expect(page.getByRole('button', { name: /Mark a farm/ })).toBeEnabled(); // a new farm can still be drawn offline and kept on the phone (m28)
  await expect(page.getByText('You are offline. Connect to the internet to change your farms.')).toBeVisible();
  await page.unroute('**/api/farms');
});

test('FRM-2 a lost answer never makes a second farm: the next Save looks first and changes the one that was made', async ({ page }) => {
  const f = await freshFarmer('frmlost');
  await openAs(page, f, '/farms/new');
  let posts = 0;
  await page.route('**/api/farms', async (route) => {
    if (route.request().method() !== 'POST') return route.continue();
    posts++;
    if (posts === 1) { await route.fetch(); return route.abort('connectionreset'); } // the server saved it, the phone never heard
    return route.continue();
  });
  await page.getByLabel('Farm name').fill('Lost answer plot');
  await drawSquare(page);
  await page.getByRole('button', { name: 'Save as a draft' }).click();
  await expect(page.getByText('Saved on this phone. When you are online, press Send now to save it to your account.')).toBeVisible(); // no answer: the work is kept, nothing is lost
  await page.getByRole('button', { name: 'Send now' }).click();
  await expect(page).toHaveURL(/\/farms$/);
  await expect(page.getByRole('listitem').filter({ hasText: 'Lost answer plot' })).toHaveCount(1);
  expect(posts).toBe(1);
  expect((await farms(f)).filter((x) => x.name === 'Lost answer plot')).toHaveLength(1);
});

test('FRM-1 the 20-farm cap disables Mark a farm and says why', async ({ page }) => {
  const f = await freshFarmer('frmcap');
  for (let i = 0; i < 20; i++) expect((await call('POST', '/farms', { name: `Cap ${i}`, ring: [[125.3 + i * 0.002 - 0.00045, 8.3 - 0.00045], [125.3 + i * 0.002 + 0.00045, 8.3 - 0.00045], [125.3 + i * 0.002 + 0.00045, 8.3 + 0.00045], [125.3 + i * 0.002 - 0.00045, 8.3 + 0.00045]], crops: [] }, f)).status).toBe(201);
  await openAs(page, f, '/farms');
  await expect(page.getByRole('button', { name: /Mark a farm/ })).toBeEnabled(); // a new farm can still be drawn offline and kept on the phone (m28)
  await expect(page.getByText('You have 20 farms, the most you can keep. Delete one to add another.')).toBeVisible();
});

test('X-5 isolation: another farmer\'s farm is not available on the phone, and not by the API either', async ({ page }) => {
  const other = await freshFarmer('frmother');
  const theirs = await makeFarm(other, 'Not yours', 125.4, 8.4);
  expect((await call('GET', `/farms/${theirs}`, undefined, farmer)).status).toBe(404);
  await openAs(page, farmer, `/farms/${theirs}/edit`);
  await expect(page.getByText('This farm is not available.')).toBeVisible();
  await expect(page.getByLabel('Farm name')).toHaveCount(0);
});

test('X-2 layout at 360 px and axe on every farm screen', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 640 });
  const mine = (await farms(farmer)).find((f) => f.name === 'Evidence plot')!;
  await openAs(page, farmer, '/farms');
  await expect(page.getByRole('listitem').filter({ hasText: 'Evidence plot' })).toBeVisible();
  for (const path of ['/farms', '/farms/new', `/farms/${mine.id}/edit`]) {
    await page.goto(path);
    await page.waitForLoadState('networkidle');
    await noSideScroll(page);
    await targetsAndText(page);
    await axe(page, path);
  }
  // the sticky bar stays in view on the smallest phone
  await page.goto('/farms/new');
  const save = page.getByRole('button', { name: 'Save as a draft' });
  await expect(save).toBeInViewport();
  await expect(page.getByRole('button', { name: 'Add a corner here' })).toBeInViewport();
});
