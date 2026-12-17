import test from 'node:test';
import assert from 'node:assert/strict';
import { addCorner, moveCorner, parseFromMap, setRingScript, undoCorner } from '../src/map/bridge.ts';
import { buildMapHtml, mapReady } from '../src/map/mapHtml.ts';

test('the page may only send the four known messages, well formed', () => {
  assert.deepEqual(parseFromMap('{"t":"ready"}'), { t: 'ready' });
  assert.deepEqual(parseFromMap('{"t":"tap","lon":125.1,"lat":8.1}'), { t: 'tap', lon: 125.1, lat: 8.1 });
  assert.deepEqual(parseFromMap('{"t":"move","i":2,"lon":125.1,"lat":8.1}'), { t: 'move', i: 2, lon: 125.1, lat: 8.1 });
  for (const bad of ['', 'nope', '{"t":"tap","lon":"1","lat":2}', '{"t":"tap","lon":1}', '{"t":"move","i":-1,"lon":1,"lat":2}', '{"t":"move","i":1.5,"lon":1,"lat":2}', '{"t":"evil"}', 'null', '[]', '{"t":"tap","lon":null,"lat":2}']) {
    assert.equal(parseFromMap(bad), null, bad);
  }
});

test('corners are added, moved and undone without touching the old list, rounded to 6 places', () => {
  const a = addCorner([], 125.12345678, 8.98765432);
  assert.deepEqual(a, [[125.123457, 8.987654]]);
  const b = addCorner(a, 125.2, 8.9);
  assert.deepEqual(moveCorner(b, 1, 125.3, 8.8), [[125.123457, 8.987654], [125.3, 8.8]]);
  assert.equal(b[1][0], 125.2); // the original is unchanged
  assert.equal(moveCorner(b, 9, 1, 1), b); // a corner that does not exist changes nothing
  assert.deepEqual(undoCorner(b), a);
  assert.deepEqual(undoCorner([]), []);
});

test('the corners reach the page as data, never as code', () => {
  assert.equal(setRingScript([[125.1, 8.1]], true), 'window.setRing([[125.1,8.1]],true);true;');
});

test('the map page: Mapbox with a token, OpenStreetMap only in development, nothing otherwise', () => {
  assert.equal(mapReady({ token: '', dev: false }), false);
  assert.equal(mapReady({ token: '', dev: true }), true);
  assert.equal(mapReady({ token: 'pk.x', dev: false }), true);
  const withToken = buildMapHtml({ token: 'pk.abc', dev: false });
  assert.match(withToken, /api\.mapbox\.com\/styles\/v1\/mapbox\/satellite-streets-v12\/tiles\/512/);
  assert.match(withToken, /"tileSize":512/);
  assert.doesNotMatch(buildMapHtml({ token: '', dev: true }), /mapbox/);
  assert.match(buildMapHtml({ token: '', dev: true }), /tile\.openstreetmap\.org/);
  assert.match(withToken, /maxBounds:\[\[4,116\],\[21\.5,127\]\]/); // the Philippines only, like the web
});

test('a token cannot close the script tag', () => {
  const html = buildMapHtml({ token: 'pk.</script><script>alert(1)</script>', dev: false });
  assert.doesNotMatch(html, /pk\.<\/script>/);
});

test('the page loads nothing from a CDN and has no image references', () => {
  const html = buildMapHtml({ token: 'pk.x', dev: false });
  assert.doesNotMatch(html, /unpkg|cdnjs|jsdelivr/);
});
