import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { call, PASSWORD } from '../../helpers/api';
import { readState } from '../../helpers/state';

// The phone app with the REAL refresh cookie (nothing is stubbed): no token in storage or IndexedDB, signing out empties the offline
// database and the cached answers, offline work waits for the right person, and a second person on the same phone sees none of it.
test.describe.configure({ mode: 'serial' });

const people: { email: string; id: string }[] = [];

async function member(label: string) {
  const s = readState();
  const email = `${label}.${s.run}@e2e.test`;
  const inv = await call('POST', '/tenant/invites', { email, firstName: label, lastName: 'Phone', role: 'farmer' }, s.tokens.adminA);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const acc = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD });
  return { email, id: acc.body.user.id as string };
}

async function signIn(page: Page, email: string) {
  await page.goto('/login');
  await page.locator('#login-email').fill(email);
  await page.locator('#login-password').fill(PASSWORD);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(/\/dashboard/);
}

const dexieRows = (page: Page) =>
  page.evaluate(async () => {
    const open = indexedDB.open('AgriConnectDB');
    const db: IDBDatabase = await new Promise((res, rej) => { open.onsuccess = () => res(open.result); open.onerror = () => rej(open.error); });
    const out: Record<string, number> = {};
    for (const name of Array.from(db.objectStoreNames)) {
      out[name] = await new Promise<number>((res) => { const r = db.transaction(name).objectStore(name).count(); r.onsuccess = () => res(r.result); });
    }
    db.close();
    return out;
  });

const storedKeys = (page: Page) =>
  page.evaluate(() => {
    const keys: string[] = [];
    for (const store of [localStorage, sessionStorage]) for (let i = 0; i < store.length; i++) keys.push(store.key(i)!);
    return keys.filter((k) => /token|jwt|auth|bearer|session/i.test(k));
  });

test('two people on one phone', async () => {
  people.push(await member('Una'), await member('Dos'));
});

test('no token in storage; sign-out empties the offline database and the cached answers', async ({ page, context }) => {
  await signIn(page, people[0].email);
  expect(await storedKeys(page)).toEqual([]);
  await page.reload();
  await expect(page).toHaveURL(/\/dashboard/); // the cookie signed her back in

  // she has offline data on the phone
  await page.evaluate(async () => {
    const open = indexedDB.open('AgriConnectDB');
    const db: IDBDatabase = await new Promise((res, rej) => { open.onsuccess = () => res(open.result); open.onerror = () => rej(open.error); });
    const tx = db.transaction(['financialCache', 'offlineQueue'], 'readwrite');
    tx.objectStore('financialCache').put({ id: 'f1', type: 'income', category: 'Sale', amount: 100, description: 'Una private', date: '2026-10-01' });
    tx.objectStore('offlineQueue').put({ type: 'FINANCIAL_ENTRY', payload: { type: 'income', category: 'Sale', amount: 1, description: 'Una private', date: '2026-10-01' }, timestamp: new Date().toISOString() });
    await new Promise((r) => { tx.oncomplete = r; });
    db.close();
    localStorage.setItem('agri_feed:all:everyone', JSON.stringify([{ id: 'p1', body: 'Una private post' }]));
    const c = await caches.open('api-cache');
    await c.put('/api/users/me', new Response('{"email":"una"}'));
  });
  expect((await dexieRows(page)).financialCache).toBe(1);

  await page.getByRole('button', { name: 'Sign out of AgriConnect' }).click();
  await expect(page).toHaveURL(/\/login/);

  expect(await dexieRows(page)).toMatchObject({ offlineQueue: 0, financialCache: 0, produceCache: 0, pricesCache: 0 });
  expect(await page.evaluate(() => localStorage.getItem('agri_feed:all:everyone'))).toBeNull();
  expect(await page.evaluate(async () => (await caches.keys()).includes('api-cache'))).toBe(false);
  expect((await context.cookies()).find((c) => c.name === 'agriconnect_rt')?.value ?? '').toBe(''); // the cookie is gone
});

test('offline work waits for its owner; a different person never sees or sends it', async ({ page }) => {
  await signIn(page, people[0].email);
  await page.evaluate(async () => {
    const open = indexedDB.open('AgriConnectDB');
    const db: IDBDatabase = await new Promise((res, rej) => { open.onsuccess = () => res(open.result); open.onerror = () => rej(open.error); });
    const tx = db.transaction(['offlineQueue', 'meta'], 'readwrite');
    tx.objectStore('offlineQueue').put({ type: 'PRODUCE_LISTING', payload: { cropName: 'Queued Corn', category: 'Grains', quantity: 10, unit: 'kg', pricePerUnit: 20, harvestDate: '2026-10-02', location: 'Poblacion' }, timestamp: new Date().toISOString() });
    await new Promise((r) => { tx.oncomplete = r; });
    db.close();
  });

  // her session ends by itself (revoked elsewhere): she is sent to sign in, and the queue is kept
  await page.context().clearCookies(); // the refresh cookie is lost
  await page.reload();
  await expect(page).toHaveURL(/\/login/);
  expect((await dexieRows(page)).offlineQueue).toBe(1);

  // the SAME person signs in: her queued work is sent
  await signIn(page, people[0].email);
  await expect.poll(async () => (await dexieRows(page)).offlineQueue, { timeout: 15_000 }).toBe(0);
  const sent = (await call('GET', '/produce/listings?cropName=Queued%20Corn')).body as { farmerName: string }[];
  expect(sent.length, 'the queued listing was sent after she signed in again').toBe(1);

  // queue something again, lose the session, and let a DIFFERENT person sign in: Una's work is erased, never sent as Dos
  await page.evaluate(async () => {
    const open = indexedDB.open('AgriConnectDB');
    const db: IDBDatabase = await new Promise((res, rej) => { open.onsuccess = () => res(open.result); open.onerror = () => rej(open.error); });
    const tx = db.transaction(['offlineQueue', 'financialCache'], 'readwrite');
    tx.objectStore('offlineQueue').put({ type: 'PRODUCE_LISTING', payload: { cropName: 'Second Corn', category: 'Grains', quantity: 10, unit: 'kg', pricePerUnit: 20, harvestDate: '2026-10-03', location: 'Poblacion' }, timestamp: new Date().toISOString() });
    tx.objectStore('financialCache').put({ id: 'f2', type: 'income', category: 'Sale', amount: 999, description: 'Una second', date: '2026-10-03' });
    await new Promise((r) => { tx.oncomplete = r; });
    db.close();
  });
  await page.context().clearCookies();
  await page.reload();
  await expect(page).toHaveURL(/\/login/);
  await signIn(page, people[1].email);
  await expect.poll(async () => dexieRows(page), { timeout: 10_000 }).toMatchObject({ offlineQueue: 0, financialCache: 0 });
  // and her second queued listing was never sent under anyone's name
  expect(((await call('GET', '/produce/listings?cropName=Second%20Corn')).body as unknown[]).length).toBe(0);
});
