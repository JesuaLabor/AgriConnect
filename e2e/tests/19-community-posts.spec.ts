import { expect, test } from '../helpers/fixtures';
import type { Page } from '@playwright/test';
import { call } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// The community feed: write, react, comment, edit, share and delete a post. These tests pin the behaviour of the post card and the
// post box, which are shared by the Community Feed and the profile page.
test.describe.configure({ mode: 'serial' });
test.use({ storageState: storage('farmerA') });

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
const card = (page: Page, text: string) => page.locator('.feed-post-card').filter({ hasText: text });

test('write a post, and one with a photo', async ({ page }) => {
  await page.goto('/community');
  await page.locator('.community-composer-pill').click();
  await page.getByPlaceholder(/What's happening on your farm/).fill('Feed test one');
  await page.getByRole('button', { name: 'Post Update' }).click();
  await expect(card(page, 'Feed test one')).toBeVisible();

  await page.locator('.community-composer-pill').click();
  const [chooser] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Photo', exact: true }).click()]);
    await chooser.setFiles({ name: 'p.png', mimeType: 'image/png', buffer: PNG });
  await expect(page.getByText(/Photo Attached/)).toBeVisible();
  await page.getByPlaceholder(/What's happening on your farm/).fill('Feed test photo');
  await page.getByRole('button', { name: 'Post Update' }).click();
  await expect(card(page, 'Feed test photo').locator('img[src*="/uploads/"]')).toBeVisible();
});

test('react, comment and share', async ({ page }) => {
  const s = readState();
  await page.goto('/community');
  const mine = card(page, 'Feed test one');
  await mine.getByRole('button', { name: 'Like', exact: true }).click();
  await expect.poll(async () => {
    const list = (await call('GET', '/community/posts', undefined, s.tokens.farmerA)).body as { body: string; totalReactions?: number }[];
    return list.find((p) => p.body === 'Feed test one')?.totalReactions ?? 0;
  }).toBe(1);

  await mine.getByRole('button', { name: 'Comment', exact: true }).click();
  await mine.getByPlaceholder(/Comment as/).fill('First comment');
  await mine.getByPlaceholder(/Comment as/).press('Enter');
  await expect(mine.getByText('1 comment')).toBeVisible();

  await mine.getByRole('button', { name: 'Share', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Share Post' })).toBeVisible();
  await page.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Share Post' })).toHaveCount(0);
});

test('edit a post, then delete it', async ({ page }) => {
  await page.goto('/community');
  const mine = card(page, 'Feed test one');
  await mine.getByTitle('Post options').click();
  await page.getByRole('button', { name: 'Edit Post' }).click();
  await page.getByPlaceholder('What would you like to share…').fill('Feed test edited');
  await page.getByRole('button', { name: 'Save Changes' }).click();
  await expect(card(page, 'Feed test edited')).toBeVisible();

  await card(page, 'Feed test edited').getByTitle('Post options').click();
  await page.getByRole('button', { name: 'Delete Post' }).click();
  await expect(page.getByRole('heading', { name: 'Delete Post?' })).toBeVisible();
  await page.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(card(page, 'Feed test edited')).toHaveCount(0);
});

test('other people\'s posts have no edit or delete menu', async ({ page }) => {
  await page.goto('/community');
  const others = page.locator('.feed-post-card').filter({ hasNotText: 'Farmer E2E' });
  if (await others.count()) await expect(others.first().getByTitle('Post options')).toHaveCount(0);
});
