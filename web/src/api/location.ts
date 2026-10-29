import { apiClient } from './index';

export type PlaceLevel = 'region' | 'province' | 'city' | 'municipality' | 'submunicipality' | 'area' | 'barangay';

/** A place of the Philippine Standard Geographic Code (served by our API from the PSA's masterlist). */
export interface Place {
  code: string;
  name: string;
  level: PlaceLevel;
  cityClass?: 'huc' | 'component' | 'independent';
  parent?: string;
  hasChildren: boolean;
}

export interface PlacePath {
  place: Place;
  path: Place[];
}

// Children are cached for the session and in localStorage under the dataset version (a new release changes the key).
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
    return null; // storage blocked or corrupt: just fetch
  }
};

const writeStored = (key: string, places: Place[]) => {
  try {
    localStorage.setItem(key, JSON.stringify(places));
  } catch {
    // quota: drop every cached list of ours and keep going without the cache
    try {
      Object.keys(localStorage).filter((k) => k.startsWith(STORE)).forEach((k) => localStorage.removeItem(k));
    } catch {
      /* ignore */
    }
  }
};

export const locationApi = {
  /** What sits directly under a place (the regions when there is no parent). */
  children: (parent = ''): Promise<Place[]> => {
    const hit = memory.get(parent);
    if (hit) return hit;
    const p = (async () => {
      const key = `${STORE}${await version()}:${parent}`;
      const stored = readStored(key);
      if (stored) return stored;
      const res = await apiClient.get<Place[]>('/api/locations', { params: parent ? { parent } : undefined });
      writeStored(key, res.data);
      return res.data;
    })();
    memory.set(parent, p);
    p.catch(() => memory.delete(parent)); // a failed load is retried next time
    return p;
  },

  search: async (q: string, opts?: { level?: PlaceLevel; parent?: string }): Promise<Place[]> =>
    (await apiClient.get<Place[]>('/api/locations/search', { params: { q, level: opts?.level, parent: opts?.parent } })).data,

  get: async (code: string): Promise<PlacePath> => (await apiClient.get<PlacePath>(`/api/locations/${code}`)).data,
};

/** The names a record stores for a chosen place, by level (a level that does not apply is empty). */
export const namesOf = (path: Place[]): { region: string; province: string; municipality: string; barangay: string } => {
  const pick = (...levels: PlaceLevel[]) => path.find((p) => levels.includes(p.level))?.name ?? '';
  return { region: pick('region'), province: pick('province'), municipality: pick('city', 'municipality'), barangay: pick('barangay') };
};
