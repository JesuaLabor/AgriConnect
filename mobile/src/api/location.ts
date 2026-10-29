import { apiClient } from './index';

export type PlaceLevel = 'region' | 'province' | 'city' | 'municipality' | 'submunicipality' | 'area' | 'barangay';

/** A place of the Philippine Standard Geographic Code (served by our API). */
export interface Place {
  code: string;
  name: string;
  level: PlaceLevel;
  cityClass?: 'huc' | 'component' | 'independent';
  parent?: string;
  hasChildren: boolean;
}

// Lists are kept for the session and in localStorage under the dataset version, so a place picked once (and the user's
// own area, which is fetched when they sign in) keeps working without a connection.
const memory = new Map<string, Promise<Place[]>>();
let versionPromise: Promise<string> | null = null;
const STORE = 'psgc:';

const version = (): Promise<string> => {
  versionPromise ??= apiClient.get<{ version: string }>('/api/locations/version').then((r) => r.data.version).catch(() => 'unknown');
  return versionPromise;
};

const readStored = (key: string): Place[] | null => {
  try {
    const raw = localStorage.getItem(key);
    return raw ? (JSON.parse(raw) as Place[]) : null;
  } catch {
    return null;
  }
};

const writeStored = (key: string, places: Place[]) => {
  try {
    localStorage.setItem(key, JSON.stringify(places));
  } catch {
    try {
      Object.keys(localStorage).filter((k) => k.startsWith(STORE)).forEach((k) => localStorage.removeItem(k));
    } catch {
      /* ignore */
    }
  }
};

/** What sits directly under a place (the regions when there is no parent). */
export const placeChildren = (parent = ''): Promise<Place[]> => {
  const hit = memory.get(parent);
  if (hit) return hit;
  const p = (async () => {
    // Offline: the version cannot be fetched, so fall back to whatever list was stored for this parent.
    const v = await version();
    const key = `${STORE}${v}:${parent}`;
    const stored = readStored(key);
    if (stored) return stored;
    const res = await apiClient.get<Place[]>('/api/locations', { params: parent ? { parent } : undefined });
    writeStored(key, res.data);
    return res.data;
  })();
  memory.set(parent, p);
  p.catch(() => memory.delete(parent));
  return p;
};

/** The names a record stores for a chosen place, by level (a level that does not apply is empty). */
export const namesOf = (path: Place[]): { region: string; province: string; municipality: string; barangay: string } => {
  const pick = (...levels: PlaceLevel[]) => path.find((p) => levels.includes(p.level))?.name ?? '';
  return { region: pick('region'), province: pick('province'), municipality: pick('city', 'municipality'), barangay: pick('barangay') };
};

/** Fetches the lists a person's own place needs (regions down to their barangays) so profile and registration work offline. */
export const prefetchOwnArea = async (codes: { regionCode?: string; provinceCode?: string; municipalityCode?: string }): Promise<void> => {
  try {
    await placeChildren('');
    for (const code of [codes.regionCode, codes.provinceCode, codes.municipalityCode]) {
      if (code) await placeChildren(code);
    }
  } catch {
    /* a convenience: the pickers load on demand when online */
  }
};
