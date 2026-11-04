import AxeBuilder from '@axe-core/playwright';
import { expect, test, signIn } from '../../helpers/fixtures';
import { call, PASSWORD } from '../../helpers/api';
import { readState } from '../../helpers/state';

test('a buyer messages a farmer from a crop; the farmer sees it unread, reads it and answers', async ({ page, context }) => {
  const s = readState();
  const listing = await call('POST', '/produce/listings', { cropName: 'Chat Corn', category: 'Grains & Cereals', quantity: 20, unit: 'kg', pricePerUnit: 11, location: 'Poblacion' }, s.tokens.farmerA);
  const inv = await call('POST', '/tenant/invites', { email: `m13.${Date.now()}@e2e.test`, firstName: 'Chat', lastName: 'Buyer', role: 'buyer' }, s.tokens.adminB);
  const buyer = (await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true })).body.token as string;

  await signIn(context, buyer);
  await page.goto(`/market/${listing.body.id}`);
  await page.getByRole('button', { name: 'Message the farmer' }).click();
  await expect(page).toHaveURL(/\/messages\/[0-9a-f]{24}$/);
  await expect(page.getByText('About: Chat Corn')).toBeVisible();
  await page.getByLabel('Message', { exact: true }).fill('Is it still fresh?');
  await page.getByRole('button', { name: 'Send' }).click();
  await expect(page.getByRole('log').getByText('Is it still fresh?')).toBeVisible();
  const bad = (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()).violations
    .filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 120)}`);
  expect(bad).toEqual([]);

  await signIn(context, s.tokens.farmerA);
  await page.goto('/dashboard');
  await expect(page.getByRole('button', { name: /^Chat, \d+ unread$/ })).toBeVisible();
  await page.getByRole('button', { name: /^Chat/ }).click();
  await page.getByRole('link', { name: /Chat Buyer.*Is it still fresh/ }).click();
  await expect(page.getByRole('log').getByText('Is it still fresh?')).toBeVisible();
  await page.getByLabel('Message', { exact: true }).fill('Yes, harvested today.');
  await page.getByRole('button', { name: 'Send' }).click();
  await expect(page.getByRole('log').getByText('Yes, harvested today.')).toBeVisible();
  await page.goto('/messages');
  await expect(page.getByRole('button', { name: /^Chat, \d+ unread$/ })).toHaveCount(0); // reading cleared it
});

test('the platform admin is refused a chat about a listing', async () => {
  const s = readState();
  const listing = await call('POST', '/produce/listings', { cropName: 'Refuse Corn', category: 'Grains & Cereals', quantity: 5, unit: 'kg', pricePerUnit: 5, location: 'Poblacion' }, s.tokens.farmerA);
  const farmer = (await call('GET', '/users/me', undefined, s.tokens.farmerA)).body.id;
  const r = await call('POST', '/chat/conversations', { recipientId: farmer, context: { type: 'produce', referenceId: listing.body.id, title: 'x' } }, s.tokens.super);
  expect(r.status).toBeGreaterThanOrEqual(400);
});
