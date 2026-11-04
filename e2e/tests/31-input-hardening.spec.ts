import { expect, test } from '@playwright/test';
import { API, call, place, PASSWORD } from '../helpers/api';

// What the API does with hostile request bodies. (The e2e API runs with STRICT_JSON=true, so a client that sent an extra field would
// fail every other spec: this spec is the proof that the rule bites.)

const raw = (path: string, body: string, headers: Record<string, string> = {}) =>
  fetch(`${API}/api${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json', ...headers }, body });

test('operator objects in place of strings are rejected, never run as queries', async () => {
  for (const body of [
    '{"email":{"$ne":""},"password":"anything long enough"}',
    '{"email":{"$gt":""},"password":{"$ne":""}}',
    '{"email":"a@b.co","password":{"$regex":".*"}}',
    '{"email":["a@b.co"],"password":"x"}',
  ]) {
    expect((await raw('/auth/login', body)).status, body).toBe(400);
  }
  expect((await raw('/auth/forgot-password', '{"email":{"$ne":null}}')).status).toBe(400);
});

test('a body must be one JSON value of the right size', async () => {
  expect((await raw('/auth/login', '{"email":"a@b.co","password":"x"}{"email":"c@d.co"}')).status).toBe(400);
  expect((await raw('/auth/login', '')).status).toBe(400);
  expect((await raw('/auth/login', `{"email":"${'a'.repeat(40_000)}","password":"x"}`)).status).toBe(413); // sign-in bodies are tiny
});

test('registration cannot set role, status, tenant or approval, whatever it sends', async () => {
  const p = await place('Talakag');
  const stamp = Date.now().toString(36);
  const base = { password: PASSWORD, firstName: 'Mass', lastName: 'Assign', locationCode: p.barangayCode };
  for (const extra of [{ status: 'approved' }, { isVerified: true }, { tenantId: '507f1f77bcf86cd799439011' }, { permissions: ['staff.manage'] }, { mustSetPassword: false }]) {
    const res = await call('POST', '/auth/register', { ...base, email: `mass.${stamp}.${Object.keys(extra)[0]}@e2e.test`, role: 'farmer', ...extra });
    expect(res.status, JSON.stringify(extra)).toBe(400); // the field does not exist on the request
  }
  for (const role of ['super_admin', 'tenant_admin', 'lgu_staff']) {
    const res = await call('POST', '/auth/register', { ...base, email: `role.${stamp}.${role}@e2e.test`, role });
    expect(res.status, role).toBeGreaterThanOrEqual(400);
  }
  // the honest request works and starts pending
  const ok = await call('POST', '/auth/register', { ...base, email: `ok.${stamp}@e2e.test`, role: 'farmer' });
  expect(ok.status).toBe(201);
  expect(ok.body.user.status).toBe('pending');
  expect(ok.body.token).toBe('');
});

test('a picture address must be one of our own uploads', async () => {
  const stamp = Date.now().toString(36);
  const p = await place('Talakag');
  const reg = await call('POST', '/auth/register', { email: `pic.${stamp}@e2e.test`, password: PASSWORD, role: 'farmer', firstName: 'Pic', lastName: 'Ture', locationCode: p.barangayCode });
  expect(reg.status).toBe(201);
  // pending accounts cannot sign in, so check the rule through a signed-in member of the shared state
  const { readState } = await import('../helpers/state');
  const s = readState();
  for (const url of ['javascript:alert(1)', 'https://evil.example/qr.png', '//evil.example/qr.png', 'data:text/html,<script>1</script>']) {
    const res = await call('PUT', '/users/me', { gcashQrUrl: url }, s.tokens.farmerA);
    expect(res.status, url).toBe(400);
  }
  // a public upload address is no longer accepted for a payment QR code: it must be a private picture of the person's own (see 17-payment-details)
  expect((await call('PUT', '/users/me', { gcashQrUrl: '/uploads/qr-ok.png' }, s.tokens.farmerA)).status).toBe(400);
  await call('PUT', '/users/me', { gcashQrUrl: '' }, s.tokens.farmerA);
});
