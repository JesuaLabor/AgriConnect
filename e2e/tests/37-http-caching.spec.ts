import { expect, test } from '../helpers/fixtures';
import { API, call } from '../helpers/api';
import { readState } from '../helpers/state';

// Phase 1.4 of SCALING_PLAN.md: answers that are the same for everyone are revalidated with an ETag (and compressed); anything about a
// person is never kept. And the community feed is a page, not the whole table.

test('a public list carries an ETag, answers 304 when nothing changed, and is compressed', async () => {
  const first = await fetch(`${API}/api/crops`);
  expect(first.status).toBe(200);
  const etag = first.headers.get('etag');
  expect(etag).toMatch(/^W\/"[0-9a-f]{32}"$/);
  expect(first.headers.get('cache-control')).toBe('public, max-age=0, s-maxage=15, must-revalidate');
  expect(first.headers.get('content-encoding')).toBe('gzip');
  expect(first.headers.get('vary')).toContain('Accept-Encoding');
  expect(Array.isArray(await first.json())).toBe(true); // the compressed body is still the JSON list

  const again = await fetch(`${API}/api/crops`, { headers: { 'If-None-Match': etag! } });
  expect(again.status).toBe(304);
  expect((await again.text()).length).toBe(0);

  const changed = await fetch(`${API}/api/crops`, { headers: { 'If-None-Match': 'W/"0123456789abcdef0123456789abcdef"' } });
  expect(changed.status).toBe(200);

  // an error is never cached
  const missing = await fetch(`${API}/api/produce/listings/000000000000000000000000`);
  expect(missing.status).toBeGreaterThanOrEqual(400);
  expect(missing.headers.get('etag')).toBeNull();
  expect(missing.headers.get('cache-control')).toBe('no-store');
});

test('answers about a person are never stored by a browser or a proxy', async () => {
  const s = readState();
  for (const path of ['/notifications', '/notifications/unread-count', '/users/me', '/produce/transactions', '/supply/orders', '/chat/conversations', '/chat/unread-count', '/auth/sessions']) {
    const res = await fetch(`${API}/api${path}`, { headers: { Authorization: `Bearer ${s.tokens.farmerA}` } });
    expect(res.status, path).toBe(200);
    expect(res.headers.get('cache-control'), path).toBe('no-store');
    expect(res.headers.get('etag'), path).toBeNull();
  }
  // the optional-sign-in feed is personal too (own reactions, no blocked people)
  const feed = await fetch(`${API}/api/community/posts?limit=1`, { headers: { Authorization: `Bearer ${s.tokens.farmerA}` } });
  expect(feed.headers.get('cache-control')).toBe('no-store');
});

test('the community feed is a page: limit, before, and a cap', async () => {
  const s = readState();
  const tag = `paging-${Date.now()}`;
  for (let i = 0; i < 3; i++) {
    const r = await call('POST', '/community/posts', { title: `${tag} ${i}`, body: `${tag} body ${i}`, category: 'general' }, s.tokens.farmerA);
    expect(r.status).toBe(201);
  }
  const page1 = await call<any[]>('GET', '/community/posts?limit=2', undefined, s.tokens.farmerA);
  expect(page1.status).toBe(200);
  expect(page1.body).toHaveLength(2);
  const page2 = await call<any[]>('GET', `/community/posts?limit=2&before=${page1.body[1].id}`, undefined, s.tokens.farmerA);
  expect(page2.status).toBe(200);
  expect(page2.body.length).toBeGreaterThan(0);
  const ids = [...page1.body, ...page2.body].map((p) => p.id);
  expect(new Set(ids).size).toBe(ids.length); // no post twice
  expect(page1.body[0].title).toContain(tag); // newest first
  // compared as dates: the server trims trailing zeros of the fraction, so the strings do not sort as times
  expect(page2.body.every((p) => new Date(p.createdAt).getTime() <= new Date(page1.body[1].createdAt).getTime())).toBe(true);

  expect((await call('GET', '/community/posts?limit=2&before=nope', undefined, s.tokens.farmerA)).status).toBe(400);
  const all = await call<any[]>('GET', '/community/posts?limit=100000', undefined, s.tokens.farmerA);
  expect(all.body.length).toBeLessThanOrEqual(100);
  const none = await call<any[]>('GET', '/community/posts', undefined, s.tokens.farmerA);
  expect(none.body.length).toBeLessThanOrEqual(100);
});
