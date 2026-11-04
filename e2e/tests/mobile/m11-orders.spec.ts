import { expect, test, signIn } from '../../helpers/fixtures';
import { call, PASSWORD } from '../../helpers/api';
import { readState } from '../../helpers/state';

// The delivery-fee cycle on the phone: the farmer quotes, the buyer accepts; and a buyer cannot push an order forward by hand.
test('farmer quotes a delivery fee, buyer accepts, farmer completes', async ({ page, context }) => {
  const s = readState();
  const listing = await call('POST', '/produce/listings', { cropName: 'Quote Corn', category: 'Grains & Cereals', quantity: 50, unit: 'kg', pricePerUnit: 10, location: 'Poblacion' }, s.tokens.farmerA);
  const inv = await call('POST', '/tenant/invites', { email: `m11.${Date.now()}@e2e.test`, firstName: 'Quote', lastName: 'Buyer', role: 'buyer' }, s.tokens.adminB);
  const buyer = (await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true })).body.token as string;
  const tx = await call('POST', '/produce/transactions', { listingId: listing.body.id, quantity: 5, contactMessage: 'm11', deliveryMethod: 'delivery', deliveryAddress: 'Street 1', paymentMethod: 'cod' }, buyer);
  expect(tx.status).toBeLessThan(300);
  const id = tx.body.id as string;

  // The buyer cannot complete it by hand (the server refuses).
  expect((await call('PUT', `/produce/transactions/${id}/status`, { status: 'completed' }, buyer)).status).toBeGreaterThanOrEqual(400);

  await signIn(context, s.tokens.farmerA);
  await page.goto(`/orders/produce/${id}`);
  await page.getByRole('button', { name: 'Send delivery fee' }).click();
  await page.getByLabel('Delivery fee (₱)').fill('-5');
  await page.getByRole('button', { name: 'Send to buyer' }).click();
  await page.getByLabel('Delivery fee (₱)').fill('25');
  await page.getByRole('button', { name: 'Send to buyer' }).click();
  await expect(page.getByText('Delivery fee quoted')).toBeVisible();
  await expect(page.getByText('₱75', { exact: true })).toBeVisible(); // 5 x 10 + 25

  await signIn(context, buyer);
  await page.goto(`/orders/produce/${id}`);
  await expect(page.getByRole('button', { name: 'Send delivery fee' })).toHaveCount(0);
  await page.getByRole('button', { name: /Accept total/ }).click();
  await expect(page.getByText('Confirmed', { exact: true })).toBeVisible();
  await page.goto('/produce/orders');
  await page.getByRole('tab', { name: 'In progress' }).click();
  await expect(page.getByText('Quote Corn')).toBeVisible();

  await signIn(context, s.tokens.farmerA);
  await page.goto(`/orders/produce/${id}`);
  await page.getByRole('button', { name: 'Mark completed' }).click();
  await expect(page.getByText('Completed', { exact: true })).toBeVisible();
});

test('a stranger gets Order not found', async ({ page, context }) => {
  const s = readState();
  await signIn(context, s.tokens.adminA);
  await page.goto('/orders/produce/000000000000000000000000');
  await expect(page.getByText('Order not found')).toBeVisible();
});
