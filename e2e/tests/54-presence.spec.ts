import { expect, test, signInAs } from '../helpers/fixtures';
import { API, call } from '../helpers/api';
import { readState } from '../helpers/state';

// The green "online" dot: a person is online while their app has the live-event stream open. Any signed-in member may ask about up to 50
// people; a block either way, the Platform Admin and junk ids never show; nothing is remembered once the stream closes.
test.describe.configure({ mode: 'serial' });
test.setTimeout(120_000);

async function openStream(token: string): Promise<() => void> {
  const stop = new AbortController();
  const res = await fetch(`${API}/api/events`, { headers: { Authorization: `Bearer ${token}` }, signal: stop.signal });
  expect(res.status).toBe(200);
  await res.body!.getReader().read(); // the stream is open once it has said "ready"
  return () => stop.abort();
}
const onlineAmong = async (asker: string, ids: string[]) => ((await call('GET', `/presence?ids=${ids.join(',')}`, undefined, asker)).body.online ?? []) as string[];

let farmerId = '';
let supplierId = '';

test('who is online: open stream = online, closed = gone', async () => {
  const s = readState();
  farmerId = (await call('GET', '/users/me', undefined, s.tokens.farmerA)).body.id;
  supplierId = (await call('GET', '/users/me', undefined, s.tokens.supplierA)).body.id;
  expect(await onlineAmong(s.tokens.supplierA, [farmerId])).toEqual([]);
  const close = await openStream(s.tokens.farmerA);
  await expect.poll(() => onlineAmong(s.tokens.supplierA, [farmerId]), { timeout: 15_000 }).toEqual([farmerId]);
  close();
  await expect.poll(() => onlineAmong(s.tokens.supplierA, [farmerId]), { timeout: 15_000 }).toEqual([]); // nothing is remembered
});

test('a block hides the person; the Platform Admin and junk ids never show', async () => {
  const s = readState();
  const closeFarmer = await openStream(s.tokens.farmerA);
  const closeAdmin = await openStream(s.tokens.super);
  const adminId = (await call('GET', '/users/me', undefined, s.tokens.super)).body.id;
  await expect.poll(() => onlineAmong(s.tokens.supplierA, [farmerId]), { timeout: 15_000 }).toEqual([farmerId]);
  expect(await onlineAmong(s.tokens.supplierA, [adminId, 'not-an-id', farmerId, farmerId])).toEqual([farmerId]); // a repeat and junk are ignored

  expect((await call('POST', `/community/blocks/${supplierId}`, undefined, s.tokens.farmerA)).status).toBe(204);
  expect(await onlineAmong(s.tokens.supplierA, [farmerId]), 'the blocked person cannot see me').toEqual([]);
  expect((await call('DELETE', `/community/blocks/${supplierId}`, undefined, s.tokens.farmerA)).status).toBeLessThan(300);
  expect(await onlineAmong(s.tokens.supplierA, [farmerId])).toEqual([farmerId]);
  closeFarmer();
  closeAdmin();
});

test('the rules of the question: 50 people at most, and a session is needed', async () => {
  const s = readState();
  const ids = Array.from({ length: 51 }, () => farmerId);
  expect((await call('GET', `/presence?ids=${ids.join(',')}`, undefined, s.tokens.supplierA)).status).toBe(400);
  expect((await call('GET', `/presence?ids=${farmerId}`, undefined, '')).status).toBe(401);
});

test('Messages shows the green dot while the other person has the app open, and removes it when they leave', async ({ browser }) => {
  const s = readState();
  await call('POST', '/chat/conversations', { recipientId: farmerId }, s.tokens.supplierA);
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  await signInAs(ctx, 'supplierA');
  const page = await ctx.newPage();
  const close = await openStream(s.tokens.farmerA);
  await page.goto('/messages');
  const dot = page.getByRole('img', { name: 'Online' });
  await expect(dot.first()).toBeVisible({ timeout: 20_000 });
  close();
  await expect(dot).toHaveCount(0, { timeout: 60_000 }); // the next 30 s check
  await ctx.close();
});

test('the dot also shows on the post page and in Find people', async ({ browser }) => {
  const s = readState();
  const post = (await call('POST', '/community/posts', { body: `Presence post ${Date.now().toString(36)}`, category: 'general' }, s.tokens.farmerA)).body;
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  await signInAs(ctx, 'supplierA');
  const page = await ctx.newPage();
  const close = await openStream(s.tokens.farmerA);

  await page.goto(`/community/posts/${post.id}`);
  await expect(page.getByRole('img', { name: 'Online' }).first()).toBeVisible({ timeout: 20_000 });

  await page.goto('/community');
  await page.getByRole('button', { name: /Find people/ }).click();
  await page.getByRole('searchbox').or(page.getByPlaceholder(/name/i)).first().fill('Farmer');
  const row = page.getByRole('dialog').getByRole('link', { name: /Farmer E2E/ }).first(); // inside the Find people window, not the feed behind it
  await expect(row).toBeVisible({ timeout: 15_000 });
  await expect(row.getByRole('img', { name: 'Online' })).toBeVisible({ timeout: 20_000 });
  if (process.env.CAPTURE) await page.screenshot({ path: `${process.env.CAPTURE}/presence-find.png` });
  close();
  await ctx.close();
});
