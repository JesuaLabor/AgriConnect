import { expect, test, signInAs } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState } from '../helpers/state';

// The Agri-Supply pop-up is the same as the Farm Produce one: four step cards (quantity, fulfillment, contact, payment), and the order is placed from the pop-up itself.
test('ordering from the Agri-Supply pop-up works like the Farm Produce one', async ({ browser }) => {
  const s = readState();
  const name = `Popup Urea ${Date.now().toString(36)}`;
  await call('POST', '/supply/products', { name, category: 'fertilizer', description: 'Urea.', price: 500, stockQuantity: 20, unit: 'sack', location: 'Valencia' }, s.tokens.supplierA);
  const ctx = await browser.newContext({ viewport: { width: 390, height: 800 }, isMobile: true, hasTouch: true });
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  await page.goto('/supply');
  await page.getByPlaceholder(/fertilizers, seeds/i).fill(name);
  await page.getByText(name).first().click();
  const dialog = page.getByRole('dialog', { name });
  for (const step of ['Order Quantity', 'Fulfillment Method', 'Contact & Destination', 'Payment Preference']) await expect(dialog.getByText(step, { exact: false }).first()).toBeVisible();
  await expect(dialog.getByRole('button', { name: /Add to Cart/ })).toBeVisible();
  await dialog.getByRole('button', { name: /^5 sack$/ }).click(); // Quick Pick
  await expect(dialog.getByRole('button', { name: /Place Order \(₱2,500\)/ })).toBeVisible();
  if (process.env.CAPTURE) await page.screenshot({ path: `${process.env.CAPTURE}/supply-popup.png` });

  // Delivery needs an address and a phone: the order is refused until they are there.
  await dialog.getByLabel(/Delivery Address/).fill('');
  await dialog.getByLabel(/Contact Phone/).fill('09175550123');
  await dialog.getByRole('button', { name: /Place Order/ }).click();
  await expect(page.getByText('Address Required')).toBeVisible();

  // Pick-up needs no address; pay with Maya (the server accepts it for supplies).
  await dialog.getByText('Store Pickup', { exact: true }).click();
  await dialog.getByText('Maya Direct').click();
  await dialog.getByRole('button', { name: /Place Order/ }).click();
  await expect(dialog.getByText('Supply Order Placed!')).toBeVisible();

  const orders = (await call('GET', '/supply/orders', undefined, s.tokens.farmerA)).body as { deliveryMethod: string; paymentMethod: string; items: { productName?: string; name?: string; quantity: number }[] }[];
  const mine = orders.find((o) => JSON.stringify(o).includes(name));
  expect(mine, 'the order exists').toBeTruthy();
  expect(mine!.deliveryMethod).toBe('pickup');
  expect(mine!.paymentMethod).toBe('maya');
  expect(mine!.items[0].quantity).toBe(5);
  await ctx.close();
});
