import { db } from './db';

const MAX_AGE_MS = 7 * 24 * 3600 * 1000; // a saved copy older than a week is not shown

export interface Loaded<T> { data: T; savedAt: number | null } // savedAt is set only when the answer is a saved copy

/**
 * Asks the server; on success saves the answer (cleared at sign-out, like the other offline data), and when the phone is offline
 * or the request fails shows the last saved copy instead. Throws only when there is neither.
 */
export async function loadCached<T>(key: string, fetcher: () => Promise<T>, toSave?: (d: T) => unknown, refusalWins = false): Promise<Loaded<T>> {
  try {
    const data = await fetcher();
    db.apiCache.put({ key, json: JSON.stringify(toSave ? toSave(data) : data), savedAt: Date.now() }).catch(() => undefined);
    return { data, savedAt: null };
  } catch (e) {
    // a refusal the server really answered (not a timeout or rate limit) is the truth, not a reason to show an old copy
    const status = (e as { response?: { status?: number } })?.response?.status;
    if (refusalWins && status && status >= 400 && status < 500 && ![408, 425, 429].includes(status)) throw e;
    const row = await db.apiCache.get(key).catch(() => undefined);
    if (row && Date.now() - row.savedAt < MAX_AGE_MS) return { data: JSON.parse(row.json) as T, savedAt: row.savedAt };
    throw e;
  }
}
