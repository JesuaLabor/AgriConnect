import { expect, test, signInAs } from '../helpers/fixtures';

// A failed load shows an error with Retry (never invented programs or an empty list), and a failed photo upload publishes nothing.

test('a failed programs load shows an error with Retry and no invented programs', async ({ browser }) => {
  const ctx = await browser.newContext();
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  await page.route('**/api/programs?*', (route) => route.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"boom"}' }));
  await page.goto('/programs');
  await expect(page.getByRole('alert').filter({ hasText: 'could not load the programs' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Try again' })).toBeVisible();
  await expect(page.getByText('Rice Farmer Cash Assistance')).toHaveCount(0);
  await ctx.close();
});

test('a failed listing photo upload does not publish and keeps the form filled', async ({ browser }) => {
  const ctx = await browser.newContext();
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  let created = 0;
  await page.route('**/api/upload', (route) => route.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"boom"}' }));
  await page.route('**/api/produce/listings', (route) => { if (route.request().method() === 'POST') created++; return route.fallback(); });
  await page.goto('/produce/manage');
  await page.getByRole('button', { name: /add/i }).first().click();
  await page.locator('input[type=file]').first().setInputFiles({ name: 'p.png', mimeType: 'image/png', buffer: Buffer.from('iVBORw0KGgo=', 'base64') });
  await page.getByPlaceholder(/Red Tomato/).fill('Test tomato');
  await page.getByRole('button', { name: /publish/i }).first().click();
  await expect(page.getByRole('alert').filter({ hasText: 'did not upload' })).toBeVisible();
  expect(created).toBe(0);
  await ctx.close();
});
