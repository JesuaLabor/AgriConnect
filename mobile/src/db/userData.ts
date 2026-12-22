import { db } from './db';

const OWNER_KEY = 'ownerId';

// localStorage keys that hold one person's data: the saved community feeds and the supply cart. (The place lists, "psgc:", are public.)
const PERSONAL_LOCAL_KEYS = [/^agri_feed:/, /^agriconnect_mobile_supply_cart$/];

/**
 * Removes everything the phone keeps for the person who was signed in: the offline queue and caches (Dexie), saved feeds and cart,
 * and every cached API answer in Cache Storage (the app's own files stay). Called on sign-out and when a
 * different person signs in.
 */
export async function clearUserData(): Promise<void> {
  try {
    await Promise.all([db.offlineQueue.clear(), db.financialCache.clear(), db.produceCache.clear(), db.pricesCache.clear(), db.apiCache.clear(), db.farmDrafts.clear(), db.meta.clear()]);
  } catch (e) {
    console.error('Could not clear the offline database:', e);
  }
  try {
    Object.keys(localStorage).filter((k) => PERSONAL_LOCAL_KEYS.some((re) => re.test(k))).forEach((k) => localStorage.removeItem(k));
  } catch { /* storage blocked */ }
  try {
    // everything except the app itself (the precached shell); older installs still have an "api-cache" and a "google-fonts-cache"
    if ('caches' in window) await Promise.all((await caches.keys()).filter((k) => !k.startsWith('workbox-precache')).map((k) => caches.delete(k)));
  } catch { /* no Cache Storage */ }
}

/**
 * Called when a person has signed in. Offline work left by the same person (their session ended while it was queued) stays
 * and is sent now; anything left by somebody else is erased first.
 */
export async function adoptUser(userId: string): Promise<void> {
  try {
    const owner = (await db.meta.get(OWNER_KEY))?.value;
    if (owner && owner !== userId) await clearUserData();
    await db.meta.put({ key: OWNER_KEY, value: userId });
  } catch (e) {
    console.error('Could not record the owner of the offline data:', e);
  }
}
