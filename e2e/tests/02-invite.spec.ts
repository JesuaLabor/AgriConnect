import { expect, test } from '../helpers/fixtures';
import { call, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

test.use({ storageState: { cookies: [], origins: [] } });

test('an invited person sets a password from the link and is signed in', async ({ page }) => {
  const s = readState();
  const email = `invitee.${s.run}.${Date.now().toString(36)}@e2e.test`;
  const invite = await call('POST', '/tenant/invites', { email, firstName: 'Ines', lastName: 'Invitee', role: 'farmer' }, s.tokens.adminA);
  expect([200, 201]).toContain(invite.status);

  await page.goto(invite.body.inviteLink);
  await expect(page.getByRole('heading', { name: 'Set your password' })).toBeVisible();
  await page.getByLabel('New password').fill(PASSWORD);
  await page.getByLabel('Confirm password').fill(PASSWORD);
  await page.getByLabel('I have read and accept the privacy notice').check();
  await page.getByRole('button', { name: 'Set password and sign in' }).click();
  await expect(page).toHaveURL(/\/dashboard/);

  // The single-use link is spent.
  const again = await call('POST', '/auth/accept-invite', { token: new URL(invite.body.inviteLink).searchParams.get('token'), password: PASSWORD });
  expect(again.status).toBeGreaterThanOrEqual(400);
});
