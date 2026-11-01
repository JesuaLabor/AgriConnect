import { expect, test } from '../helpers/fixtures';
import { API, call, PASSWORD } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// Community profiles, phase 2 and 3: cover, "open to", offers, follow, block, report, people search, current names.
test.describe.configure({ mode: 'serial' });

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
let farmerId = '';
let buyerToken = '';
let buyerId = '';

async function uploadPng(token: string): Promise<string> {
  const form = new FormData();
  form.append('image', new Blob([PNG], { type: 'image/png' }), 'cover.png');
  const res = await fetch(`${API}/api/upload`, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: form });
  expect(res.status).toBe(200);
  return ((await res.json()) as { url: string }).url;
}

test('seed: a farmer with a listing, and a buyer', async () => {
  const s = readState();
  farmerId = (await call('GET', '/users/me', undefined, s.tokens.farmerA)).body.id;
  expect((await call('POST', '/produce/listings', { cropName: 'Offer Corn', category: 'Grains', quantity: 80, unit: 'kg', pricePerUnit: 25, harvestDate: '2026-10-01', location: 'Poblacion' }, s.tokens.farmerA)).status).toBeLessThan(300);
  const inv = await call('POST', '/tenant/invites', { email: `social.${Date.now()}@e2e.test`, firstName: 'Social', lastName: 'Buyer', role: 'buyer' }, s.tokens.adminB);
  const acc = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD });
  buyerToken = acc.body.token as string;
  buyerId = (await call('GET', '/users/me', undefined, buyerToken)).body.id;
});

test('cover: only a picture uploaded here, shown on the page, removable; open-to chips by role', async () => {
  const s = readState();
  for (const bad of ['https://evil.example/pixel.png', 'data:image/png;base64,AAAA', '/uploads/../etc/passwd']) {
    expect((await call('PUT', '/community/profiles/me', { coverUrl: bad }, s.tokens.farmerA)).status).toBe(400);
  }
  const url = await uploadPng(s.tokens.farmerA);
  const ok = await call('PUT', '/community/profiles/me', { coverUrl: url, openTo: ['selling_produce'] }, s.tokens.farmerA);
  expect(ok.status).toBe(200);
  expect(ok.body).toMatchObject({ coverUrl: url, openTo: ['selling_produce'] });
  expect((await call('PUT', '/community/profiles/me', { openTo: ['buying_produce'] }, s.tokens.farmerA)).status).toBe(400); // a buyer's chip
  expect((await call('GET', `/community/profiles/${farmerId}`, undefined, s.tokens.adminB)).body).toMatchObject({ coverUrl: url, openTo: ['selling_produce'] });
});

