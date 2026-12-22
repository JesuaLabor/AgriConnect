import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { expect, test } from '../../helpers/fixtures';
import { call } from '../../helpers/api';
import { freshFarmer, makeFarm, openAs } from '../../helpers/pwa';

// Phone adoption round: the first-visit walkthrough (G1), Walk the edge (G2) and a farm kept on the phone while offline (G3).
test.setTimeout(60_000);
const BANNER = 'Saved on this phone. When you are online, press Send now to save it to your account.';

async function axe(page: Page, label: string) {
  const bad = (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()).violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 100)}`);
  expect(bad, label).toEqual([]);
}
const farms = async (token: string) => (await call('GET', '/farms', undefined, token)).body as { name: string; status: string; areaHa: number; ring: unknown[] }[];

/** A stand-in for the phone's GPS: the test pushes fixes, or a refusal, to whoever is watching. */
async function fakeGps(page: Page) {
  await page.addInitScript(() => {
    const w = window as unknown as { __watch: Map<number, { ok: (p: unknown) => void; err: (e: unknown) => void }>; __fix: (lat: number, lng: number, acc: number) => void; __deny: () => void };
    w.__watch = new Map(); let n = 0;
    Object.defineProperty(navigator, 'geolocation', { configurable: true, value: {
      watchPosition: (ok: (p: unknown) => void, err: (e: unknown) => void) => { w.__watch.set(++n, { ok, err }); return n; },
      clearWatch: (i: number) => { w.__watch.delete(i); }, getCurrentPosition: () => undefined,
    } });
    w.__fix = (latitude, longitude, accuracy) => w.__watch.forEach((x) => x.ok({ coords: { latitude, longitude, accuracy }, timestamp: Date.now() }));
    w.__deny = () => w.__watch.forEach((x) => x.err({ code: 1, message: 'denied' }));
  });
}
/** Walks a 50 m square (about 0.25 ha) in 8 m steps and back to the start. */
async function walkSquare(page: Page) {
  await page.evaluate(() => {
    const w = window as unknown as { __fix: (a: number, b: number, c: number) => void };
    const m = 1 / 111195, lat0 = 8.15, lng0 = 125.12, k = Math.cos(lat0 * Math.PI / 180);
    const legs: [number, number][] = [[1, 0], [0, 1], [-1, 0], [0, -1]];
    let x = 0, y = 0;
    for (const [dx, dy] of legs) for (let i = 0; i < 7; i++) { x += dx * 50 / 7; y += dy * 50 / 7; w.__fix(lat0 + y * m, lng0 + (x * m) / k, 5); }
  });
}

test('G1 the walkthrough shows once, can be skipped, and comes back on request', async ({ page }) => {
  const f = await freshFarmer('howto');
  await openAs(page, f, '/farms');
  await page.getByRole('button', { name: /Mark a farm/ }).click();
  const sheet = page.getByRole('dialog', { name: 'How to mark your farm' });
  await expect(sheet).toContainText('Step 1 of 3');
  await axe(page, 'walkthrough');
  await sheet.getByRole('button', { name: 'Next' }).click();
  await expect(sheet).toContainText('Mark the corners');
  await sheet.getByRole('button', { name: 'Skip' }).click();
  await expect(page).toHaveURL(/\/farms\/new$/); // skipping still takes the farmer to the map
  await page.goto('/farms');
  await page.getByRole('button', { name: /Mark a farm/ }).click();
  await expect(page).toHaveURL(/\/farms\/new$/); // seen: straight to the map
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await page.goto('/farms');
  await page.getByRole('button', { name: 'Show me how again' }).click();
  await expect(page.getByRole('dialog', { name: 'How to mark your farm' })).toBeVisible();
  await page.getByRole('dialog').getByRole('button', { name: 'Skip' }).click();
  await expect(page).toHaveURL(/\/farms$/); // a replay does not leave the page
});

test('G2 walking the edge makes a farm with the right size; a weak signal is ignored and said so', async ({ page }) => {
  const f = await freshFarmer('walk');
  await fakeGps(page);
  await openAs(page, f, '/farms/new');
  await page.getByRole('button', { name: 'Walk the edge' }).click();
  await expect(page.getByText(/the phone asks for your location/)).toBeVisible();
  await axe(page, 'walk explanation');
  await page.getByRole('button', { name: 'Start walking' }).click();
  await page.evaluate(() => (window as unknown as { __fix: (a: number, b: number, c: number) => void }).__fix(8.15, 125.12, 40));
  await expect(page.getByText(/Waiting for a better signal \(now about 40 m\)/)).toBeVisible();
  await walkSquare(page);
  await expect(page.getByText(/Signal: good/)).toBeVisible();
  await expect(page.locator('.pf-track')).toHaveCount(1); // the path so far is drawn on the map
  await expect(page.locator('.pf-here')).toHaveCount(1); // and where the person is now
  await axe(page, 'walking');
  await page.getByRole('button', { name: 'Pause' }).click();
  await expect(page.getByText(/Paused/).first()).toBeVisible();
  await page.getByRole('button', { name: 'Finish' }).click();
  await expect(page.getByText(/Check the corners on the map/)).toBeVisible();
  await expect(page.locator('.pf-track')).toHaveCount(0); // the walk line is gone, the outline replaces it
  await expect(page.getByRole('status').filter({ hasText: /^4 corners, about 0\.[23] ha/ })).toBeVisible();
  await page.getByLabel('Farm name').fill('Walked plot');
  await page.getByRole('button', { name: 'Save as a draft' }).click();
  await expect(page).toHaveURL(/\/farms$/);
  const mine = (await farms(f)).find((x) => x.name === 'Walked plot')!;
  expect(mine.status).toBe('draft');
  expect(mine.areaHa).toBeGreaterThan(0.22);
  expect(mine.areaHa).toBeLessThan(0.28);
});

test('G2 a refused location explains how to allow it and tap mode still works', async ({ page }) => {
  await fakeGps(page);
  await openAs(page, await freshFarmer('deny'), '/farms/new');
  await page.getByRole('button', { name: 'Walk the edge' }).click();
  await page.getByRole('button', { name: 'Start walking' }).click();
  await page.evaluate(() => (window as unknown as { __deny: () => void }).__deny());
  await expect(page.getByRole('status').filter({ hasText: 'could not use your location' })).toBeVisible();
  await axe(page, 'denied');
  await page.getByRole('button', { name: 'Tap corners instead' }).click();
  await expect(page.getByRole('button', { name: 'Add a corner here' })).toBeVisible();
});

const draftRows = (page: Page) => page.evaluate(async () => {
  const open = indexedDB.open('AgriConnectDB');
  const db: IDBDatabase = await new Promise((res, rej) => { open.onsuccess = () => res(open.result); open.onerror = () => rej(open.error); });
  const n = await new Promise<number>((res) => { const r = db.transaction('farmDrafts').objectStore('farmDrafts').count(); r.onsuccess = () => res(r.result); });
  db.close();
  return n;
});

test('G3 offline the farm is kept on the phone; online "Send now" saves a server draft only; sign-out erases it', async ({ page, context }) => {
  const f = await freshFarmer('draft');
  await fakeGps(page);
  await openAs(page, f, '/farms/new');
  await page.getByLabel('Farm name').fill('Offline plot');
  await page.getByRole('button', { name: 'Walk the edge' }).click();
  await page.getByRole('button', { name: 'Start walking' }).click();
  await walkSquare(page);
  await page.getByRole('button', { name: 'Finish' }).click();
  await context.setOffline(true);
  await page.getByRole('button', { name: 'Save on this phone' }).click();
  await expect(page.getByText(BANNER)).toBeVisible();
  await axe(page, 'draft banner');
  expect(await draftRows(page)).toBe(1);
  expect((await farms(f)).length).toBe(0);
  await expect(page.getByRole('button', { name: 'Send now' })).toHaveCount(0); // offline: nothing to send yet

  await context.setOffline(false);
  await page.getByRole('button', { name: 'Send now' }).click();
  await expect(page).toHaveURL(/\/farms$/);
  const mine = (await farms(f)).filter((x) => x.name === 'Offline plot');
  expect(mine.length).toBe(1);
  expect(mine[0].status).toBe('draft'); // never sent to the municipality by itself
  expect(await draftRows(page)).toBe(0);

  // a second one, kept and then the person signs out: nothing stays on the phone
  await page.goto('/farms/new');
  await page.getByLabel('Farm name').fill('Left behind');
  await page.getByRole('button', { name: 'Walk the edge' }).click();
  await page.getByRole('button', { name: 'Start walking' }).click();
  await walkSquare(page);
  await page.getByRole('button', { name: 'Finish' }).click();
  await context.setOffline(true);
  await page.getByRole('button', { name: 'Save on this phone' }).click();
  await expect(page.getByText(BANNER)).toBeVisible();
  await context.setOffline(false);
  await page.goto('/farms');
  await expect(page.getByText('A farm is saved on this phone')).toBeVisible();
  await page.goto('/dashboard');
  await page.getByRole('button', { name: 'Sign out of AgriConnect' }).click();
  await expect(page).toHaveURL(/\/login/);
  expect(await draftRows(page)).toBe(0);
});

test('G3 a phone copy older than the saved farm asks which one to keep', async ({ page }) => {
  const f = await freshFarmer('conflict');
  const id = await makeFarm(f, 'Server name', 125.2, 8.2);
  for (const keep of [true, false]) {
    await openAs(page, f, '/farms');
    await page.evaluate(async (farmId) => { // a copy saved at version 0, before the farm was last changed
      const open = indexedDB.open('AgriConnectDB');
      const db: IDBDatabase = await new Promise((res, rej) => { open.onsuccess = () => res(open.result); open.onerror = () => rej(open.error); });
      const tx = db.transaction('farmDrafts', 'readwrite');
      tx.objectStore('farmDrafts').put({ key: farmId, name: 'Phone name', cropsText: 'rice', ring: [[125.2, 8.2], [125.2009, 8.2], [125.2009, 8.2009], [125.2, 8.2009]], savedAt: Date.now(), version: 0 });
      await new Promise((r) => { tx.oncomplete = r; });
      db.close();
    }, id);
    await page.goto(`/farms/${id}/edit`);
    await expect(page.getByText(/changed after you saved this copy/)).toBeVisible();
    await expect(page.getByLabel('Farm name')).toHaveValue('Server name'); // nothing is replaced silently
    await page.getByRole('button', { name: keep ? 'Keep the phone copy' : 'Use the saved farm' }).click();
    await expect(page.getByLabel('Farm name')).toHaveValue(keep ? 'Phone name' : 'Server name');
    if (!keep) expect(await draftRows(page)).toBe(0);
  }
});
