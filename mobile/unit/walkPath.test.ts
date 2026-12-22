import test from 'node:test';
import assert from 'node:assert/strict';
import { distanceM, judgeFix, pathLengthM, signalOf, walkToCorners } from '../src/utils/walkPath.ts';
import { checkOutline, type Corner } from '../src/utils/fieldGeometry.ts';

const M = 1 / 111195; // one metre of latitude in degrees
const at = (xm: number, ym: number): Corner => [125.1 + xm * M, 8.1 + ym * M];

test('distance is in metres', () => assert.ok(Math.abs(distanceM(at(0, 0), at(0, 100)) - 100) < 0.5));
test('a poor fix is weak, a short step is ignored, a good move is taken', () => {
  assert.equal(judgeFix(null, { lng: 125, lat: 8, accuracy: 30 }), 'weak');
  assert.equal(judgeFix(null, { lng: 125, lat: 8, accuracy: Number.NaN }), 'weak');
  assert.equal(judgeFix(null, { lng: 125, lat: 8, accuracy: 15 }), 'take');
  const a = at(0, 0), b = at(0, 4), c = at(0, 5.5);
  assert.equal(judgeFix(a, { lng: b[0], lat: b[1], accuracy: 5 }), 'near');
  assert.equal(judgeFix(a, { lng: c[0], lat: c[1], accuracy: 5 }), 'take');
});
test('signal words', () => { assert.equal(signalOf(5), 'good'); assert.equal(signalOf(12), 'fair'); assert.equal(signalOf(40), 'weak'); });
test('a walked square becomes four corners and a valid outline; the return to the start is dropped', () => {
  const path: Corner[] = [];
  for (const [x, y, dx, dy] of [[0, 0, 1, 0], [100, 0, 0, 1], [100, 100, -1, 0], [0, 100, 0, -1]] as const) for (let i = 0; i < 100; i += 6) path.push(at(x + dx * i, y + dy * i));
  path.push(at(0, 1));
  const corners = walkToCorners(path);
  assert.ok(corners.length >= 4 && corners.length <= 6, String(corners.length));
  const r = checkOutline(corners);
  assert.ok(r.ok && Math.abs(r.areaHa - 1) < 0.1, JSON.stringify(r));
});
test('never more than 100 corners', () => {
  const path: Corner[] = [];
  for (let i = 0; i < 600; i++) { const a = (i / 600) * Math.PI * 2; path.push(at(100 + 100 * Math.cos(a) + (i % 2) * 2.5, 100 + 100 * Math.sin(a))); }
  assert.ok(walkToCorners(path).length <= 100);
});
test('a crossing walk is refused by the normal checks', () => {
  const r = checkOutline(walkToCorners([at(0, 0), at(100, 100), at(100, 0), at(0, 100)]));
  assert.equal(r.ok, false);
});
test('path length adds the steps', () => assert.ok(Math.abs(pathLengthM([at(0, 0), at(0, 10), at(10, 10)]) - 20) < 0.5));

// 50 m square walked with a fix every ~5 m; `from` is where the walk starts along the perimeter (metres)
const squareFrom = (from: number): Corner[] => {
  const at4 = (d: number): Corner => { const t = ((d % 200) + 200) % 200, side = Math.floor(t / 50), u = t % 50; return [at(u, 0), at(50, u), at(50 - u, 50), at(0, 50 - u)][side]; };
  const out: Corner[] = [];
  for (let d = from; d <= from + 200; d += 5) out.push(at4(d));
  return out;
};
test('a square walked from a corner and back to it is exactly 4 corners', () => assert.equal(walkToCorners(squareFrom(0)).length, 4));
test('a square walked from the middle of an edge is 4 corners', () => assert.equal(walkToCorners(squareFrom(25)).length, 4));
test('a walk that stops 5 m short of the start still gives 4 corners', () => assert.equal(walkToCorners(squareFrom(0).slice(0, -1)).length, 4));
