import { expect, test } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// The rule that must never regress: a municipality cannot see or change another municipality's governance data.

async function setup() {
  const s = readState();
  const crops = (await call('GET', '/crops')).body as { id: string; name: string }[];
  const cassava = crops.find((c) => c.name === 'Cassava')!;
  const price = await call('POST', '/market-prices', { cropId: cassava.id, price: 31.25, unit: 'kg', marketLocation: 'Isolation Market A' }, s.tokens.staffA);
  expect(price.status).toBe(201);
  const request = await call('POST', '/crop-requests', { name: `Isolation crop ${s.run} ${Math.random().toString(36).slice(2, 8)}`, category: 'vegetables' }, s.tokens.staffA);
  expect(request.status).toBe(201);
  return { s, priceId: price.body.id as string, requestId: request.body.id as string };
}

test('municipality B cannot read or change municipality A data through the API', async () => {
  const { s, priceId, requestId } = await setup();

  expect((await call('PUT', `/market-prices/${priceId}`, { price: 1 }, s.tokens.staffB)).status).toBe(404); // another municipality's record does not exist for them
  expect((await call('DELETE', `/market-prices/${priceId}`, { reason: 'not mine' }, s.tokens.staffB)).status).toBe(404);
  expect((await call('PUT', `/market-prices/${priceId}`, { price: 1 }, s.tokens.adminB)).status).toBe(404);
  expect((await call('PUT', `/market-prices/${priceId}`, { price: 1 }, s.tokens.super)).status).toBe(403); // the Platform Admin never edits prices

  const bRequests = (await call('GET', '/crop-requests', undefined, s.tokens.staffB)).body as { id: string }[];
  expect(bRequests.map((r) => r.id)).not.toContain(requestId);

  const bStaff = (await call('GET', '/tenant/staff', undefined, s.tokens.adminB)).body as { email: string }[];
  expect(bStaff.map((u) => u.email)).not.toContain(s.emails.staffA);

  // A's record is untouched.
  const list = (await call('GET', `/market-prices?tenantId=${s.tenants.A.id}`)).body as { id: string; price: number }[];
  expect(list.find((p) => p.id === priceId)?.price).toBe(31.25);
});

test.describe('municipality B in the browser', () => {
  test.use({ storageState: storage('staffB') });

  test('sees A\'s price in the region list but has no Edit or Delete for it', async ({ page }) => {
    const { s } = await setup();
    await page.goto('/market-prices/manage');
    const row = page.getByTestId('price-row').filter({ hasText: 'Isolation Market A' }).first();
    await expect(row).toBeVisible();
    await expect(row.getByRole('button', { name: /^Edit / })).toHaveCount(0);
    await expect(row.getByRole('button', { name: /^Delete / })).toHaveCount(0);
    expect(s.tenants.A.id).not.toBe(s.tenants.B.id);
  });
});

test.describe('municipality B admin in the browser', () => {
  test.use({ storageState: storage('adminB') });

  test('does not see A\'s events in the audit trail', async ({ page }) => {
    const { s } = await setup();
    await page.goto('/lgu/audit');
    await expect(page.getByRole('heading', { name: 'Audit Trail' })).toBeVisible();
    await expect(page.getByText('Isolation Market A')).toHaveCount(0);
    const list = await call('GET', '/audit-logs?limit=100', undefined, s.tokens.adminB);
    const labels = (list.body.items as { targetLabel?: string }[]).map((i) => i.targetLabel ?? '');
    expect(labels.some((l) => l.includes('Isolation Market A'))).toBe(false);
    const own = await call('GET', '/audit-logs?limit=100', undefined, s.tokens.adminA);
    expect((own.body.items as { targetLabel?: string }[]).some((i) => (i.targetLabel ?? '').includes('Isolation Market A'))).toBe(true);
  });
});
