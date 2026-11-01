import { expect, test } from '../helpers/fixtures';
import type { Page } from '@playwright/test';
import { call } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// Your own posts live on My Profile (there is no separate "My Posts" tab): the post box, and a full post card for every post.
test.describe.configure({ mode: 'serial' });

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
const card = (page: Page, text: string) => page.locator('.feed-post-card').filter({ hasText: text });
let farmerId = '';

test('seed', async () => {
  const s = readState();
  farmerId = (await call('GET', '/users/me', undefined, s.tokens.farmerA)).body.id;
  expect((await call('POST', '/community/posts', { title: 'Older post', body: 'Older post body', category: 'general' }, s.tokens.farmerA)).status).toBeLessThan(300);
});

test.describe('the farmer on their own profile', () => {
  test.use({ storageState: storage('farmerA') });

  test('there is no My Posts tab, and old My Posts links land on My Profile', async ({ page }) => {
    await page.goto('/community');
    await expect(page.getByRole('link', { name: 'My Profile' })).toBeVisible();
    await expect(page.getByText('My Posts')).toHaveCount(0);
    await page.goto('/community#myposts');
    await expect(page).toHaveURL(/\/community\/profile$/);
  });

  test('the hub tab bar is on the profile with My Profile highlighted, and the post box is there', async ({ page }) => {
    await page.goto('/community/profile');
    await expect(page.getByRole('link', { name: 'My Profile' })).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('button', { name: 'Community Feed' })).toBeVisible();
    await page.getByRole('button', { name: 'Community Feed' }).click();
    await expect(page).toHaveURL(/\/community$/);
    await page.getByRole('link', { name: 'My Profile' }).click();
    await expect(page.locator('.community-composer-pill')).toBeVisible();
    await expect(card(page, 'Older post body')).toBeVisible(); // full post cards
  });

  test('write a post and one with a photo; the count follows', async ({ page }) => {
    await page.goto('/community/profile');
    const count = async () => Number((await page.locator('.pf-stat-btn').first().innerText()).match(/(\d+)/)![1]);
    const before = await count();
    await page.locator('.community-composer-pill').click();
    await page.getByPlaceholder(/What's happening on your farm/).fill('Profile post one');
    await page.getByRole('button', { name: 'Post Update' }).click();
    await expect(card(page, 'Profile post one')).toBeVisible();
    await expect(page.locator('.feed-post-card').first()).toContainText('Profile post one'); // newest first
    await expect.poll(count).toBe(before + 1);

    await page.locator('.community-composer-pill').click();
    const [chooser] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Photo', exact: true }).click()]);
    await chooser.setFiles({ name: 'p.png', mimeType: 'image/png', buffer: PNG });
    await expect(page.getByText(/Photo Attached/)).toBeVisible();
    await page.getByPlaceholder(/What's happening on your farm/).fill('Profile post photo');
    await page.getByRole('button', { name: 'Post Update' }).click();
    await expect(card(page, 'Profile post photo').locator('img[src*="/uploads/"]')).toBeVisible();
  });

  test('react, comment, share, edit and delete from the profile', async ({ page }) => {
    const s = readState();
    await page.goto('/community/profile');
    const mine = card(page, 'Profile post one');
    await mine.getByRole('button', { name: 'Like', exact: true }).click();
    await expect.poll(async () => ((await call('GET', '/community/posts', undefined, s.tokens.farmerA)).body as { body: string; totalReactions?: number }[]).find((p) => p.body === 'Profile post one')?.totalReactions ?? 0).toBe(1);
    await mine.getByRole('button', { name: 'Comment', exact: true }).click();
    await mine.getByPlaceholder(/Comment as/).fill('A reply');
    await mine.getByPlaceholder(/Comment as/).press('Enter');
    await expect(mine.getByText('1 comment')).toBeVisible();
    await mine.getByRole('button', { name: 'Share', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Share Post' })).toBeVisible();
    await page.getByRole('button', { name: 'Close', exact: true }).click();

    await mine.getByTitle('Post options').click();
    await page.getByRole('button', { name: 'Edit Post' }).click();
    await page.getByPlaceholder('What would you like to share…').fill('Profile post edited');
    await page.getByRole('button', { name: 'Save Changes' }).click();
    await expect(card(page, 'Profile post edited')).toBeVisible();

    const countText = async () => (await page.locator('.pf-stat-btn').first().innerText()).match(/(\d+)/)![1];
    const before = Number(await countText());
    await card(page, 'Profile post edited').getByTitle('Post options').click();
    await page.getByRole('button', { name: 'Delete Post' }).click();
    await page.getByRole('button', { name: 'Delete', exact: true }).click();
    await expect(card(page, 'Profile post edited')).toHaveCount(0);
    await expect.poll(async () => Number(await countText())).toBe(before - 1);
  });

  test('on a phone the page does not scroll sideways, with the post box open', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 780 });
    await page.goto('/community/profile');
    await page.locator('.community-composer-pill').click();
    await expect(page.getByRole('button', { name: 'Post Update' })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  });
});

test.describe('another member on the farmer\'s profile', () => {
  test.use({ storageState: storage('adminB') });

  test('can read, react and comment, but has no post box, no edit and no delete', async ({ page }) => {
    const s = readState();
    await page.goto(`/community/profile/${farmerId}`);
    await expect(page.getByRole('heading', { name: 'Farmer E2E' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'My Profile' })).not.toHaveAttribute('aria-current', 'page');
    await expect(page.locator('.community-composer-pill')).toHaveCount(0);
    const post = card(page, 'Older post body');
    await expect(post).toBeVisible();
    await expect(post.getByTitle('Post options')).toHaveCount(0);
    await post.getByRole('button', { name: 'Like', exact: true }).click();
    await expect.poll(async () => ((await call('GET', '/community/posts', undefined, s.tokens.adminB)).body as { body: string; myReaction?: string }[]).find((p) => p.body === 'Older post body')?.myReaction).toBe('like');
    await post.getByRole('button', { name: 'Comment', exact: true }).click();
    await post.getByPlaceholder(/Comment as/).fill('A visitor reply');
    await post.getByPlaceholder(/Comment as/).press('Enter');
    await expect(post.getByText('1 comment')).toBeVisible();
  });
});

test.describe('staff on their own profile', () => {
  test.use({ storageState: storage('adminA') });

  test('the post box is there too, and the post shows on the profile', async ({ page }) => {
    await page.goto('/community/profile');
    await expect(page.locator('.community-composer-pill')).toBeVisible();
    await page.locator('.community-composer-pill').click();
    await page.getByPlaceholder(/What's happening on your farm/).fill('Staff profile post');
    await page.getByRole('button', { name: 'Post Update' }).click();
    await expect(card(page, 'Staff profile post')).toBeVisible();
    await page.reload();
    await expect(card(page, 'Staff profile post')).toBeVisible();
  });
});
