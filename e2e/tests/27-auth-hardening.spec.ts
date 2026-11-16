import { expect, test } from '../helpers/fixtures';
import { API, call, place } from '../helpers/api';
import { readState } from '../helpers/state';

const login = (email: string, password: string, headers: Record<string, string> = {}) =>
  fetch(`${API}/api/auth/login`, { method: 'POST', headers: { 'Content-Type': 'application/json', ...headers }, body: JSON.stringify({ email, password }) });

test('five wrong passwords lock the account; a forged X-Forwarded-For does not help', async () => {
  const email = `nobody.${Date.now().toString(36)}@e2e.test`;
  for (let i = 0; i < 5; i++) {
    const res = await login(email, 'definitely not the password', { 'X-Forwarded-For': `203.0.113.${i + 1}` });
    expect(res.status).toBe(401);
  }
  const locked = await login(email, 'definitely not the password', { 'X-Forwarded-For': '198.51.100.99' });
  expect(locked.status).toBe(429);
  expect(Number(locked.headers.get('Retry-After'))).toBeGreaterThan(0);
});

test('registration refuses short, personal and over-long passwords', async () => {
  const p = await place('Talakag');
  const base = { role: 'farmer', firstName: 'Mariel', lastName: 'Santos', locationCode: p.barangayCode };
  const email = `pw.${Date.now().toString(36)}@e2e.test`;
  for (const [password, hint] of [
    ['short1', /at least 8/],
    ['seven77', /at least 8/],
    ['my mariel is here', /name or e-mail/],
    [`x${'y'.repeat(80)}`, /72 bytes/],
  ] as const) {
    const res = await call('POST', '/auth/register', { ...base, email, password });
    expect(res.status, password).toBe(400);
    expect(res.body.error).toMatch(hint);
  }
  const ok = await call('POST', '/auth/register', { ...base, email, password: 'a long enough phrase' });
  expect(ok.status).toBe(201);
});

test('a farmer may use 8 characters, staff need 12', async () => {
  const s = readState();
  const p = await place('Talakag');
  const eight = await call('POST', '/auth/register', { role: 'buyer', firstName: 'Brenda', lastName: 'Lopez', locationCode: p.barangayCode, email: `pw8.${Date.now().toString(36)}@e2e.test`, password: 'tomatoes' });
  expect(eight.status, JSON.stringify(eight.body)).toBe(201); // eight characters: fine for a member

  const inv = await call('POST', '/tenant/staff', { email: `pwstaff.${Date.now().toString(36)}@e2e.test`, firstName: 'Stan', lastName: 'Reyes', permissions: ['prices.record'] }, s.tokens.adminB);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const accept = (password: string) => call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password, acceptPrivacy: true });
  const short = await accept('tomatoes'); // the same eight characters are not enough for staff, and the link is not burnt by the refusal
  expect(short.status).toBe(400);
  expect(short.body.error).toMatch(/at least 12/);
  const long = await accept('a long enough phrase');
  expect(long.status, JSON.stringify(long.body)).toBeLessThan(300);
});
