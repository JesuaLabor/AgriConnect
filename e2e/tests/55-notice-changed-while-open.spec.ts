import { expect, test, signInAs } from '../helpers/fixtures';

// The privacy notice changes while someone has the app open: the server refuses every call with 403 privacy_consent_required.
// The app must then show the consent page (it used to stay on a broken screen until the person reloaded).
test('a notice change while the app is open brings up the consent page', async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  await page.route('**/api/notifications/unread-count', (route) => route.fulfill({ status: 403, contentType: 'application/json', body: '{"error":"privacy_consent_required"}' }));
  await page.route('**/api/users/me', async (route) => {
    const real = await route.fetch();
    await route.fulfill({ response: real, json: { ...(await real.json()), privacyRequired: true } }); // what the server says after the notice changed
  });
  await page.goto('/dashboard');
  await expect(page.getByRole('heading', { name: 'Please read our privacy notice' })).toBeVisible({ timeout: 15_000 });
  await ctx.close();
});
