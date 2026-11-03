import { expect, test } from '@playwright/test';
import { call, freshCode, PASSWORD, totpCode } from '../../helpers/api';
import { readState } from '../../helpers/state';

// Two-step sign-in on the phone. A member who turned it on (on the web) answers a code sheet after the password; staff whose role
// requires it set it up on the phone. Secrets are read from the page / the API and codes are made like an authenticator app would.
test.describe.configure({ mode: 'serial' });

let farmerEmail = '';
let farmerSecret = '';
let farmerStep = 0;

test('a farmer with two-step sign-in answers a code on the phone', async ({ page }) => {
  const s = readState();
  farmerEmail = `mobile.mfa.${s.run}@e2e.test`;
  const inv = await call('POST', '/tenant/invites', { email: farmerEmail, firstName: 'Mina', lastName: 'Mobile', role: 'farmer' }, s.tokens.adminA);
  const acc = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD });
  expect(acc.body.token).toBeTruthy(); // members are not required to use it
  // she turns it on (a member's own choice, made on the web app)
  const setup = await call('POST', '/auth/mfa/setup', undefined, acc.body.token);
  farmerSecret = setup.body.secret;
  farmerStep = Math.floor(Date.now() / 30_000);
  expect((await call('POST', '/auth/mfa/enable', { code: totpCode(farmerSecret) }, acc.body.token)).status).toBe(200);

  await page.goto('/login');
  await page.locator('#login-email').fill(farmerEmail);
  await page.locator('#login-password').fill(PASSWORD);
  await page.getByRole('button', { name: 'Sign in' }).click();
  const sheet = page.getByRole('dialog', { name: 'Two-step sign-in' });
  await expect(sheet).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem('agriconnect_token'))).toBeNull();

  await sheet.getByLabel('Authentication code').fill('000000');
  await sheet.getByRole('button', { name: 'Verify and sign in' }).click();
  await expect(sheet.getByText('that code is not correct')).toBeVisible();

  await sheet.getByLabel('Authentication code').fill(freshCode(farmerSecret, farmerStep).code);
  await sheet.getByRole('button', { name: 'Verify and sign in' }).click();
  await expect(page).toHaveURL(/\/dashboard/);
  expect(await page.evaluate(() => localStorage.getItem('agriconnect_token'))).toBeNull(); // the session is in memory and the cookie, never in storage
});

test('staff whose role requires it set it up on the phone', async ({ page }) => {
  const s = readState();
  const made = await call('POST', '/tenant/staff', { email: `mobile.approver.${s.run}@e2e.test`, firstName: 'Ana', lastName: 'Phone', preset: 'approver' }, s.tokens.adminA);
  expect([200, 201]).toContain(made.status);
  const token = new URL(made.body.inviteLink).searchParams.get('token')!;

  await page.goto(`/accept-invite?token=${token}`);
  await page.getByLabel('New password').fill(PASSWORD);
  await page.getByLabel('Confirm password').fill(PASSWORD);
  await page.getByLabel('I have read and accept the privacy notice').check();
  await page.getByRole('button', { name: 'Set password and sign in' }).click();

  const sheet = page.getByRole('dialog', { name: 'Set up two-step sign-in' });
  await expect(sheet).toBeVisible();
  const secret = (await sheet.getByText(/^Key:/).locator('code').innerText()).trim();
  await sheet.getByLabel('Authentication code').fill(totpCode(secret));
  await sheet.getByRole('button', { name: 'Turn on' }).click();

  const codes = page.getByRole('dialog', { name: 'Save your recovery codes' });
  await expect(codes.getByRole('list', { name: 'Recovery codes' }).getByRole('listitem')).toHaveCount(10);
  await codes.getByRole('button', { name: /I saved them/ }).click();
  await expect(page).toHaveURL(/\/dashboard/);
});
