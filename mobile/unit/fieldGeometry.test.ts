// Parity: runs the PHONE copy of the outline rules over the server's own cases (backend/internal/fieldreport/testdata/polygons.json).
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { checkOutline, MAX_CORNERS, roughAreaHa, type Corner } from '../src/utils/fieldGeometry.ts';

// The very cases the server's Go tests use, so the drawing screen and the API refuse the same outlines.
const file = JSON.parse(readFileSync(new URL('../../backend/internal/fieldreport/testdata/polygons.json', import.meta.url), 'utf8')) as {
  cases: { name: string; ring: Corner[]; areaHa?: number; tolerance?: number; error?: string }[];
};

for (const c of file.cases) {
  test(`outline: ${c.name}`, () => {
    const r = checkOutline(c.ring);
    if (c.error) {
      assert.equal(r.ok, false);
      if (!r.ok) {
        assert.ok(r.error.includes(c.error), `${r.error} should contain ${c.error}`);
        for (const [lon, lat] of c.ring) assert.ok(!r.error.includes(String(lon)) && !r.error.includes(String(lat)), 'a refusal never prints a coordinate');
      }
      return;
    }
    assert.equal(r.ok, true);
    if (r.ok) assert.ok(Math.abs(r.areaHa - (c.areaHa ?? 0)) <= (c.tolerance ?? 0), `area ${r.areaHa}`);
  });
}

test('100 corners are allowed and 101 are not', () => {
  const ring = (n: number): Corner[] => Array.from({ length: n }, (_, i) => [125.08 + 0.0004 * Math.cos((2 * Math.PI * i) / n), 7.9 + 0.0004 * Math.sin((2 * Math.PI * i) / n)]);
  assert.equal(checkOutline(ring(MAX_CORNERS)).ok, true);
  const r = checkOutline(ring(MAX_CORNERS + 1));
  assert.equal(r.ok, false);
});

test('NaN and Infinity are not places', () => {
  assert.equal(checkOutline([[NaN, 7.9], [125.1, 7.9], [125.1, 7.91]]).ok, false);
  assert.equal(checkOutline([[125.08, Infinity], [125.1, 7.9], [125.1, 7.91]]).ok, false);
});

test('the live area works before the outline is valid', () => {
  assert.ok(Math.abs(roughAreaHa([[125.08, 7.9], [125.0809, 7.9], [125.0809, 7.9009]]) - 0.5) < 0.05);
  assert.equal(roughAreaHa([[125.08, 7.9], [125.0809, 7.9]]), 0);
});
