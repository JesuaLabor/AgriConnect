import { expect, test, signIn } from '../../helpers/fixtures';
import { readState } from '../../helpers/state';

// Phone app: the privacy notice changes while the app is open (the server then answers 403 privacy_consent_required to every call):
// the app shows the consent screen instead of a broken page.
test('a notice change while the phone app is open brings up the consent screen', async ({ page, context }) => {
  await signIn(context, readState().tokens.farmerA);
  const refuse = (route: import('@playwright/test').Route) => route.fulfill({ status: 403, contentType: 'application/json', body: '{"error":"privacy_consent_required"}' });
  await page.route('**/api/chat/unread-count', refuse);
  await page.route('**/api/notifications/unread-count', refuse);
  await page.route('**/api/users/me', async (route) => {
    const real = await route.fetch();
    await route.fulfill({ response: real, json: { ...(await real.json()), privacyRequired: true } });
  });
  await page.goto('/dashboard');
  await expect(page.getByRole('heading', { name: 'Please read our privacy notice' })).toBeVisible({ timeout: 20_000 });
});
