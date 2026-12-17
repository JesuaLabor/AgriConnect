// The messages between the app and the map page (a WebView). Pure code, so it is tested without a phone.
import type { Corner } from '@agri/shared/utils/fieldGeometry';

export type FromMap =
  | { t: 'ready' }
  | { t: 'tap'; lon: number; lat: number }
  | { t: 'move'; i: number; lon: number; lat: number }
  | { t: 'budget' };

const num = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);

/** Reads what the page sent; anything unexpected is dropped (the page is our own, but a message is still data, never trusted). */
export function parseFromMap(raw: string): FromMap | null {
  let m: unknown;
  try { m = JSON.parse(raw); } catch { return null; }
  if (!m || typeof m !== 'object') return null;
  const o = m as Record<string, unknown>;
  if (o.t === 'ready' || o.t === 'budget') return { t: o.t };
  if (o.t === 'tap' && num(o.lon) && num(o.lat)) return { t: 'tap', lon: o.lon, lat: o.lat };
  if (o.t === 'move' && Number.isInteger(o.i) && (o.i as number) >= 0 && num(o.lon) && num(o.lat)) return { t: 'move', i: o.i as number, lon: o.lon, lat: o.lat };
  return null;
}

/** Corners with a tap added, moved or removed (the last one, undo). Longitude and latitude are rounded to 6 places (about 10 cm). */
export const round6 = (n: number) => Math.round(n * 1e6) / 1e6;
export const addCorner = (c: Corner[], lon: number, lat: number): Corner[] => [...c, [round6(lon), round6(lat)]];
export const moveCorner = (c: Corner[], i: number, lon: number, lat: number): Corner[] => (i < c.length ? c.map((p, k): Corner => (k === i ? [round6(lon), round6(lat)] : p)) : c);
export const undoCorner = (c: Corner[]): Corner[] => c.slice(0, -1);

/** The script that sends the corners to the page (the page defines window.setRing). JSON.stringify keeps the data from becoming code. */
export const setRingScript = (ring: Corner[], editable: boolean): string => `window.setRing(${JSON.stringify(ring)},${editable});true;`;
