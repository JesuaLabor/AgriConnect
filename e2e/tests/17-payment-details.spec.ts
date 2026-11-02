import { expect, test } from '../helpers/fixtures';
import { API, call, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

// A seller's phone, address and payment details go to the seller and to the other side of an order only.
// Before an order a shopper learns which payment methods are accepted, never the numbers.
test.describe.configure({ mode: 'serial' });

const PHONE = '09175550001';
const STORED_PHONE = '+639175550001'; // the server keeps numbers in international form
const GCASH = '09175550002';
let sellerId = '';
let buyerToken = '';
let listingId = '';

test('seed: a seller with details and a listing, and a buyer', async () => {
  const s = readState();
  sellerId = (await call('GET', '/users/me', undefined, s.tokens.farmerA)).body.id;
  expect((await call('PUT', '/users/me', { phone: PHONE, gcashNumber: GCASH, address: 'Seller Street 7' }, s.tokens.farmerA)).status).toBeLessThan(300);
  const listing = await call('POST', '/produce/listings', { cropName: 'Pay Corn', category: 'Grains', quantity: 100, unit: 'kg', pricePerUnit: 20, harvestDate: '2026-10-01', location: 'Poblacion' }, s.tokens.farmerA);
  expect(listing.status).toBeLessThan(300);
  listingId = listing.body.id;
  const inv = await call('POST', '/tenant/invites', { email: `pay.${Date.now()}@e2e.test`, firstName: 'Pay', lastName: 'Buyer', role: 'buyer' }, s.tokens.adminB);
  const acc = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD });
  buyerToken = acc.body.token as string;
});

test('a shopper without an order learns only which methods are accepted', async () => {
  const r = await call('GET', `/users/${sellerId}/public`, undefined, buyerToken);
  expect(r.status).toBe(200);
  expect(r.body).toMatchObject({ hasGcash: true, hasMaya: false, hasBank: false, firstName: 'Farmer' });
  const raw = JSON.stringify(r.body);
  for (const secret of [PHONE, STORED_PHONE, GCASH, 'Seller Street']) expect(raw).not.toContain(secret);
});

test('a crop listing carries no phone number, for anyone, signed in or not', async () => {
  const s = readState();
  const anonymous = await (await fetch(`${API}/api/produce/listings`)).text();
  expect(anonymous).toContain('Pay Corn');
  expect(anonymous).not.toContain(PHONE);
  expect(anonymous).not.toContain(STORED_PHONE);
  expect(anonymous.toLowerCase()).not.toContain('phone');
  expect(JSON.stringify((await call('GET', `/produce/listings/${listingId}`, undefined, buyerToken)).body).toLowerCase()).not.toContain('phone');
  expect(JSON.stringify((await call('GET', '/produce/listings', undefined, s.tokens.adminB)).body)).not.toContain(PHONE);
});

test('staff and the Platform Admin cannot read anyone\'s payment details', async () => {
  const s = readState();
  for (const token of [s.tokens.adminB, s.tokens.staffA, s.tokens.super]) {
    expect((await call('GET', `/users/${sellerId}/public`, undefined, token)).status).toBe(404);
  }
  expect((await call('GET', '/users/000000000000000000000000/public', undefined, buyerToken)).status).toBe(404);
});

test('the seller sees their own details, and the buyer sees them once they have ordered', async () => {
  const s = readState();
  expect((await call('GET', `/users/${sellerId}/public`, undefined, s.tokens.farmerA)).body).toMatchObject({ phone: STORED_PHONE, gcashNumber: GCASH });
  const order = await call('POST', '/produce/transactions', { listingId, quantity: 5, paymentMethod: 'gcash' }, buyerToken);
  expect(order.status).toBeLessThan(300);
  const after = await call('GET', `/users/${sellerId}/public`, undefined, buyerToken);
  expect(after.body).toMatchObject({ phone: STORED_PHONE, gcashNumber: GCASH, address: 'Seller Street 7' });
  // and the seller can read the buyer who ordered from them
  const buyerId = order.body.buyerId as string;
  expect((await call('GET', `/users/${buyerId}/public`, undefined, s.tokens.farmerA)).status).toBe(200);
  // an unrelated farmer still cannot
  expect((await call('GET', `/users/${buyerId}/public`, undefined, s.tokens.adminA)).status).toBe(404);
});
