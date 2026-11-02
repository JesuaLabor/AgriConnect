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
