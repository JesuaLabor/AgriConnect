import { expect, test } from '../helpers/fixtures';
import { API, call, place } from '../helpers/api';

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
    ['short1', /at least 12/],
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
