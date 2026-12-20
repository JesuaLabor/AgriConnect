import { expect, test, signIn } from '../../helpers/fixtures';
import { call, PASSWORD } from '../../helpers/api';
import { readState } from '../../helpers/state';

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');

async function setup() {
  const s = readState();
  const product = await call('POST', '/supply/products', { name: `Plow ${Date.now()}`, category: 'tools', description: 'A plow.', price: 100, stockQuantity: 50, unit: 'piece', location: 'Valencia' }, s.tokens.supplierA);
  expect(product.status).toBeLessThan(300);
  const inv = await call('POST', '/tenant/invites', { email: `m15.${Date.now()}.${Math.random().toString(36).slice(2, 6)}@e2e.test`, firstName: 'Supply', lastName: 'Buyer', role: 'buyer' }, s.tokens.adminB);
  const buyer = (await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true })).body.token as string;
  return { s, product: product.body, buyer };
}
const order = async (buyer: string, productId: string, extra: Record<string, unknown>) =>
  (await call('POST', '/supply/orders', { items: [{ productId, quantity: 2 }], ...extra }, buyer)).body.id as string;

test('a buyer orders supplies in the phone checkout, the supplier quotes the delivery, the buyer accepts', async ({ page, context }) => {
  const { s, product, buyer } = await setup();
  await signIn(context, buyer);
  await page.goto(`/store/${product.id}`);
  await page.getByRole('button', { name: 'Increase quantity' }).click();
  await page.getByRole('button', { name: 'Add to Cart' }).click();
  await page.getByRole('button', { name: /^Cart, 2 items$/ }).click();
  await expect(page.getByRole('group', { name: 'Fulfillment' }).getByRole('button', { name: 'Delivery' })).toHaveAttribute('aria-pressed', 'true');
  await page.getByLabel('Delivery address').fill('Purok 3, Valencia');
  await expect(page.getByRole('radio', { name: /Cash on Delivery/ })).toHaveAttribute('aria-checked', 'true');
  await page.getByRole('button', { name: /Place Order/ }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Order placed' })).toBeVisible();

  await page.goto('/supply/orders');
  await page.getByRole('link', { name: /Plow/ }).click();
  await expect(page.getByText('₱200', { exact: true }).first()).toBeVisible();
  const id = page.url().split('/').pop()!;

  // The buyer cannot move it along by hand.
  for (const status of ['processing', 'completed']) expect((await call('PUT', `/supply/orders/${id}/status`, { status }, buyer)).status).toBeGreaterThanOrEqual(400);
  expect((await call('PUT', `/supply/orders/${id}/payment-status`, { paymentStatus: 'paid' }, buyer)).status).toBeGreaterThanOrEqual(400);

  await signIn(context, s.tokens.supplierA);
  await page.goto(`/orders/supply/${id}`);
  await page.getByRole('button', { name: 'Send delivery fee' }).click();
  await page.getByLabel('Delivery fee (₱)').fill('-1');
  await page.getByRole('button', { name: 'Send to buyer' }).click();
  await expect(page.getByLabel('Delivery fee (₱)')).toBeVisible(); // the browser refuses a negative fee, nothing is sent
  await page.getByLabel('Delivery fee (₱)').fill('30');
  await page.getByRole('button', { name: 'Send to buyer' }).click();
  await expect(page.getByText('Delivery fee quoted')).toBeVisible();
  await expect(page.getByText('₱230', { exact: true })).toBeVisible();

  await signIn(context, buyer);
  await page.goto(`/orders/supply/${id}`);
  await page.getByRole('button', { name: /Accept total/ }).click();
  await expect(page.getByText('Being prepared')).toBeVisible();
});

test('pickup order: supplier prepares and ships, buyer confirms receipt; a stranger sees nothing', async ({ page, context }) => {
  const { s, product, buyer } = await setup();
  const id = await order(buyer, product.id, { deliveryMethod: 'pickup', paymentMethod: 'cod' });

  await signIn(context, s.tokens.supplierA);
  await page.goto(`/orders/supply/${id}`);
  await page.getByRole('button', { name: 'Start preparing' }).click();
  await expect(page.getByText('Being prepared')).toBeVisible();
  await page.getByRole('button', { name: 'Mark shipped or ready' }).click();
  await expect(page.getByText('On the way or ready')).toBeVisible();

  await signIn(context, buyer);
  await page.goto(`/orders/supply/${id}`);
  await page.getByRole('button', { name: 'I received it' }).click();
  await expect(page.getByText('Completed', { exact: true })).toBeVisible();

  await signIn(context, s.tokens.adminA);
  await page.goto(`/orders/supply/${id}`);
  await expect(page.getByText('Order not found')).toBeVisible();
});

test('GCash order: the buyer reports a payment with proof, the supplier confirms; decline and cancel work', async ({ page, context }) => {
  const { s, product, buyer } = await setup();
  await call('PUT', '/users/me', { gcashNumber: '09175550888', gcashName: 'Supplier E2E' }, s.tokens.supplierA);
  const id = await order(buyer, product.id, { deliveryMethod: 'pickup', paymentMethod: 'gcash' });

  await signIn(context, buyer);
  await page.goto(`/orders/supply/${id}`);
  await expect(page.getByText('09175550888')).toBeVisible();
  await page.getByLabel('Payment reference number').fill('SG-1');
  await page.getByLabel(/Screenshot of the payment/).setInputFiles({ name: 'p.png', mimeType: 'image/png', buffer: PNG });
  await page.getByRole('button', { name: 'I have paid' }).click();
  await expect(page.getByText('Payment reported')).toBeVisible();

  await signIn(context, s.tokens.supplierA);
  await page.goto(`/orders/supply/${id}`);
  await expect(page.getByText('SG-1')).toBeVisible();
  await page.getByRole('button', { name: 'Payment received' }).click();
  await page.getByRole('button', { name: 'Yes, money received' }).click();
  await expect(page.getByText('Marked as paid')).toBeVisible();
  // a paid order can no longer be cancelled by the buyer
  expect((await call('PUT', `/supply/orders/${id}/status`, { status: 'cancelled' }, buyer)).status).toBeGreaterThanOrEqual(400);

  // decline a quote
  const q = await order(buyer, product.id, { deliveryMethod: 'delivery', deliveryAddress: 'Somewhere', paymentMethod: 'cod' });
  expect((await call('PUT', `/supply/orders/${q}/status`, { status: 'quoted', shippingFee: 10 }, s.tokens.supplierA)).status).toBeLessThan(300);
  await signIn(context, buyer);
  await page.goto(`/orders/supply/${q}`);
  await page.getByRole('button', { name: 'Decline' }).click();
  await page.getByRole('button', { name: 'Yes, decline' }).click();
  await expect(page.getByText('Cancelled', { exact: true })).toBeVisible();

  // cancel while pending
  const c = await order(buyer, product.id, { deliveryMethod: 'pickup', paymentMethod: 'cod' });
  await page.goto(`/orders/supply/${c}`);
  await page.getByRole('button', { name: 'Cancel order' }).click();
  await page.getByRole('button', { name: 'Yes, cancel it' }).click();
  await expect(page.getByText('Cancelled', { exact: true })).toBeVisible();
});
