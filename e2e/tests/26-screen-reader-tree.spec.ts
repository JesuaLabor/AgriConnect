import { expect, test } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// What a screen reader reads, checked through the browser's accessibility tree (the same tree NVDA and VoiceOver use). It cannot tell how
// it SOUNDS; ACCESSIBILITY_CHECKLIST.md is still the pass for a person. These are the lines of that checklist a script can decide.
test.describe.configure({ mode: 'serial' });

test.describe('farmer', () => {
  test.use({ storageState: storage('farmerA') });

  test('every page says where you are in its title', async ({ page }) => {
    const titles = new Set<string>();
    for (const path of ['/dashboard', '/community', '/guides', '/programs', '/market-prices', '/profile']) {
      await page.goto(path);
      await page.waitForLoadState('networkidle');
      const t = await page.title();
      expect(t, path).toMatch(/· AgriConnect$/);
      titles.add(t);
    }
    expect(titles.size).toBe(6); // six pages, six different titles
  });

  test('the post box opens from the keyboard and focus lands in the text field; filters say which is selected', async ({ page }) => {
    const s = readState();
    await call('POST', '/community/posts', { body: 'Screen reader sample post', category: 'general' }, s.tokens.farmerA);
    await page.goto('/community');
    await page.waitForLoadState('networkidle');
    const pill = page.locator('.community-composer-pill');
    await pill.focus();
    await page.keyboard.press('Enter');
    await expect(page.getByPlaceholder(/What's happening on your farm/)).toBeFocused();

    await page.goto('/community');
    await expect(page.getByRole('button', { name: 'All Feeds' })).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByRole('button', { name: 'Pest Control' })).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByRole('group', { name: 'Whose posts' }).getByRole('button', { name: 'Everyone' })).toHaveAttribute('aria-pressed', 'true');
    // a post is an article with the author's name, and its reaction buttons say their state
    const post = page.getByRole('article', { name: /^Post by / }).first();
    await expect(post).toBeVisible();
    await expect(post.getByRole('button', { name: 'Like', exact: true })).toBeVisible();
    await expect(post.getByRole('button', { name: 'Post options' })).toBeVisible(); // not just "⋯"
  });

  test('the dashboard has the landmarks a screen reader jumps between, and a skip link', async ({ page }) => {
    await page.goto('/dashboard');
    await page.waitForLoadState('networkidle');
    for (const role of ['main', 'navigation', 'banner'] as const) {
      expect(await page.getByRole(role).count(), role).toBeGreaterThanOrEqual(1);
    }
    expect(await page.getByRole('heading', { level: 1 }).count()).toBe(1);
    await expect(page.getByRole('link', { name: /Skip to main content/ })).toHaveCount(1);
  });
});

test.describe('sign in', () => {
  test('a wrong password is announced, not just shown', async ({ page }) => {
    await page.goto('/login');
    await page.getByLabel('Email address').fill('nobody@x.test');
    await page.getByLabel('Password', { exact: true }).fill('wrongpass1');
    await page.getByRole('button', { name: /Sign in securely/ }).click();
    const live = page.locator('[aria-live="polite"], [role="alert"]').filter({ hasText: /failed|invalid/i });
    await expect(live.first()).toBeVisible();
  });
});

test.describe('municipal admin', () => {
  test.use({ storageState: storage('adminA') });

  test('the approvals filters and search have names', async ({ page }) => {
    await page.goto('/lgu/approvals');
    await page.waitForLoadState('networkidle');
    for (const name of ['Filter by role', 'Filter by status', 'Search accounts']) {
      await expect(page.getByRole(name.startsWith('Search') ? 'textbox' : 'combobox', { name })).toBeVisible();
    }
  });
});
