import { expect, test } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState } from '../helpers/state';

// A 12-character password is easy to mistype on a phone: the screens where a person chooses one have a show/hide button.

test('registering: the password can be shown and hidden, and the button is labelled and big enough to tap', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto('/register');
  const field = page.locator('#reg-password');
  await field.fill('Sunrise-Harvest-2026');
  const eye = page.getByRole('button', { name: 'Show password' });
  await expect(eye).toBeVisible();
  await expect(field).toHaveAttribute('type', 'password');
  const box = await eye.boundingBox();
  expect(box!.width).toBeGreaterThanOrEqual(44);
  expect(box!.height).toBeGreaterThanOrEqual(44);
  await eye.click();
  await expect(field).toHaveAttribute('type', 'text');
  await expect(field).toHaveValue('Sunrise-Harvest-2026'); // what was typed is kept
  const hide = page.getByRole('button', { name: 'Hide password' });
  await expect(hide).toHaveAttribute('aria-pressed', 'true');
  await hide.focus();
  await page.keyboard.press('Enter'); // keyboard works too
  await expect(field).toHaveAttribute('type', 'password');
});

test('accepting an invitation: both password fields have their own show/hide button', async ({ page }) => {
  const s = readState();
  const inv = await call('POST', '/tenant/invites', { email: `eye.${Date.now()}@e2e.test`, firstName: 'Eye', lastName: 'Test', role: 'buyer' }, s.tokens.adminB);
  const link = new URL(inv.body.inviteLink);
  await page.goto(`${link.pathname}${link.search}`);
  for (const id of ['#invite-password', '#invite-confirm']) {
    const input = page.locator(id);
    await input.fill('Sunrise-Harvest-2026');
    await input.locator('xpath=..').getByRole('button', { name: 'Show password' }).click();
    await expect(input).toHaveAttribute('type', 'text');
  }
});
