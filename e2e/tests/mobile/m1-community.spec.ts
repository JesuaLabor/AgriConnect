import { expect, test } from '../../helpers/fixtures';
import type { Page } from '@playwright/test';
import { call, PASSWORD } from '../../helpers/api';
import { readState, storage } from '../../helpers/state';

// The community on the phone: the feed (write with a photo, react, comment, edit, delete, follow filter, report, block), mirroring the web app.
test.describe.configure({ mode: 'serial' });
test.use({ storageState: storage('farmerA') });

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
const card = (page: Page, text: string) => page.getByTestId('post-card').filter({ hasText: text });

let other = { token: '', id: '', name: '' };

test('a second farmer of the same municipality, with a post', async () => {
  const s = readState();
  const first = `Mobi${s.run}`;
  const inv = await call('POST', '/tenant/invites', { email: `mobile.other.${s.run}@e2e.test`, firstName: first, lastName: 'Neighbor', role: 'farmer' }, s.tokens.adminA);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300); // say why when an invitation is refused
  const acc = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD });
  other = { token: acc.body.token, id: acc.body.user.id, name: `${first} Neighbor` };
  expect((await call('POST', '/community/posts', { body: 'Neighbor tip about mulching', category: 'crop_advice' }, other.token)).status).toBe(201);
});

test('write a post with a photo', async ({ page }) => {
  await page.goto('/community');
  await page.getByRole('button', { name: '+ Post' }).click();
  await page.getByLabel('What is on your mind?').fill('Phone post one');
  await page.locator('input[type=file]').setInputFiles({ name: 'p.png', mimeType: 'image/png', buffer: PNG });
  await expect(page.getByAltText('Attached')).toBeVisible();
  await page.getByRole('button', { name: 'Publish post' }).click();
  await expect(card(page, 'Phone post one')).toBeVisible();
  await expect(card(page, 'Phone post one').locator('img.post-photo[src*="/uploads/"]')).toBeVisible();
});

// the smallest bytes the server accepts as an MP4 (it checks for "ftyp" after the first four bytes)
const MP4 = Buffer.concat([Buffer.from([0, 0, 0, 24]), Buffer.from('ftypmp42'), Buffer.alloc(32)]);

test('write a post with a video, and drop it before publishing', async ({ page }) => {
  const s = readState();
  await page.goto('/community');
  await page.getByRole('button', { name: '+ Post' }).click();
  await page.getByLabel('What is on your mind?').fill('Phone video post');
  await page.locator('input[type=file]').setInputFiles({ name: 'clip.mp4', mimeType: 'video/mp4', buffer: MP4 });
  await expect(page.getByLabel('Attached video')).toBeVisible();
  await page.getByRole('button', { name: 'Remove video' }).click();
  await expect(page.getByLabel('Attached video')).toHaveCount(0);
  await page.locator('input[type=file]').setInputFiles({ name: 'clip.mp4', mimeType: 'video/mp4', buffer: MP4 });
  await expect(page.getByLabel('Attached video')).toBeVisible();
  await page.getByRole('button', { name: 'Publish post' }).click();
  await expect(card(page, 'Phone video post').locator('video.post-photo[src*="/uploads/"]')).toBeVisible();
  const mine = (await call('GET', '/community/posts', undefined, s.tokens.farmerA)).body as { body: string; videoUrl?: string; imageUrl?: string }[];
  const saved = mine.find((p) => p.body === 'Phone video post');
  expect(saved?.videoUrl).toMatch(/\.mp4$/);
  expect(saved?.imageUrl ?? '').toBe('');
  // clean up so later specs see the same feed
  const id = (await call('GET', '/community/posts/my', undefined, s.tokens.farmerA)).body.find((p: { body: string }) => p.body === 'Phone video post').id as string;
  await call('DELETE', `/community/posts/${id}`, undefined, s.tokens.farmerA);
});

test('react and comment', async ({ page }) => {
  const s = readState();
  await page.goto('/community');
  const mine = card(page, 'Phone post one');
  await mine.getByRole('button', { name: 'Like', exact: true }).click();
  await expect(mine.getByRole('button', { name: 'Like', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(async () => {
    const list = (await call('GET', '/community/posts', undefined, s.tokens.farmerA)).body as { body: string; totalReactions?: number }[];
    return list.find((p) => p.body === 'Phone post one')?.totalReactions ?? 0;
  }).toBe(1);

  await mine.getByRole('button', { name: 'Comment' }).click();
  await page.getByLabel('Write a comment').fill('First phone comment');
  await page.getByRole('button', { name: 'Send' }).click();
  await expect(page.getByText('First phone comment')).toBeVisible();
  await page.getByRole('button', { name: 'Close' }).click();
  await expect(mine.getByText('1 comment')).toBeVisible();
});

test('edit a post, then delete it', async ({ page }) => {
  await page.goto('/community');
  await card(page, 'Phone post one').getByRole('button', { name: 'More options' }).click();
  await page.getByRole('button', { name: 'Edit post' }).click();
  await page.getByLabel('What is on your mind?').fill('Phone post edited');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(card(page, 'Phone post edited')).toBeVisible();

  await card(page, 'Phone post edited').getByRole('button', { name: 'More options' }).click();
  await page.getByRole('button', { name: 'Delete post' }).click();
  await page.getByRole('dialog', { name: 'Delete this post?' }).getByRole('button', { name: 'Delete post' }).click();
  await expect(card(page, 'Phone post edited')).toHaveCount(0);
});

test('the Following filter shows only people you follow', async ({ page }) => {
  const s = readState();
  await page.goto('/community');
  await page.getByRole('button', { name: 'Following', exact: true }).click();
  await expect(page.getByText('Nothing from the people you follow yet')).toBeVisible();
  expect((await call('POST', `/community/profiles/${other.id}/follow`, undefined, s.tokens.farmerA)).status).toBe(200);
  await page.getByRole('button', { name: 'Everyone', exact: true }).click();
  await page.getByRole('button', { name: 'Following', exact: true }).click();
  await expect(card(page, 'Neighbor tip about mulching')).toBeVisible();
  await call('DELETE', `/community/profiles/${other.id}/follow`, undefined, s.tokens.farmerA);
});

test('report a person from a post, then block them: their post disappears', async ({ page }) => {
  const s = readState();
  await page.goto('/community');
  await card(page, 'Neighbor tip about mulching').getByRole('button', { name: 'More options' }).click();
  await page.getByRole('button', { name: new RegExp(`^Report ${other.name}`) }).click();
  await page.getByLabel('Reason').selectOption('spam');
  await page.getByRole('button', { name: 'Send report' }).click();
  await expect(page.getByText('Report sent')).toBeVisible();

  await card(page, 'Neighbor tip about mulching').getByRole('button', { name: 'More options' }).click();
  await page.getByRole('button', { name: new RegExp(`^Block ${other.name}`) }).click();
  await expect(card(page, 'Neighbor tip about mulching')).toHaveCount(0);
  const blocked = (await call('GET', '/community/blocks', undefined, s.tokens.farmerA)).body as { id: string }[];
  expect(blocked.map((b) => b.id)).toContain(other.id);
  const reports = (await call('GET', '/platform/reports?status=open', undefined, s.tokens.super)).body as { targetId: string }[];
  expect(reports.map((r) => r.targetId)).toContain(other.id);
});
