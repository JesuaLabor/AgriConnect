import { expect, test, signInAs } from '../helpers/fixtures';
import { call, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

// Chat messages are at most 2,000 characters and never empty, and a refused message is never shown as sent.

test('the server refuses empty and over-long messages, and a refused first message creates nothing', async () => {
  const s = readState();
  const staff = (await call('GET', '/users/me', undefined, s.tokens.adminA)).body.id as string;
  const made = await call('POST', '/chat/conversations', { recipientId: staff, initialMessage: 'hello' }, s.tokens.farmerA);
  expect(made.status, JSON.stringify(made.body)).toBe(200);
  const conv = made.body.id as string;
  const send = (content: string) => call('POST', `/chat/conversations/${conv}/messages`, { content }, s.tokens.farmerA);

  for (const empty of ['', '   ', '\n\n']) {
    const r = await send(empty);
    expect(r.status, JSON.stringify(empty)).toBe(400);
    expect(r.body.error).toMatch(/write a message/i);
  }
  const tooLong = await send('x'.repeat(2001));
  expect(tooLong.status).toBe(400);
  expect(tooLong.body.error).toMatch(/2000 characters/);
  expect((await send('x'.repeat(2000))).status).toBe(201);
  expect((await send('  trimmed  ')).body.content).toBe('trimmed');

  // a long first message to someone new: refused, and no conversation appears for either person
  const buyerInv = await call('POST', '/tenant/invites', { email: `chat42.${Date.now()}@e2e.test`, firstName: 'Chat', lastName: 'Forty', role: 'buyer' }, s.tokens.adminB);
  expect(buyerInv.status).toBeLessThan(300);
  const before = ((await call('GET', '/chat/conversations', undefined, s.tokens.farmerA)).body as unknown[]).length;
  const bad = await call('POST', '/chat/conversations', { recipientId: staff, initialMessage: 'y'.repeat(2001) }, s.tokens.supplierA);
  expect(bad.status).toBe(400);
  expect(((await call('GET', '/chat/conversations', undefined, s.tokens.supplierA)).body as { participantIds?: string[] }[]).some((c) => c.participantIds?.includes(staff))).toBe(false);
  expect(((await call('GET', '/chat/conversations', undefined, s.tokens.farmerA)).body as unknown[]).length).toBe(before);
});

test('the 2,000 rule counts characters: accented text and emoji are measured as the person sees them', async () => {
  const s = readState();
  const inv = await call('POST', '/tenant/invites', { email: `chat42u.${Date.now()}.${Math.floor(Math.random() * 1e6)}@e2e.test`, firstName: 'Unicode', lastName: 'Buyer', role: 'buyer' }, s.tokens.adminB);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const accepted = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  const token = accepted.body.token as string;
  const staff = (await call('GET', '/users/me', undefined, s.tokens.adminB)).body.id as string;
  const conv = (await call('POST', '/chat/conversations', { recipientId: staff }, token)).body.id as string;
  const send = (content: string) => call('POST', `/chat/conversations/${conv}/messages`, { content }, token);
  expect((await send('ñ'.repeat(2000))).status).toBe(201); // 4,000 bytes, 2,000 characters
  expect((await send('ñ'.repeat(2001))).status).toBe(400);
  expect((await send('😀'.repeat(2000))).status).toBe(201); // each emoji is one character, not two
  expect((await send('😀'.repeat(2001))).status).toBe(400);
  const got = (await call('GET', `/chat/conversations/${conv}/messages`, undefined, token)).body as { content: string }[];
  expect(got.map((m) => [...m.content].length)).toEqual([2000, 2000]); // stored whole, not cut
});

test('in the web app the message box stops at 2,000 characters, and a refused or failed message is not shown as sent', async ({ browser }) => {
  const s = readState();
  const staff = (await call('GET', '/users/me', undefined, s.tokens.adminA)).body.id as string;
  const made = await call('POST', '/chat/conversations', { recipientId: staff, initialMessage: 'hello from the farmer' }, s.tokens.farmerA);
  expect(made.status).toBe(200);

  const ctx = await browser.newContext();
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  await page.route('**/api/chat/conversations/*/messages', (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    return route.fulfill({ status: 429, contentType: 'application/json', headers: { 'Retry-After': '60', 'Access-Control-Expose-Headers': 'Retry-After' }, body: JSON.stringify({ error: 'you are sending messages too fast, please wait a moment' }) });
  });
  await page.goto('/messages');
  const box = page.getByLabel('Message', { exact: true });
  await expect(box).toBeVisible();
  await expect(box).toHaveAttribute('maxlength', '2000');
  await box.fill('this message will be refused');
  // the Send button sits fully inside the message panel (the box used to push it out of view when the details panel was open)
  const area = (await page.locator('.msg-input-area').boundingBox())!;
  const sendBtn = (await page.locator('.msg-send-btn').boundingBox())!;
  expect(sendBtn.x + sendBtn.width).toBeLessThanOrEqual(area.x + area.width);
  await box.press('Enter');
  await expect(page.getByText('Message not sent')).toBeVisible();
  await expect(page.getByText('you are sending messages too fast')).toBeVisible();
  await expect(page.getByText('Try again in about 1 minute.')).toBeVisible(); // the wait comes from the Retry-After header
  await expect(box).toHaveValue('this message will be refused'); // the text is given back
  await expect(page.getByText('Message Dispatched')).toHaveCount(0);
  await expect(page.locator('.msg-bubble', { hasText: 'this message will be refused' })).toHaveCount(0); // not in the thread (the text is still in the message box) // not in the thread as if sent

  // no connection at all: the same, with a plain reason (it used to show the message as sent)
  await page.unroute('**/api/chat/conversations/*/messages');
  await page.route('**/api/chat/conversations/*/messages', (route) => (route.request().method() === 'POST' ? route.abort('failed') : route.fallback()));
  await box.fill('sent while offline');
  await box.press('Enter');
  await expect(page.getByText('check your connection', { exact: false })).toBeVisible();
  await expect(box).toHaveValue('sent while offline');
  await expect(page.getByText('Message Dispatched')).toHaveCount(0);
  await expect(page.locator('.msg-bubble', { hasText: 'sent while offline' })).toHaveCount(0); // not in the thread (the text is still in the message box)
  await ctx.close();
});
