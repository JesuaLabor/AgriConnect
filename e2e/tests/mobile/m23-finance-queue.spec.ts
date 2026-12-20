import { expect, test } from '../../helpers/fixtures';
import { call } from '../../helpers/api';
import { readState, storage } from '../../helpers/state';

test.use({ storageState: storage('farmerA') });

const queueRows = (page: import('@playwright/test').Page) => page.evaluate(async () => {
  const open = indexedDB.open('AgriConnectDB');
  const db: IDBDatabase = await new Promise((res, rej) => { open.onsuccess = () => res(open.result); open.onerror = () => rej(open.error); });
  const n: number = await new Promise((res) => { const r = db.transaction('offlineQueue').objectStore('offlineQueue').count(); r.onsuccess = () => res(r.result); });
  db.close();
  return n;
});

// P-02: the finance screen sends what the API accepts, and a saved entry is counted.
test('a farmer saves a finance entry the server accepts', async ({ page }) => {
  const s = readState();
  const title = `Sold palay ${Date.now()}`;
  await page.goto('/financial');
  await page.getByRole('button', { name: '+ Log' }).click();
  await page.getByLabel('What is it for?').fill(title);
  await page.getByLabel('Amount (₱)').fill('1500');
  await page.getByRole('button', { name: 'Save Entry' }).click();
  await expect(page.getByText(title)).toBeVisible();
  await expect(page.getByText('Pending Sync')).toHaveCount(0);
  const list = (await call('GET', '/finances/entries', undefined, s.tokens.farmerA)).body as { title: string; category: string }[];
  expect(list.find((e) => e.title === title)?.category).toBe('produce_sale');
});

// P-01: a refusal while online keeps the form and queues nothing.
test('a refused entry is not queued: the form stays with the server message', async ({ page }) => {
  await page.route('**/api/finances/entries', (route) => (route.request().method() === 'POST'
    ? route.fulfill({ status: 422, contentType: 'application/json', body: '{"error":"the server said no"}' })
    : route.continue()));
  await page.goto('/financial');
  await page.getByRole('button', { name: '+ Log' }).click();
  await page.getByLabel('What is it for?').fill('Refused one');
  await page.getByLabel('Amount (₱)').fill('10');
  await page.getByRole('button', { name: 'Save Entry' }).click();
  await expect(page.getByText('the server said no')).toBeVisible();
  await expect(page.getByLabel('What is it for?')).toHaveValue('Refused one');
  expect(await queueRows(page)).toBe(0);
});

// P-01: an item already queued that the server refuses is dropped with a notice, and the next one is still sent.
test('a refused queued item is dropped and does not block the rest', async ({ page }) => {
  const s = readState();
  const good = `Queued good ${Date.now()}`;
  await page.goto('/dashboard');
  await page.evaluate(async (goodTitle) => {
    const open = indexedDB.open('AgriConnectDB');
    const db: IDBDatabase = await new Promise((res, rej) => { open.onsuccess = () => res(open.result); open.onerror = () => rej(open.error); });
    const tx = db.transaction('offlineQueue', 'readwrite');
    const q = tx.objectStore('offlineQueue');
    q.put({ type: 'FINANCIAL_ENTRY', payload: { type: 'income', category: 'Harvest Sale', amount: 5, description: 'old shape', date: '2026-01-01' }, timestamp: new Date().toISOString() });
    q.put({ type: 'FINANCIAL_ENTRY', payload: { type: 'expense', category: 'seeds', title: goodTitle, amount: 20, date: '2026-01-02' }, timestamp: new Date().toISOString() });
    await new Promise((r) => { tx.oncomplete = r; });
    db.close();
  }, good);
  await page.reload();
  await expect.poll(() => queueRows(page), { timeout: 15_000 }).toBe(0);
  const list = (await call('GET', '/finances/entries', undefined, s.tokens.farmerA)).body as { title: string }[];
  expect(list.some((e) => e.title === good), 'the good item behind the refused one was sent').toBe(true);
  expect(list.some((e) => e.title === 'old shape')).toBe(false);
});

// A queued crop listing that carries a photo kept on the phone is uploaded first, then created.
test('a queued listing with a local photo syncs', async ({ page }) => {
  const crop = `Photo Corn ${Date.now()}`;
  const png = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==';
  await page.goto('/dashboard');
  await page.evaluate(async ({ crop, png }) => {
    const open = indexedDB.open('AgriConnectDB');
    const db: IDBDatabase = await new Promise((res, rej) => { open.onsuccess = () => res(open.result); open.onerror = () => rej(open.error); });
    const tx = db.transaction('offlineQueue', 'readwrite');
    tx.objectStore('offlineQueue').put({ type: 'PRODUCE_LISTING', payload: { cropName: crop, category: 'Grains & Cereals', quantity: 5, unit: 'kg', pricePerUnit: 20, location: 'Poblacion', description: '', photos: [png] }, timestamp: new Date().toISOString() });
    await new Promise((r) => { tx.oncomplete = r; });
    db.close();
  }, { crop, png });
  await page.reload();
  await expect.poll(() => queueRows(page), { timeout: 15_000 }).toBe(0);
  const found = (await call('GET', `/produce/listings?cropName=${encodeURIComponent(crop)}`)).body as { photos?: string[] }[];
  expect(found.length).toBe(1);
  expect(found[0].photos?.[0] ?? '').toMatch(/^\/?uploads\/|^https?:/);
});
