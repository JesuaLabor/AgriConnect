// Pure helpers for "Walk the edge": which GPS fixes to keep, how far, and how to turn the walk into corners. The path never leaves the phone.
import { MAX_CORNERS, type Corner } from './fieldGeometry.ts';

export const MIN_STEP_M = 5;
export const MAX_ACCURACY_M = 15;
export const SIMPLIFY_M = 2;
const R = 6371008.8;

export interface Fix { lng: number; lat: number; accuracy: number }

/** Distance in metres between two [lng, lat] points. */
export function distanceM(a: Corner, b: Corner): number {
  const rad = Math.PI / 180;
  const dLat = (b[1] - a[1]) * rad, dLng = (b[0] - a[0]) * rad;
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(a[1] * rad) * Math.cos(b[1] * rad) * Math.sin(dLng / 2) ** 2;
  return 2 * R * Math.asin(Math.min(1, Math.sqrt(h)));
}

export const pathLengthM = (p: Corner[]): number => p.reduce((s, c, i) => (i ? s + distanceM(p[i - 1], c) : 0), 0);

/** 'weak' = too inaccurate (say so), 'near' = has not moved enough (ignore), 'take' = record it. */
export function judgeFix(last: Corner | null, fix: Fix): 'take' | 'weak' | 'near' {
  if (!(fix.accuracy <= MAX_ACCURACY_M)) return 'weak';
  if (last && distanceM(last, [fix.lng, fix.lat]) < MIN_STEP_M) return 'near';
  return 'take';
}

export const signalOf = (accuracy: number): 'good' | 'fair' | 'weak' => (accuracy <= 8 ? 'good' : accuracy <= MAX_ACCURACY_M ? 'fair' : 'weak');

/** Douglas-Peucker on a flat local projection (metres). */
function dp(p: Corner[], tol: number): Corner[] {
  if (p.length < 3) return p;
  const lat0 = p[0][1] * Math.PI / 180;
  const xy = p.map((c) => [c[0] * Math.cos(lat0) * 111320, c[1] * 110574] as const);
  const keep = new Array(p.length).fill(false);
  keep[0] = keep[p.length - 1] = true;
  const stack: [number, number][] = [[0, p.length - 1]];
  while (stack.length) {
    const [s, e] = stack.pop()!;
    const [ax, ay] = xy[s], [bx, by] = xy[e];
    const len = Math.hypot(bx - ax, by - ay);
    let far = -1, worst = tol;
    for (let i = s + 1; i < e; i++) {
      const d = len === 0 ? Math.hypot(xy[i][0] - ax, xy[i][1] - ay) : Math.abs((bx - ax) * (ay - xy[i][1]) - (ax - xy[i][0]) * (by - ay)) / len;
      if (d > worst) { worst = d; far = i; }
    }
    if (far >= 0) { keep[far] = true; stack.push([s, far], [far, e]); }
  }
  return p.filter((_, i) => keep[i]);
}

/** Turns a walk into the corners to edit: no end point on top of the start, simplified at 2 m, at most 100 corners (the server's limit). */
export function walkToCorners(path: Corner[]): Corner[] {
  let p = path.slice();
  while (p.length > 3 && distanceM(p[0], p[p.length - 1]) < MIN_STEP_M) p.pop(); // walked back to the start: the ring closes itself
  let tol = SIMPLIFY_M;
  let out = ring(p, tol);
  while (out.length > MAX_CORNERS) { tol *= 1.5; out = ring(p, tol); }
  return out;
}

/** Simplifies the walk as a closed ring: an open line always keeps its last point, which sits just short of the first corner. */
function ring(p: Corner[], tol: number): Corner[] {
  const q = dp([...p, p[0]], tol).slice(0, -1);
  if (q.length > 3 && dp([q[q.length - 1], q[0], q[1]], tol).length < 3) q.shift(); // the walk began in the middle of an edge
  return q;
}
