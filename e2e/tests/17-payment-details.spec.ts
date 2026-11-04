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

// The seller's QR code is a private picture: sealed in the database, shown only through links that expire, and only to the seller and the
// other side of an order.
const PNG = Uint8Array.from(Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==', 'base64'));

async function uploadPrivate(token: string, kind: string, name = 'qr.png'): Promise<{ status: number; url?: string }> {
  const form = new FormData();
  form.append('file', new Blob([PNG], { type: 'image/png' }), name);
  form.append('kind', kind);
  const res = await fetch(`${API}/api/files`, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: form });
  return { status: res.status, url: ((await res.json().catch(() => ({}))) as { url?: string }).url };
}

test('a payment QR code is a private picture that only the seller and the buyer who ordered can open, through expiring links', async () => {
  const s = readState();
  // a second buyer who has NOT ordered from the seller
  const inv = await call('POST', '/tenant/invites', { email: `pic.${Date.now()}@e2e.test`, firstName: 'Window', lastName: 'Shopper', role: 'buyer' }, s.tokens.adminB);
  const shopperToken = (await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD })).body.token as string;
  const up = await uploadPrivate(s.tokens.farmerA, 'payment_qr');
  expect(up.status).toBe(201);
  expect(up.url).toMatch(/^\/api\/files\/[0-9a-f]{24}\?exp=\d+&sig=[0-9a-f]{64}$/);
  const plain = up.url!.split('?')[0];

  // the picture opens with its link, and only with it
  const open = await fetch(`${API}${up.url}`);
  expect(open.status).toBe(200);
  expect(open.headers.get('content-type')).toBe('image/png');
  expect((await fetch(`${API}${plain}`)).status).toBe(404); // the plain address is not a way in
  expect((await fetch(`${API}${plain}?exp=9999999999&sig=${'0'.repeat(64)}`)).status).toBe(404);

  // only a picture the person uploaded for that purpose can be saved as their QR code
  expect((await call('PUT', '/users/me', { gcashQrUrl: up.url }, shopperToken)).status).toBe(400); // somebody else's picture
  const proof = await uploadPrivate(s.tokens.farmerA, 'payment_proof');
  expect((await call('PUT', '/users/me', { gcashQrUrl: proof.url }, s.tokens.farmerA)).status).toBe(400); // a proof is not a QR code
  expect((await call('PUT', '/users/me', { gcashQrUrl: up.url }, s.tokens.farmerA)).status).toBe(200);
  // staff cannot upload payment pictures at all
  expect((await uploadPrivate(s.tokens.adminA, 'payment_qr')).status).toBe(403);

  // the owner gets a fresh link; a stranger shopper and staff get none
  const mine = (await call('GET', '/users/me', undefined, s.tokens.farmerA)).body;
  expect(mine.gcashQrUrl).toContain(`${plain}?exp=`);
  const shopper = (await call('GET', `/users/${sellerId}/public`, undefined, shopperToken)).body;
  expect(shopper).toMatchObject({ hasGcash: true });
  expect(JSON.stringify(shopper)).not.toContain('/api/files/');
  // the buyer who ordered gets one, and it works
  const theirs = (await call('GET', `/users/${sellerId}/public`, undefined, buyerToken)).body;
  expect(theirs.gcashQrUrl, 'the buyer who ordered sees the QR code').toContain(`${plain}?exp=`);
  expect((await fetch(`${API}${theirs.gcashQrUrl}`)).status).toBe(200);

  await call('PUT', '/users/me', { gcashQrUrl: '' }, s.tokens.farmerA);
});
