import AxeBuilder from '@axe-core/playwright';
import { expect, test, signIn } from '../../helpers/fixtures';
import { call, PASSWORD } from '../../helpers/api';
import { readState } from '../../helpers/state';

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
const GCASH = '09175550777';

// Paying on the phone: the buyer sees the seller's GCash only because an order exists, reports a payment with a proof,
// and only the seller can say it arrived.
test('buyer reports a GCash payment with proof and the seller confirms it', async ({ page, context }) => {
  const s = readState();
  await call('PUT', '/users/me', { gcashNumber: GCASH, gcashName: 'Farmer E2E' }, s.tokens.farmerA);
  const listing = await call('POST', '/produce/listings', { cropName: 'Pay Phone Corn', category: 'Grains & Cereals', quantity: 30, unit: 'kg', pricePerUnit: 12, location: 'Poblacion' }, s.tokens.farmerA);
  const inv = await call('POST', '/tenant/invites', { email: `m12.${Date.now()}@e2e.test`, firstName: 'Pay', lastName: 'Phone', role: 'buyer' }, s.tokens.adminB);
  const buyer = (await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true })).body.token as string;

  // Before any order the listing shows only that GCash is accepted, never the number.
  await signIn(context, buyer);
  await page.goto(`/market/${listing.body.id}`);
  await expect(page.getByText('Accepts: GCash')).toBeVisible();
  await expect(page.locator('body')).not.toContainText(GCASH);

  const tx = await call('POST', '/produce/transactions', { listingId: listing.body.id, quantity: 2, contactMessage: 'm12', deliveryMethod: 'pickup', paymentMethod: 'gcash' }, buyer);
  const id = tx.body.id as string;
  // The buyer cannot say the payment arrived.
  expect((await call('PUT', `/produce/transactions/${id}/status`, { paymentStatus: 'paid' }, buyer)).status).toBeGreaterThanOrEqual(400);

  await page.goto(`/orders/produce/${id}`);
  await expect(page.getByText(GCASH)).toBeVisible(); // now there is an order
  const bad = (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()).violations
    .filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 120)}`);
  expect(bad).toEqual([]);
  await page.getByRole('button', { name: 'I have paid' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'reference' })).toBeVisible();
  await page.getByLabel('Payment reference number').fill('GC-123456');
  await page.getByLabel(/Screenshot of the payment/).setInputFiles({ name: 'proof.png', mimeType: 'image/png', buffer: PNG });
  await page.getByRole('button', { name: 'I have paid' }).click();
  await expect(page.getByText('Payment reported')).toBeVisible();
  await expect(page.getByText('GC-123456')).toBeVisible();

  await signIn(context, s.tokens.farmerA);
  await page.goto(`/orders/produce/${id}`);
  const proof = page.getByAltText('Payment proof sent by the buyer');
  await expect(proof).toBeVisible();
  await expect.poll(() => proof.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBeGreaterThan(0); // the signed link really serves the picture
  await page.getByRole('button', { name: 'Payment received' }).click();
  await page.getByRole('button', { name: 'Yes, money received' }).click();
  await expect(page.getByText('Marked as paid')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Payment received' })).toHaveCount(0);
});

test('a payment the seller did not receive can be sent again', async ({ page, context }) => {
  const s = readState();
  await call('PUT', '/users/me', { gcashNumber: GCASH, gcashName: 'Farmer E2E' }, s.tokens.farmerA);
  const listing = await call('POST', '/produce/listings', { cropName: 'Resend Corn', category: 'Grains & Cereals', quantity: 30, unit: 'kg', pricePerUnit: 12, location: 'Poblacion' }, s.tokens.farmerA);
  const inv = await call('POST', '/tenant/invites', { email: `m12b.${Date.now()}@e2e.test`, firstName: 'Re', lastName: 'Send', role: 'buyer' }, s.tokens.adminB);
  const buyer = (await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true })).body.token as string;
  const id = (await call('POST', '/produce/transactions', { listingId: listing.body.id, quantity: 1, contactMessage: 'm12b', deliveryMethod: 'pickup', paymentMethod: 'gcash' }, buyer)).body.id as string;
  expect((await call('PUT', `/produce/transactions/${id}/status`, { paymentRefNo: 'WRONG-1', paymentStatus: 'pending_verification' }, buyer)).status).toBeLessThan(300);

  await signIn(context, s.tokens.farmerA);
  await page.goto(`/orders/produce/${id}`);
  await page.getByRole('button', { name: 'Payment not received' }).click();
  await expect(page.getByText('Marked as not received')).toBeVisible();

  await signIn(context, buyer);
  await page.goto(`/orders/produce/${id}`);
  await expect(page.getByText('did not receive it')).toBeVisible();
  await page.getByLabel('Payment reference number').fill('RIGHT-2');
  await page.getByRole('button', { name: 'I have paid' }).click();
  await expect(page.getByText('Payment reported')).toBeVisible();

  await signIn(context, s.tokens.farmerA);
  await page.goto(`/orders/produce/${id}`);
  await expect(page.getByText('RIGHT-2')).toBeVisible();
  await page.getByRole('button', { name: 'Payment received' }).click();
  await page.getByRole('button', { name: 'Yes, money received' }).click();
  await expect(page.getByText('Marked as paid')).toBeVisible();
});
