import { expect, test, signIn } from '../../helpers/fixtures';
import { call, PASSWORD } from '../../helpers/api';
import { readState } from '../../helpers/state';

// A buyer shops for crops on the phone: the checkout asks for what the order needs, the cart sends one order per crop.
test('a buyer orders a crop from the cart with pickup and GCash', async ({ page, context }) => {
  const s = readState();
  const listing = await call('POST', '/produce/listings', { cropName: 'Cart Corn', category: 'Grains & Cereals', quantity: 40, unit: 'kg', pricePerUnit: 30, location: 'Poblacion' }, s.tokens.farmerA);
  const inv = await call('POST', '/tenant/invites', { email: `m10.${Date.now()}@e2e.test`, firstName: 'Phone', lastName: 'Buyer', role: 'buyer' }, s.tokens.adminB);
  const acc = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  const token = acc.body.token as string;
  await signIn(context, token);

  await page.goto(`/market/${listing.body.id}`);
  await page.getByLabel('Quantity Needed (kg)').fill('3');
  await page.getByRole('button', { name: 'Add to crop cart' }).click();
  await expect(page).toHaveURL(/\/produce\/cart$/);
  await expect(page.getByText('Cart Corn', { exact: true })).toBeVisible();

  await page.getByLabel('Pickup at the farm').check();
  await page.getByLabel('GCash').check();
  await page.getByLabel('Your mobile number').fill('12345');
  await page.getByRole('button', { name: 'Place orders' }).click();
  await expect(page.getByRole('status')).toContainText('mobile number');

  await page.getByLabel('Your mobile number').fill('0917 555 0123');
  await page.getByRole('button', { name: 'Place orders' }).click();
  await page.getByRole('button', { name: 'Send orders' }).click();
  await expect(page).toHaveURL(/\/produce\/orders$/);

  const mine = (await call('GET', '/produce/transactions', undefined, token)).body as any[];
  const tx = mine.find((t) => t.listingId === listing.body.id || t.cropName === 'Cart Corn');
  expect(tx).toMatchObject({ deliveryMethod: 'pickup', paymentMethod: 'gcash', quantity: 3 });
});

test('staff and admins have no crop cart', async ({ page, context }) => {
  const s = readState();
  await signIn(context, s.tokens.adminA);
  await page.goto('/produce/cart');
  await expect(page.getByText('Only farmers and buyers can shop.')).toBeVisible();
});
