import { expect, test } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState, storage } from '../helpers/state';

test.use({ storageState: storage('farmerA') });

test('a farmer follows a crop and is notified when its price moves', async ({ page }) => {
  const s = readState();
  const crops = (await call('GET', '/crops')).body as { id: string; name: string }[];
  const crop = crops.find((c) => c.name === 'Sweet Potato')!;
  const record = (price: number) => call('POST', '/market-prices', { cropId: crop.id, price, unit: 'kg', marketLocation: 'Alert Market' }, s.tokens.staffA);
  expect((await record(100)).status).toBe(201);

  await page.goto('/market-prices');
  await page.getByRole('button', { name: /Sweet Potato/ }).click();
  await page.getByRole('button', { name: 'Follow Sweet Potato' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Tell me when the price moves by').selectOption('5');
  await dialog.getByRole('button', { name: 'Follow', exact: true }).click();
  await expect(page.getByText('Following', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Following Sweet Potato' })).toBeDisabled();
  await expect(page.getByText(/Alert at 5%/)).toBeVisible();

  // The price jumps; the alert is sent in the background, so wait for it.
  expect((await record(150)).status).toBe(201);
  expect((await record(150)).status).toBe(201);
  await expect.poll(async () => {
    const list = (await call('GET', '/notifications', undefined, s.tokens.farmerA)).body as { title: string }[];
    return list.some((n) => /Sweet Potato price up/.test(n.title));
  }, { timeout: 10_000 }).toBe(true);

  await page.reload();
  await page.getByRole('button', { name: 'Notifications' }).click();
  // The first big record already moves the median of the day by more than 5%; the cooldown stops a second alert.
  await expect(page.getByText(/Sweet Potato price up \d+%/)).toBeVisible();
  expect(((await call('GET', '/notifications', undefined, s.tokens.farmerA)).body as { type: string }[]).filter((n) => n.type === 'price_alert')).toHaveLength(1);

  await page.getByRole('button', { name: 'Unfollow Sweet Potato' }).click();
  await expect(page.getByText('Unfollowed')).toBeVisible();
  const mine = (await call('GET', '/price-watches', undefined, s.tokens.farmerA)).body as unknown[];
  expect(mine).toHaveLength(0);
});

test('staff and other roles cannot follow crops', async () => {
  const s = readState();
  const crops = (await call('GET', '/crops')).body as { id: string }[];
  for (const role of ['staffA', 'adminA', 'super'] as const) {
    expect((await call('POST', '/price-watches', { cropId: crops[0].id }, s.tokens[role])).status).toBe(403);
  }
  expect((await call('POST', '/price-watches', { cropId: crops[0].id })).status).toBe(401);
});
