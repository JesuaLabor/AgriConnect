import { expect, test } from '@playwright/test';
import { API, call, freshCode, PASSWORD, totpCode } from '../helpers/api';
import { readState } from '../helpers/state';

// Two-step sign-in, walked through for real: an invited approver must set it up, then signs in with a code, then with a recovery code.
// No test hook exists on the server; the secret is read from the page and the codes are made like an authenticator app would.
test.describe.configure({ mode: 'serial' });

let email = '';
let secret = '';
let lastStep = 0;
let recoveryCodes: string[] = [];

test('an invited approver sets a password, then must set up two-step sign-in', async ({ page }) => {
  const s = readState();
  email = `approver.${s.run}@e2e.test`;
  const made = await call('POST', '/tenant/staff', { email, firstName: 'Ada', lastName: 'Approver', preset: 'approver' }, s.tokens.adminA);
  expect([200, 201]).toContain(made.status);

  await page.goto(made.body.inviteLink);
  await page.getByLabel('New password').fill(PASSWORD);
  await page.getByLabel('Confirm password').fill(PASSWORD);
  await page.getByLabel('I have read and accept the privacy notice').check();
  await page.getByRole('button', { name: 'Set password and sign in' }).click();

  const dialog = page.getByRole('dialog', { name: 'Set up two-step sign-in' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('img', { name: /QR code/ })).toBeVisible();
  secret = (await dialog.getByText(/^Key:/).locator('code').innerText()).trim();
  expect(secret).toMatch(/^[A-Z2-7]{16,}$/);
  expect(await page.evaluate(() => localStorage.getItem('agriconnect_token'))).toBeNull(); // no session before the second step

  await dialog.getByLabel('Authentication code').fill('000000');
  await dialog.getByRole('button', { name: 'Turn on' }).click();
  await expect(dialog.getByText('that code is not correct')).toBeVisible();

  lastStep = Math.floor(Date.now() / 30_000);
  await dialog.getByLabel('Authentication code').fill(totpCode(secret));
  await dialog.getByRole('button', { name: 'Turn on' }).click();

  const codes = page.getByRole('dialog', { name: 'Save your recovery codes' });
  await expect(codes).toBeVisible();
  recoveryCodes = await codes.getByRole('list', { name: 'Recovery codes' }).getByRole('listitem').allInnerTexts();
  expect(recoveryCodes).toHaveLength(10);
  await codes.getByRole('button', { name: /I saved them/ }).click();
  await expect(page).toHaveURL(/\/dashboard/);
  expect(await page.evaluate(() => localStorage.getItem('agriconnect_token'))).toBeNull(); // the session is in memory and the cookie, never in storage
});

test('signing in needs the password and then a code; a used code is refused', async ({ page }) => {
  await page.goto('/login');
  await page.locator('#login-email').fill(email);
  await page.locator('#login-password').fill(PASSWORD);
  await page.locator('#login-submit').click();

  const dialog = page.getByRole('dialog', { name: 'Two-step sign-in' });
  await expect(dialog).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem('agriconnect_token'))).toBeNull();

  // the code that enrolled this account is already spent
  await dialog.getByLabel('Authentication code').fill(totpCode(secret, lastStep - Math.floor(Date.now() / 30_000)));
  await dialog.getByRole('button', { name: 'Verify and sign in' }).click();
  await expect(dialog.getByText('that code is not correct')).toBeVisible();

  const next = freshCode(secret, lastStep);
  await dialog.getByLabel('Authentication code').fill(next.code);
  await dialog.getByRole('button', { name: 'Verify and sign in' }).click();
  await expect(page).toHaveURL(/\/dashboard/);
});

test('a recovery code signs in once', async ({ page }) => {
  const signIn = async (code: string) => {
    await page.goto('/login');
    await page.evaluate(() => localStorage.clear());
    await page.locator('#login-email').fill(email);
    await page.locator('#login-password').fill(PASSWORD);
    await page.locator('#login-submit').click();
    const dialog = page.getByRole('dialog', { name: 'Two-step sign-in' });
    await dialog.getByRole('button', { name: /use a recovery code/ }).click();
    await dialog.getByLabel('Recovery code').fill(code);
    await dialog.getByRole('button', { name: 'Verify and sign in' }).click();
    return dialog;
  };
  await signIn(recoveryCodes[0]);
  await expect(page).toHaveURL(/\/dashboard/);

  const again = await signIn(recoveryCodes[0]);
  await expect(again.getByText('that code is not correct')).toBeVisible();
  await expect(page).toHaveURL(/\/login/);
});

test('the half-finished sign-in tokens open nothing else', async () => {
  const s = readState();
  // a challenge: the account above has two-step sign-in on
  const first = await call('POST', '/auth/login', { email, password: PASSWORD });
  expect(first.status).toBe(200);
  expect(first.body).toMatchObject({ mfaRequired: true, token: '' });
  // an enrollment token: a second approver who has set a password but not two-step sign-in
  const made = await call('POST', '/tenant/staff', { email: `approver2.${s.run}@e2e.test`, firstName: 'Bo', lastName: 'Approver', preset: 'approver' }, s.tokens.adminA);
  const accepted = await call('POST', '/auth/accept-invite', { token: new URL(made.body.inviteLink).searchParams.get('token'), password: PASSWORD });
  expect(accepted.body).toMatchObject({ enrollmentRequired: true, token: '' });

  for (const [name, token] of [['challenge', first.body.challengeToken], ['enrollment', accepted.body.enrollmentToken]]) {
    for (const path of ['/users/me', '/tenant/me', '/notifications', '/lgu/dashboard']) {
      const res = await fetch(`${API}/api${path}`, { headers: { Authorization: `Bearer ${token}` } });
      expect(res.status, `${name} token on ${path}`).toBe(401);
    }
  }
  // the enrollment token does work on the enrollment routes, and a challenge token does not
  const status = await fetch(`${API}/api/auth/mfa/status`, { headers: { Authorization: `Bearer ${accepted.body.enrollmentToken}` } });
  expect(status.status).toBe(200);
  expect(await status.json()).toMatchObject({ enabled: false, required: true });
  const wrong = await fetch(`${API}/api/auth/mfa/status`, { headers: { Authorization: `Bearer ${first.body.challengeToken}` } });
  expect(wrong.status).toBe(401);
});
