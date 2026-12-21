import { expect, test, signIn } from '../../helpers/fixtures';
import { call, PASSWORD } from '../../helpers/api';
import { readState } from '../../helpers/state';

test('a new order shows a badge on the Orders tab; opening Orders clears it; other pages keep theirs', async ({ page, context }) => {
  const s = readState();
  const product = await call('POST', '/supply/products', { name: `Badge Plow ${Date.now()}`, category: 'tools', price: 100, stockQuantity: 50, unit: 'piece' }, s.tokens.supplierA);
  expect(product.status).toBeLessThan(300);
  const inv = await call('POST', '/tenant/invites', { email: `m27.${Date.now()}@e2e.test`, firstName: 'Badge', lastName: 'Buyer', role: 'buyer' }, s.tokens.adminB);
  const buyer = (await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true })).body.token as string;

  // Start from nothing on the supplier's orders page, then one order arrives.
  expect((await call('PUT', '/notifications/read-all?link=/supply/orders', undefined, s.tokens.supplierA)).status).toBe(200);
  const order = await call('POST', '/supply/orders', { items: [{ productId: product.body.id, quantity: 1 }], deliveryMethod: 'pickup', paymentMethod: 'cod' }, buyer);
  expect(order.status, JSON.stringify(order.body)).toBeLessThan(300);
  expect((await call('GET', '/notifications/unread-count?link=/supply/orders', undefined, s.tokens.supplierA)).body.unreadCount).toBeGreaterThan(0);

  await signIn(context, s.tokens.supplierA);
  await page.goto('/dashboard');
  const tabs = page.getByRole('navigation', { name: 'Main' });
  await expect(tabs.getByTestId('badge-Orders')).toBeVisible();
  await expect(tabs.getByRole('button', { name: /^Orders ?, \d+ new updates?$/ })).toBeVisible();

  await tabs.getByRole('button', { name: /^Orders/ }).click();
  await expect(page).toHaveURL(/\/supply\/orders$/);
  await expect.poll(async () => (await call('GET', '/notifications/unread-count?link=/supply/orders', undefined, s.tokens.supplierA)).body.unreadCount).toBe(0);
  await tabs.getByRole('button', { name: 'Home' }).click();
  await expect(tabs.getByTestId('badge-Orders')).toHaveCount(0);
  expect((await call('GET', '/notifications/unread-count?link=/messages', undefined, s.tokens.supplierA)).status).toBe(400); // only order pages can be counted apart
});
