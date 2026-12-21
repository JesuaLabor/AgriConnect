// Copy of packages/shared/src/utils/fieldGeometry.ts (mobile/ does not import packages/shared). Parity test: mobile/unit/fieldGeometry.test.ts
// The drawing screen's copy of the server's outline rules (backend/internal/fieldreport/field.go). Both are tested
// against the same cases (backend/internal/fieldreport/testdata/polygons.json); the server decides, this only
// saves the farmer a wait. A corner is [longitude, latitude].
export type Corner = [number, number];

export const MIN_CORNERS = 3;
export const MAX_CORNERS = 100;
export const MIN_AREA_HA = 0.05;
export const MAX_AREA_HA = 50;
const MAX_SPAN_METERS = 3000;
const BOX = { minLon: 116, maxLon: 127, minLat: 4, maxLat: 21.5 };

export type OutlineCheck = { ok: true; areaHa: number } | { ok: false; error: string; areaHa?: number };

type XY = [number, number];

// Snyder's series for a northern UTM zone, the same as the server's.
function utm(lon: number, lat: number, zone: number): XY {
  const a = 6378137.0;
  const f = 1 / 298.257223563;
  const k0 = 0.9996;
  const e2 = f * (2 - f);
  const ep2 = e2 / (1 - e2);
  const lon0 = ((zone * 6 - 183) * Math.PI) / 180;
  const phi = (lat * Math.PI) / 180;
  const lam = (lon * Math.PI) / 180;
  const n = a / Math.sqrt(1 - e2 * Math.sin(phi) ** 2);
  const t = Math.tan(phi) ** 2;
  const c = ep2 * Math.cos(phi) ** 2;
  const aa = (lam - lon0) * Math.cos(phi);
  const m =
    a *
    ((1 - e2 / 4 - (3 * e2 * e2) / 64 - (5 * e2 ** 3) / 256) * phi -
      ((3 * e2) / 8 + (3 * e2 * e2) / 32 + (45 * e2 ** 3) / 1024) * Math.sin(2 * phi) +
      ((15 * e2 * e2) / 256 + (45 * e2 ** 3) / 1024) * Math.sin(4 * phi) -
      ((35 * e2 ** 3) / 3072) * Math.sin(6 * phi));
  const x = k0 * n * (aa + ((1 - t + c) * aa ** 3) / 6 + ((5 - 18 * t + t * t + 72 * c - 58 * ep2) * aa ** 5) / 120) + 500000;
  const y =
    k0 *
    (m + n * Math.tan(phi) * ((aa * aa) / 2 + ((5 - t + 9 * c + 4 * c * c) * aa ** 4) / 24 + ((61 - 58 * t + t * t + 600 * c - 330 * ep2) * aa ** 6) / 720));
  return [x, y];
}

const orient = (a: XY, b: XY, c: XY) => (b[0] - a[0]) * (c[1] - a[1]) - (b[1] - a[1]) * (c[0] - a[0]);
const onSegment = (a: XY, b: XY, c: XY) =>
  Math.min(a[0], b[0]) <= c[0] && c[0] <= Math.max(a[0], b[0]) && Math.min(a[1], b[1]) <= c[1] && c[1] <= Math.max(a[1], b[1]);

function segmentsTouch(a: XY, b: XY, c: XY, d: XY): boolean {
  const o1 = orient(a, b, c);
  const o2 = orient(a, b, d);
  const o3 = orient(c, d, a);
  const o4 = orient(c, d, b);
  if (((o1 > 0 && o2 < 0) || (o1 < 0 && o2 > 0)) && ((o3 > 0 && o4 < 0) || (o3 < 0 && o4 > 0))) return true;
  return (o1 === 0 && onSegment(a, b, c)) || (o2 === 0 && onSegment(a, b, d)) || (o3 === 0 && onSegment(c, d, a)) || (o4 === 0 && onSegment(c, d, b));
}

function crosses(p: XY[]): boolean {
  const n = p.length;
  for (let i = 0; i < n; i++) {
    for (let j = i + 1; j < n; j++) {
      if (j === i + 1 || (i === 0 && j === n - 1)) continue; // neighbours share a corner
      if (segmentsTouch(p[i], p[(i + 1) % n], p[j], p[(j + 1) % n])) return true;
    }
  }
  return false;
}

// Checks an outline in the server's order and with its wording. Corners are numbered, never printed as coordinates.
export function checkOutline(input: Corner[]): OutlineCheck {
  let ring = input;
  const last = ring.length - 1;
  if (ring.length > 1 && ring[0][0] === ring[last][0] && ring[0][1] === ring[last][1]) ring = ring.slice(0, -1);
  if (ring.length < MIN_CORNERS) return { ok: false, error: `draw at least ${MIN_CORNERS} corners` };
  if (ring.length > MAX_CORNERS) return { ok: false, error: `a field can have at most ${MAX_CORNERS} corners` };
  let sumLon = 0;
  for (let i = 0; i < ring.length; i++) {
    const [lon, lat] = ring[i];
    if (!Number.isFinite(lon) || !Number.isFinite(lat)) return { ok: false, error: `corner ${i + 1} is not a place on the map` };
    if (lon < BOX.minLon || lon > BOX.maxLon || lat < BOX.minLat || lat > BOX.maxLat) return { ok: false, error: `corner ${i + 1} is outside the Philippines` };
    if (i > 0 && lon === ring[i - 1][0] && lat === ring[i - 1][1]) return { ok: false, error: `corners ${i} and ${i + 1} are in the same spot` };
    sumLon += lon;
  }
  const zone = Math.floor((sumLon / ring.length + 180) / 6) + 1;
  const xy = ring.map(([lon, lat]) => utm(lon, lat, zone));
  const xs = xy.map((p) => p[0]);
  const ys = xy.map((p) => p[1]);
  if (Math.hypot(Math.max(...xs) - Math.min(...xs), Math.max(...ys) - Math.min(...ys)) > MAX_SPAN_METERS) {
    return { ok: false, error: `the field is too long: it must fit within about ${MAX_SPAN_METERS} m` };
  }
  if (crosses(xy)) return { ok: false, error: 'the outline crosses itself: redraw it so its lines do not cross' };
  let area = 0;
  for (let i = 0; i < xy.length; i++) {
    const j = (i + 1) % xy.length;
    area += xy[i][0] * xy[j][1] - xy[j][0] * xy[i][1];
  }
  const areaHa = Math.abs(area) / 2 / 10000;
  if (areaHa < MIN_AREA_HA) return { ok: false, error: `the field is smaller than ${MIN_AREA_HA} ha`, areaHa };
  if (areaHa > MAX_AREA_HA) return { ok: false, error: `the field is larger than ${MAX_AREA_HA} ha`, areaHa };
  return { ok: true, areaHa };
}

// The same drawing as the farmer sees it while still drawing: a rough area with no rule applied (for the live "ha" label).
export function roughAreaHa(input: Corner[]): number {
  if (input.length < 3) return 0;
  const zone = Math.floor((input.reduce((s, c) => s + c[0], 0) / input.length + 180) / 6) + 1;
  const xy = input.map(([lon, lat]) => utm(lon, lat, zone));
  let area = 0;
  for (let i = 0; i < xy.length; i++) {
    const j = (i + 1) % xy.length;
    area += xy[i][0] * xy[j][1] - xy[j][0] * xy[i][1];
  }
  return Math.abs(area) / 2 / 10000;
}
