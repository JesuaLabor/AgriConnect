import { expect, test, signIn } from '../helpers/fixtures';
import { API, call, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

// The per-person chat limits as a person meets them (the stack runs with 30 messages a minute and 1 a day for members).
const NEW_PER_DAY = 5;

const METRICS_TOKEN = 'e2e-metrics-token-e2e-metrics-token-12'; // as in run-stack.mjs

/** What the API copies have counted as refused chat requests of one kind (the numbers are per copy, so add them up). */
async function limitedCount(kind: string) {
  const copies = (process.env.E2E_COPY_URLS ?? '').split(',').filter(Boolean);
  let total = 0;
  for (const url of copies.length ? copies : [API]) {
    const res = await fetch(`${url}/api/internal/metrics`, { headers: { Authorization: `Bearer ${METRICS_TOKEN}` } });
    expect(res.status, 'the metrics route must answer (METRICS_TOKEN)').toBe(200);
    const text = await res.text();
    total += Number(new RegExp(`agriconnect_chat_limited_total\\{kind="${kind}"\\} (\\d+)`).exec(text)?.[1] ?? 0);
  }
  return total;
}
test.describe.configure({ mode: 'serial' });
test.setTimeout(120_000);

let receivers: { token: string; id: string }[] | null = null;
async function receiversOf() {
  if (!receivers) { receivers = []; for (let i = 0; i < NEW_PER_DAY + 1; i++) receivers.push(await member('farmer', `rcv${i}`)); }
  return receivers;
}

async function member(role: 'buyer' | 'farmer', tag: string) {
  const s = readState();
  const email = `${tag}.${Date.now()}.${Math.floor(Math.random() * 1e6)}@e2e.test`;
  const inv = await call('POST', '/tenant/invites', { email, firstName: tag, lastName: 'Limit', role }, s.tokens.adminB);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const accepted = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  expect(accepted.status, JSON.stringify(accepted.body)).toBeLessThan(300);
  const token = accepted.body.token as string;
  const id = (await call('GET', '/users/me', undefined, token)).body.id as string;
  return { token, id };
}

const post = async (path: string, token: string, body: unknown) => {
  const res = await fetch(`${API}/api${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }, body: JSON.stringify(body) });
  let parsed: any = null;
  try { parsed = await res.json(); } catch { /* empty */ }
  return { status: res.status, retryAfter: res.headers.get('retry-after'), body: parsed };
};

/** The minute is a fixed window: do not start a burst in its last seconds, or it could be split in two. */
async function startOfMinute() {
  const wait = 60 - (Date.now() / 1000) % 60;
  if (wait < 12) await new Promise((r) => setTimeout(r, (wait + 0.5) * 1000));
}

test('thirty messages a minute, the thirty-first is refused with a wait, and the other person is not slowed down', async () => {
  const sender = await member('buyer', 'minute');
  const other = await member('farmer', 'minuteb');
  const conv = (await post('/chat/conversations', sender.token, { recipientId: other.id })).body.id as string; // opening costs no message
  const limitedBefore = await limitedCount('messages_per_minute');
  await startOfMinute();
  for (let i = 1; i <= 30; i++) {
    const r = await post(`/chat/conversations/${conv}/messages`, sender.token, { content: `message ${i}` });
    expect(r.status, `message ${i}`).toBe(201);
  }
  const refused = await post(`/chat/conversations/${conv}/messages`, sender.token, { content: 'message 31' });
  expect(refused.status).toBe(429);
  expect(refused.retryAfter).toBe('60');
  expect(await limitedCount('messages_per_minute')).toBe(limitedBefore + 1); // the pilot can see how often the limit fires
  expect(refused.body.error).toMatch(/too fast/i);
  expect((await post(`/chat/conversations/${conv}/messages`, other.token, { content: 'I am still here' })).status).toBe(201);
  const stored = (await call('GET', `/chat/conversations/${conv}/messages`, undefined, sender.token)).body as { content: string }[];
  expect(stored.some((m) => m.content === 'message 31')).toBe(false); // the refused message was not stored
  expect(stored).toHaveLength(31); // 30 + the reply
});

test('five new conversations a day for a member; the sixth is refused, existing ones and staff are not limited', async () => {
  const sender = await member('buyer', 'daily');
  const others = await receiversOf();

  await startOfMinute();
  for (let i = 0; i < NEW_PER_DAY; i++) {
    const r = await post('/chat/conversations', sender.token, { recipientId: others[i].id, initialMessage: `hello ${i}` });
    expect(r.status, `conversation ${i + 1}`).toBe(200);
  }
  const refused = await post('/chat/conversations', sender.token, { recipientId: others[NEW_PER_DAY].id, initialMessage: 'hello six' });
  expect(refused.status).toBe(429);
  expect(refused.retryAfter).toBe('86400');
  expect(refused.body.error).toMatch(/new conversations today/i);
  expect(((await call('GET', '/chat/conversations', undefined, sender.token)).body as unknown[]).length).toBe(NEW_PER_DAY); // nothing was created

  // opening a conversation that already exists is never limited
  expect((await post('/chat/conversations', sender.token, { recipientId: others[0].id })).status).toBe(200);
  // a municipal admin reaches many members: the same six people are no problem
  const s = readState();
  for (let i = 0; i < NEW_PER_DAY + 1; i++) {
    expect((await post('/chat/conversations', s.tokens.adminB, { recipientId: others[i].id, initialMessage: 'Welcome from the Office' })).status, `staff conversation ${i + 1}`).toBe(200);
  }

});

test('on a profile, Message explains the daily limit instead of opening an empty chat', async ({ browser }) => {
  const sender = await member('buyer', 'daily2');
  const others = await receiversOf();
  for (let i = 0; i < NEW_PER_DAY; i++) expect((await post('/chat/conversations', sender.token, { recipientId: others[i].id })).status).toBe(200);

  const ctx = await browser.newContext();
  await signIn(ctx, sender.token);
  const page = await ctx.newPage();
  await page.goto(`/community/profile/${others[NEW_PER_DAY].id}`);
  await page.locator('.pf-actions').getByRole('button', { name: 'Message', exact: true }).click();
  await expect(page.getByText('Could not start this chat')).toBeVisible();
  await expect(page.getByText(/new conversations today/i)).toBeVisible();
  await expect(page.getByText('Try again in about 24 hours.')).toBeVisible(); // read from the Retry-After header the server sends
  await expect(page).toHaveURL(/\/community\/profile\//); // stays where it was
  await ctx.close();
});
