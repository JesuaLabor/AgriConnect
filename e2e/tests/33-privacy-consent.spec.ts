import { expect, test } from '../helpers/fixtures';
import { call, PASSWORD, WEB } from '../helpers/api';
import { readState } from '../helpers/state';

// The privacy notice: it must be accepted to sign up or to accept an invitation, and it is readable by anyone.
const stamp = Date.now().toString(36);

test('the notice is public and has a version', async () => {
  const r = await call('GET', '/privacy');
  expect(r.status).toBe(200);
  expect(r.body.version).toBeGreaterThanOrEqual(1);
  expect(r.body.text).toContain('# Your rights');
});

test('signing up needs the privacy notice accepted', async () => {
  const s = readState();
  const base = { password: PASSWORD, role: 'farmer', firstName: 'Priv', lastName: 'Acy', locationCode: s.tenants.A.barangayCode };
  const refused = await call('POST', '/auth/register', { ...base, email: `priv1.${stamp}@e2e.test`, acceptPrivacy: false });
  expect(refused.status).toBe(400);
  expect(refused.body.error).toContain('privacy notice');
  const ok = await call('POST', '/auth/register', { ...base, email: `priv2.${stamp}@e2e.test` }); // the helper sends acceptPrivacy: true
  expect(ok.status).toBe(201);
});

test('accepting an invitation needs the privacy notice accepted, and an account that did is not asked again', async () => {
  const s = readState();
  const inv = await call('POST', '/tenant/invites', { email: `priv3.${stamp}@e2e.test`, firstName: 'Inv', lastName: 'Ited', role: 'buyer' }, s.tokens.adminA);
  const token = new URL(inv.body.inviteLink).searchParams.get('token');
  expect((await call('POST', '/auth/accept-invite', { token, password: PASSWORD, acceptPrivacy: false })).status).toBe(400);
  const accepted = await call('POST', '/auth/accept-invite', { token, password: PASSWORD });
  expect(accepted.status).toBe(200);
  expect(accepted.body.user.privacyRequired).toBeFalsy();
  // the person works normally, and accepting again is harmless
  expect((await call('GET', '/produce/listings', undefined, accepted.body.token)).status).toBe(200);
  expect((await call('POST', '/privacy/accept', undefined, accepted.body.token)).status).toBe(200);
});

test('the notice page can be read without signing in', async ({ page }) => {
  await page.goto(`${WEB}/privacy`);
  await expect(page.getByRole('heading', { name: 'Privacy notice', level: 1 })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Your rights' })).toBeVisible();
});

test('a member can download their data and ask for deletion; the closed account says so', async () => {
  const s = readState();
  const email = `gone.${stamp}@e2e.test`;
  const reg = await call('POST', '/auth/register', { email, password: PASSWORD, role: 'farmer', firstName: 'Go', lastName: 'Ne', locationCode: s.tenants.A.barangayCode });
  expect(reg.status).toBe(201);
  // pending accounts cannot use the API yet: the municipality approves first
  expect((await call('PUT', `/admin/users/${reg.body.user.id}/approve`, undefined, s.tokens.adminA)).status).toBe(200);
  const login = await call('POST', '/auth/login', { email, password: PASSWORD });
  expect(login.status).toBe(200);
  const token = login.body.token as string;

  const res = await fetch(`${process.env.E2E_API_URL ?? 'http://localhost:8091'}/api/me/export`, { headers: { Authorization: `Bearer ${token}` } });
  expect(res.status).toBe(200);
  expect(res.headers.get('content-type')).toContain('zip');
  expect((await res.arrayBuffer()).byteLength).toBeGreaterThan(100);

  expect((await call('POST', '/me/delete-request', { password: 'not the password' }, token)).status).toBe(400);
  expect((await call('POST', '/me/delete-request', { password: PASSWORD }, token)).status).toBe(200);
  const after = await call('POST', '/auth/login', { email, password: PASSWORD });
  expect(after.status).toBe(403);
  expect(after.body.error).toContain('will be deleted on');
  // the old session no longer works
  expect((await call('GET', '/users/me', undefined, token)).status).toBe(401);
  // staff cannot use the self-service route
  expect((await call('POST', '/me/delete-request', { password: PASSWORD }, s.tokens.adminA)).status).toBe(409);
});

test('a server fault shows its reference so it can be found in the log', async ({ page }) => {
  await page.route('**/api/auth/login', (route) =>
    route.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ error: 'something went wrong on our side; please try again', requestId: 'abc123def456' }) }));
  await page.goto(`${WEB}/login`);
  await page.getByLabel(/email/i).first().fill('someone@example.test');
  await page.getByLabel(/password/i).first().fill('Whatever-Password-1');
  await page.getByRole('button', { name: /sign in/i }).first().click();
  await expect(page.getByText('(reference abc123def456)')).toBeVisible();
});

test("a conversation id that is missing, not an id, or other people's all answer 404", async () => {
  const s = readState();
  const adminAId = (await call('GET', '/users/me', undefined, s.tokens.adminA)).body.id as string;
  const made = await call('POST', '/chat/conversations', { recipientId: adminAId, initialMessage: 'hello from a farmer' }, s.tokens.farmerA);
  expect(made.status, JSON.stringify(made.body)).toBeLessThan(300);
  const convId = made.body.id as string;
  for (const id of ['000000000000000000000000', 'zzz', convId]) {
    const token = id === convId ? s.tokens.adminB : s.tokens.farmerA; // the real conversation, asked for by a stranger from another municipality
    for (const path of [`/chat/conversations/${id}`, `/chat/conversations/${id}/messages`]) {
      expect((await call('GET', path, undefined, token)).status, path).toBe(404);
    }
    expect((await call('POST', `/chat/conversations/${id}/messages`, { content: 'hi' }, token)).status, `POST ${id}`).toBe(404);
    expect((await call('PUT', `/chat/conversations/${id}/read`, undefined, token)).status, `PUT ${id}`).toBe(404);
  }
  // the participants still read it
  expect((await call('GET', `/chat/conversations/${convId}/messages`, undefined, s.tokens.adminA)).status).toBe(200);
});
