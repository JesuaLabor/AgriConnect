import { expect, test } from '../helpers/fixtures';
import { PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

// Phase 3 of SCALING_PLAN.md: with two API copies sharing Redis, what one copy learns reaches the other. Runs only under E2E_COPIES=2
// (E2E_COPY_URLS lists the copies); the rest of the suite runs through a round-robin proxy over the same two copies.
const copies = (process.env.E2E_COPY_URLS ?? '').split(',').filter(Boolean);
test.skip(copies.length < 2, 'needs E2E_COPIES=2');
const [A, B] = copies;

async function call(base: string, method: string, path: string, body?: unknown, token?: string) {
  const res = await fetch(`${base}/api${path}`, {
    method,
    headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  let parsed: any = null;
  try { parsed = await res.json(); } catch { /* empty body */ }
  return { status: res.status, body: parsed };
}

test('a session revoked on copy A is refused by copy B within two seconds', async () => {
  const s = readState();
  const email = `two.${Date.now()}@e2e.test`;
  const inv = await call(A, 'POST', '/tenant/invites', { email, firstName: 'Two', lastName: 'Copies', role: 'buyer' }, s.tokens.adminB);
  const first = await call(A, 'POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  const token1 = first.body.token as string;
  const second = await call(A, 'POST', '/auth/login', { email, password: PASSWORD });
  const token2 = second.body.token as string;
  expect(token2, JSON.stringify(second.body)).toBeTruthy();

  // copy B sees the first session as good (and now caches that for 15 s)
  expect((await call(B, 'GET', '/users/me', undefined, token1)).status).toBe(200);
  // the second device signs the first one out, on copy A
  expect((await call(A, 'POST', '/auth/sessions/revoke-others', {}, token2)).status).toBeLessThan(300);

  const start = Date.now();
  let status = 200;
  while (Date.now() - start < 2000 && status === 200) {
    status = (await call(B, 'GET', '/users/me', undefined, token1)).status;
    if (status === 200) await new Promise((r) => setTimeout(r, 100));
  }
  expect(status, 'copy B still served a revoked session').toBe(401);
  expect(Date.now() - start).toBeLessThan(2000); // the 15 s cache lifetime alone would not manage this
  expect((await call(B, 'GET', '/users/me', undefined, token2)).status).toBe(200); // the session that stayed is untouched
});

test('a message sent through copy A reaches a stream open on copy B', async () => {
  const s = readState();
  const ctrl = new AbortController();
  const res = await fetch(`${B}/api/events`, { headers: { Authorization: `Bearer ${s.tokens.adminA}` }, signal: ctrl.signal });
  expect(res.status).toBe(200);
  const reader = res.body!.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  const next = async (ms: number): Promise<string | null> => {
    const deadline = Date.now() + ms;
    for (;;) {
      const cut = buffer.indexOf('\n\n');
      if (cut >= 0) {
        const block = buffer.slice(0, cut);
        buffer = buffer.slice(cut + 2);
        const name = /^event: (.*)$/m.exec(block)?.[1];
        if (name) return `${name} ${/^data: (.*)$/m.exec(block)?.[1] ?? ''}`;
        continue;
      }
      const left = deadline - Date.now();
      if (left <= 0) return null;
      const chunk = await Promise.race([reader.read(), new Promise<null>((r) => setTimeout(() => r(null), left))]);
      if (chunk === null || chunk.done) return null;
      buffer += decoder.decode(chunk.value, { stream: true });
    }
  };
  try {
    expect(await next(3000)).toMatch(/^ready/);
    const adminId = (await call(A, 'GET', '/users/me', undefined, s.tokens.adminA)).body.id as string;
    const made = await call(A, 'POST', '/chat/conversations', { recipientId: adminId, initialMessage: 'across copies' }, s.tokens.farmerA);
    expect(made.status, JSON.stringify(made.body)).toBeLessThan(300);
    expect(await next(3000)).toContain('"kind":"chat_message"');
  } finally {
    ctrl.abort();
  }
});

test('a rate limit counts hits on both copies together', async () => {
  const s = readState();
  // the audit export allows 5 a minute per client; the hits alternate between the copies, so only a shared count can refuse the sixth
  const statuses: number[] = [];
  for (let i = 0; i < 6; i++) statuses.push((await call(i % 2 === 0 ? A : B, 'GET', '/audit-logs/export', undefined, s.tokens.adminA)).status);
  expect(statuses.slice(0, 5).every((x) => x !== 429), statuses.join(',')).toBe(true);
  expect(statuses[5], statuses.join(',')).toBe(429);
});