test.describe('another member looks at the farmer', () => {
  test.use({ storageState: storage('adminB') });

  test('cover, chips, the Crops tab (without a phone number), and Follow with the Following filter', async ({ page }) => {
    await page.goto(`/community/profile/${farmerId}`);
    await expect(page.getByRole('heading', { name: 'Farmer E2E' })).toBeVisible();
    await expect(page.getByRole('img', { name: 'Cover picture' })).toBeVisible();
    await expect(page.getByText('Selling produce')).toBeVisible();
    await page.getByRole('tab', { name: 'Crops' }).click();
    await expect(page.getByText('Offer Corn')).toBeVisible();
    expect(await page.locator('main').innerText()).not.toContain('09175550001');

    await page.getByRole('button', { name: 'Follow', exact: true }).click();
    await expect(page.getByRole('button', { name: 'Following' }).first()).toBeVisible();
    await expect(page.locator('.pf-stat').filter({ hasText: 'follower' })).toContainText('1');

    await page.goto('/community');
    await page.getByRole('button', { name: 'Following' }).click();
    await expect(page.getByText('Profile e2e post').first()).toBeVisible();
    await page.getByRole('button', { name: 'Everyone' }).click(); // back to everyone

    await page.goto(`/community/profile/${farmerId}`);
    await page.getByRole('button', { name: 'Following' }).first().click();
    await expect(page.getByRole('button', { name: 'Follow', exact: true })).toBeVisible();
  });

  test('Find people needs three letters and finds a member', async ({ page }) => {
    await page.goto('/community');
    await page.getByRole('button', { name: 'Find people' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByPlaceholder('Name').fill('Fa');
    await expect(dialog.getByRole('link')).toHaveCount(0);
    await dialog.getByPlaceholder('Name').fill('Farmer');
    await dialog.getByRole('link', { name: /Farmer E2E/ }).first().click();
    await expect(page).toHaveURL(/\/community\/profile\//);
  });
});

test('people search on the API is narrow', async () => {
  const s = readState();
  expect((await call('GET', '/community/people?q=Fa', undefined, s.tokens.adminB)).status).toBe(400);
  const found = await call('GET', '/community/people?q=Farmer', undefined, s.tokens.adminB);
  expect(found.status).toBe(200);
  expect(found.body.length).toBeLessThanOrEqual(10);
  expect(JSON.stringify(found.body)).not.toMatch(/phone|gcash|email|@e2e/i);
  expect((await call('GET', '/community/people?q=.*.', undefined, s.tokens.adminB)).body).toEqual([]);
  expect((await fetch(`${API}/api/community/people?q=Farmer`)).status).toBe(401);
});

test('blocking: hides both ways, stops messages, leaves the feed, and can be undone', async () => {
  const s = readState();
  // the buyer blocks the farmer
  expect((await call('POST', `/community/blocks/${farmerId}`, undefined, buyerToken)).status).toBe(204);
  expect((await call('GET', `/community/profiles/${buyerId}`, undefined, s.tokens.farmerA)).status).toBe(404);
  expect((await call('GET', `/community/profiles/${farmerId}`, undefined, buyerToken)).body).toMatchObject({ isBlocked: true });
  expect((await call('POST', '/chat/conversations', { recipientId: buyerId, initialMessage: 'hello' }, s.tokens.farmerA)).status).toBe(403);
  expect((await call('POST', '/chat/conversations', { recipientId: farmerId, initialMessage: 'hello' }, buyerToken)).status).toBe(403);
  const feed = (await call('GET', '/community/posts', undefined, buyerToken)).body as { authorId: string }[];
  expect(feed.some((p) => p.authorId === farmerId)).toBe(false);
  const anonymous = (await (await fetch(`${API}/api/community/posts`)).json()) as { authorId: string }[];
  expect(anonymous.some((p) => p.authorId === farmerId)).toBe(true); // a signed-out visitor has no blocks
  // official accounts cannot be blocked
  const admin = (await call('GET', '/users/me', undefined, s.tokens.adminB)).body.id;
  expect((await call('POST', `/community/blocks/${admin}`, undefined, buyerToken)).status).toBe(400);
  // undo
  expect((await call('DELETE', `/community/blocks/${farmerId}`, undefined, buyerToken)).status).toBe(204);
  expect((await call('GET', `/community/profiles/${buyerId}`, undefined, s.tokens.farmerA)).status).toBe(200);
  expect(((await call('GET', '/community/posts', undefined, buyerToken)).body as { authorId: string }[]).some((p) => p.authorId === farmerId)).toBe(true);
});

test.describe('block and report in the browser', () => {
  test.use({ storageState: storage('adminB') });

  test('block and unblock from the profile, then report', async ({ page }) => {
    await page.goto(`/community/profile/${farmerId}`);
    await page.getByRole('button', { name: 'More', exact: true }).click();
    await page.getByRole('menuitem', { name: 'Block', exact: true }).click();
    await expect(page.getByText(/You blocked Farmer E2E/)).toBeVisible();
    await expect(page.getByRole('button', { name: 'Message', exact: true })).toHaveCount(0);
    await page.getByRole('button', { name: 'More', exact: true }).click();
    await page.getByRole('menuitem', { name: 'Unblock' }).click();
    await expect(page.getByRole('button', { name: 'Message', exact: true })).toBeVisible();

    await page.getByRole('button', { name: 'More', exact: true }).click();
    await page.getByRole('menuitem', { name: 'Report' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('What is the problem?').selectOption('harassment');
    await dialog.getByLabel('Tell us more (optional)').fill('Sent rude messages');
    await dialog.getByRole('button', { name: 'Send report' }).click();
    await expect(dialog).toHaveCount(0);
  });
});

test('reports: only the Platform Admin reads and resolves them, and resolving is audited', async () => {
  const s = readState();
  for (const token of [s.tokens.adminB, s.tokens.staffA, s.tokens.farmerA, buyerToken]) {
    expect((await call('GET', '/platform/reports', undefined, token)).status).toBe(403);
  }
  const open = await call('GET', '/platform/reports?status=open', undefined, s.tokens.super);
  expect(open.status).toBe(200);
  const mine = (open.body as { id: string; targetId: string; reason: string; note: string }[]).find((r) => r.targetId === farmerId);
  expect(mine).toMatchObject({ reason: 'harassment', note: 'Sent rude messages' });
  expect((await call('PUT', `/platform/reports/${mine!.id}/resolve`, { note: 'x' }, s.tokens.adminB)).status).toBe(403);
  // the overview is cached for a minute, so only its shape is checked here (the count is covered by a Go test)
  expect(typeof (await call('GET', '/platform/overview', undefined, s.tokens.super)).body.queues.openReports).toBe('number');
});

test.describe('the Platform Admin handles the report', () => {
  test.use({ storageState: storage('super') });

  test('the reports page lists it and resolving moves it to Resolved', async ({ page }) => {
    await page.goto('/platform/reports');
    await expect(page.getByRole('heading', { name: 'Member reports' })).toBeVisible();
    await expect(page.getByText('Sent rude messages')).toBeVisible();
    await page.getByRole('button', { name: 'Resolve', exact: true }).first().click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel(/What was done/).fill('Warned the member');
    await dialog.getByRole('button', { name: 'Mark as resolved' }).click();
    await expect(dialog).toHaveCount(0);
    await page.getByRole('tab', { name: 'Resolved' }).click();
    await expect(page.getByText(/Warned the member/)).toBeVisible();
    await expect(page.locator('.app-sidebar [data-guide="nav:/platform/reports"]')).toHaveAttribute('aria-current', 'page');
  });

  test('the resolution is in the audit trail', async () => {
    const s = readState();
    const log = await call('GET', '/audit-logs?action=report.resolve&limit=20', undefined, s.tokens.super);
    expect(log.status).toBe(200);
    const items = (log.body.items ?? log.body) as { action: string; targetLabel?: string }[];
    expect(items.some((e) => e.action === 'report.resolve' && e.targetLabel === 'Farmer E2E')).toBe(true);
  });
});

test('old posts show the author\'s current name and photo', async () => {
  const s = readState();
  expect((await call('POST', '/community/posts', { title: 'Name check', body: 'Name check body', category: 'general' }, buyerToken)).status).toBeLessThan(300);
  expect((await call('PUT', '/users/me', { firstName: 'Renamed' }, buyerToken)).status).toBeLessThan(300);
  const feed = (await call('GET', '/community/posts', undefined, s.tokens.adminB)).body as { title: string; authorName: string }[];
  expect(feed.find((p) => p.title === 'Name check')?.authorName).toMatch(/^Renamed/);
});
