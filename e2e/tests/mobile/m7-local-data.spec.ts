import { expect, test } from '../../helpers/fixtures';
import { storage } from '../../helpers/state';

// What the phone keeps: when the app updates, saved crop listings are rewritten with only the fields it uses (an older version may
// have saved a seller's phone number from an answer).
test.use({ storageState: storage('farmerA') });

test('saved listings from an older version lose fields the app no longer keeps', async ({ page }) => {
  await page.goto('/manifest.webmanifest'); // same origin, the app is not running here
  await page.evaluate(() => new Promise<void>((resolve, reject) => {
    const open = indexedDB.open('AgriConnectDB', 20); // Dexie version 2 = IndexedDB version 20
    open.onupgradeneeded = () => {
      const db = open.result;
      db.createObjectStore('offlineQueue', { keyPath: 'id', autoIncrement: true });
      db.createObjectStore('financialCache', { keyPath: 'id' });
      db.createObjectStore('produceCache', { keyPath: 'id' }).put({ id: 'old1', farmerName: 'Old Seller', farmerPhone: '+639170000000', cropName: 'Corn', category: 'Grains', quantity: 5, unit: 'kg', pricePerUnit: 20, location: 'Poblacion', createdAt: '2026-01-01' });
      db.createObjectStore('pricesCache', { keyPath: 'id' });
      db.createObjectStore('meta', { keyPath: 'key' });
    };
    open.onsuccess = () => { open.result.close(); resolve(); };
    open.onerror = () => reject(open.error);
  }));

  await page.goto('/profile'); // signing in opens the offline database, which upgrades it
  await expect(page.getByText('My community profile')).toBeVisible();

  const stored = await page.evaluate(() => new Promise<{ version: number; row: Record<string, unknown> | null }>((resolve, reject) => {
    const open = indexedDB.open('AgriConnectDB');
    open.onsuccess = () => {
      const db = open.result;
      const version = db.version;
      const get = db.transaction('produceCache').objectStore('produceCache').get('old1');
      get.onsuccess = () => { db.close(); resolve({ version, row: get.result ?? null }); };
      get.onerror = () => reject(get.error);
    };
    open.onerror = () => reject(open.error);
  }));
  expect(stored.version).toBe(50);
  expect(stored.row).not.toBeNull();
  expect(stored.row).toMatchObject({ id: 'old1', cropName: 'Corn', farmerName: 'Old Seller' });
  expect(stored.row).not.toHaveProperty('farmerPhone');
});
