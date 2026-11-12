import { expect, test, signIn } from '../../helpers/fixtures';
import { call } from '../../helpers/api';
import { readState } from '../../helpers/state';

// On the phone, a message the server refuses, or one sent without a connection, is never shown as sent and the text stays in the box.
test('a refused or offline message stays in the box with a plain reason, and the box fits 2,000 characters', async ({ page, context }) => {
  const s = readState();
  const staff = (await call('GET', '/users/me', undefined, s.tokens.adminA)).body.id as string;
  const conv = (await call('POST', '/chat/conversations', { recipientId: staff, initialMessage: 'hello from the phone' }, s.tokens.farmerA)).body.id as string;

  await signIn(context, s.tokens.farmerA);
  await page.route('**/api/chat/conversations/*/messages', (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    return route.fulfill({ status: 429, contentType: 'application/json', headers: { 'Retry-After': '60', 'Access-Control-Expose-Headers': 'Retry-After' }, body: JSON.stringify({ error: 'you are sending messages too fast, please wait a moment' }) });
  });
  await page.goto(`/messages/${conv}`);
  const box = page.getByLabel('Message', { exact: true });
  await expect(box).toHaveAttribute('maxlength', '2000');
  await box.fill('this message will be refused');
  await page.getByRole('button', { name: 'Send' }).click();
  await expect(page.getByRole('status').getByText('you are sending messages too fast, please wait a moment. Try again in about 1 minute.')).toBeVisible();
  await expect(box).toHaveValue('this message will be refused');
  await expect(page.getByRole('log').getByText('this message will be refused')).toHaveCount(0);

  // no connection: the box is switched off and says why
  await context.setOffline(true);
  await expect(box).toBeDisabled();
  await expect(box).toHaveAttribute('placeholder', 'Offline: connect to send');
  await context.setOffline(false);
  await expect(box).toBeEnabled();

  // a thousand emoji fit (each counts 2 in the box, the server counts 1) and go through
  await page.unroute('**/api/chat/conversations/*/messages');
  await box.fill('😀'.repeat(1000));
  await page.getByRole('button', { name: 'Send' }).click();
  await expect(box).toHaveValue('');
  await expect(page.getByRole('log').getByText('😀'.repeat(1000))).toBeVisible();
});
