import { expect, test , signIn } from '../helpers/fixtures';
import type { Page } from '@playwright/test';
import { call, PASSWORD } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// The refined Community Hub and profile: one column, a tab bar that does not move, one primary action, menus, in-place photo and cover,
// an About card, section tabs, skeleton loading, a sticky bar, and a phone layout.
test.describe.configure({ mode: 'serial' });

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
let farmerId = '';
let staffId = '';
let freshToken = '';

const bar = (page: Page) => page.locator('nav[aria-label="Community Hub"]');
const left = async (page: Page) => Math.round((await bar(page).boundingBox())!.x);

async function choose(page: Page, open: () => Promise<void>) {
  const [chooser] = await Promise.all([page.waitForEvent('filechooser'), open()]);
  await chooser.setFiles({ name: 'p.png', mimeType: 'image/png', buffer: PNG });
}

test('seed', async () => {
  const s = readState();
  farmerId = (await call('GET', '/users/me', undefined, s.tokens.farmerA)).body.id;
  staffId = (await call('GET', '/users/me', undefined, s.tokens.adminA)).body.id;
  await call('PUT', '/community/profiles/me', { headline: 'UX farmer', bio: 'First-screen bio text.', crops: ['Rice'] }, s.tokens.farmerA);
  const inv = await call('POST', '/tenant/invites', { email: `fresh.${Date.now()}@e2e.test`, firstName: 'Fresh', lastName: 'Member', role: 'farmer' }, s.tokens.adminB);
  freshToken = (await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD })).body.token as string;
});

test.describe('the farmer', () => {
  test.use({ storageState: storage('farmerA') });

  test('the tab bar does not move between the feed, the guides and a profile; the title is one name', async ({ page }) => {
    await page.goto('/community');
    await expect(page.getByRole('heading', { level: 1, name: 'Community Hub' })).toBeVisible();
    const feed = await left(page);
    await page.getByRole('button', { name: /Learn & Field Guides|Guides/ }).first().click();
    expect(await left(page)).toBe(feed);
    await page.goto('/community/profile');
    await expect(page.getByRole('heading', { level: 1, name: 'Farmer E2E' })).toBeVisible();
    expect(await left(page)).toBe(feed);
    // the breadcrumb says Feed, Guides or Profile
    await page.goto('/community');
    await expect(page.locator('.breadcrumb-trail-current')).toHaveText('Feed');
  });

  test('your own header has one primary action and a More menu that works with the keyboard', async ({ page }) => {
    await page.goto('/community/profile');
    await expect(page.locator('.pf-actions .btn-primary')).toHaveCount(1);
    await expect(page.locator('.pf-actions').getByRole('button', { name: 'Edit profile' })).toBeVisible();
    const more = page.getByRole('button', { name: 'More', exact: true });
    await more.focus();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('menuitem', { name: 'Share profile' })).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(page.getByRole('menuitem', { name: 'Account settings' })).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(page.getByRole('menuitem', { name: 'Blocked people' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('menu')).toHaveCount(0);
    await expect(more).toBeFocused();
    // there is no "Find people" in the header; it is the search in the tab bar
    await expect(page.locator('.pf-actions').getByText('Find people')).toHaveCount(0);
    await expect(bar(page).getByRole('button', { name: 'Find people' })).toBeVisible();
  });

  test('change the photo and the cover where they are, and remove the cover', async ({ page }) => {
    await page.goto('/community/profile');
    await choose(page, () => page.getByRole('button', { name: 'Change profile photo' }).click());
    await expect(page.locator('.pf-avatar img')).toHaveAttribute('src', /\/uploads\//);

    await page.getByRole('button', { name: 'Change cover picture' }).click();
    await choose(page, () => page.getByRole('menuitem', { name: 'Upload a picture' }).click());
    await expect(page.getByRole('img', { name: 'Cover picture' })).toBeVisible();
    await page.getByRole('button', { name: 'Change cover picture' }).click();
    await page.getByRole('menuitem', { name: 'Remove the picture' }).click();
    await expect(page.getByRole('img', { name: 'Cover picture' })).toHaveCount(0);
  });

  test('the About card and the section tabs are on the first screen; Everyone / Following; Find people', async ({ page }) => {
    await page.goto('/community/profile');
    await expect(page.getByText('First-screen bio text.')).toBeVisible();
    await expect(page.getByRole('tab', { name: /^Posts \(\d+\)$/ })).toHaveAttribute('aria-selected', 'true');
    await page.getByRole('tab', { name: 'Crops' }).click();
    await expect(page.getByRole('tab', { name: 'Crops' })).toHaveAttribute('aria-selected', 'true');
    await bar(page).getByRole('button', { name: 'Find people' }).click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await page.keyboard.press('Escape');

    await page.goto('/community');
    await expect(page.getByRole('button', { name: 'Everyone' })).toHaveAttribute('aria-pressed', 'true');
    await page.getByRole('button', { name: 'Following', exact: true }).click();
    await expect(page.getByRole('button', { name: 'Following', exact: true })).toHaveAttribute('aria-pressed', 'true');
    await page.getByRole('button', { name: 'Everyone' }).click();
  });

  test('the tab bar and the section tabs stay in view while scrolling', async ({ page }) => {
    const s = readState();
    for (let i = 0; i < 6; i += 1) await call('POST', '/community/posts', { title: `Scroll ${i}`, body: `Scroll body ${i}`, category: 'general' }, s.tokens.farmerA);
    await page.goto('/community/profile');
    await expect(page.locator('.feed-post-card').first()).toBeVisible();
    await page.mouse.wheel(0, 1500);
    await page.waitForTimeout(400);
    const top = await page.evaluate(() => {
      const topbar = parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--topbar-height')) || 68;
      return { topbar, nav: document.querySelector('nav[aria-label="Community Hub"]')!.getBoundingClientRect().top, sections: document.querySelector('.pf-sections')!.getBoundingClientRect().top };
    });
    expect(Math.abs(top.nav - top.topbar)).toBeLessThanOrEqual(2);
    expect(top.sections).toBeGreaterThan(top.nav);
    expect(top.sections).toBeLessThan(top.nav + 140);
  });

  test('on a phone: no sideways scroll, no breadcrumb, an icon-only Find people, a stacked header', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 780 });
    for (const path of ['/community', '/community/profile']) {
      await page.goto(path);
      await expect(bar(page)).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
      await expect(page.locator('.breadcrumb-trail-wrapper')).toBeHidden();
      const find = bar(page).getByRole('button', { name: 'Find people' });
      await expect(find).toBeVisible();
      expect((await find.boundingBox())!.width).toBeLessThanOrEqual(60);
    }
    await expect(page.locator('.pf-actions').getByRole('button', { name: 'Edit profile' })).toBeVisible();
  });
});

test.describe('someone else\'s profile', () => {
  test.use({ storageState: storage('adminB') });

  test('Message is primary, Follow is secondary, and More has Share, Block and Report', async ({ page }) => {
    await page.goto(`/community/profile/${farmerId}`);
    await expect(page.locator('.pf-actions .btn-primary')).toHaveCount(1);
    await expect(page.locator('.pf-actions').getByRole('button', { name: 'Message', exact: true })).toBeVisible();
    await expect(page.locator('.pf-actions').getByRole('button', { name: 'Follow', exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'More', exact: true }).click();
    for (const name of ['Share profile', 'Block', 'Report']) await expect(page.getByRole('menuitem', { name, exact: true })).toBeVisible();
    await page.keyboard.press('Escape');
    // no photo or cover controls on someone else's profile
    await expect(page.getByRole('button', { name: 'Change profile photo' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Change cover picture' })).toHaveCount(0);
  });

  test('Message opens the conversation on the Messages page', async ({ page }) => {
    await page.goto(`/community/profile/${farmerId}`);
    await page.locator('.pf-actions').getByRole('button', { name: 'Message', exact: true }).click();
    await expect(page).toHaveURL(/\/messages$/);
    await expect(page.getByRole('heading', { name: /messages/i }).first()).toBeVisible();
    await expect(page.getByPlaceholder(/type a message|write a message|message/i).first()).toBeVisible();
  });

  test('an official account cannot be blocked: More has no Block', async ({ page }) => {
    await page.goto(`/community/profile/${staffId}`);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await page.getByRole('button', { name: 'More', exact: true }).click();
    await expect(page.getByRole('menuitem', { name: 'Report' })).toBeVisible();
    await expect(page.getByRole('menuitem', { name: 'Block', exact: true })).toHaveCount(0);
  });

  test('a skeleton shows while the profile loads, then the content', async ({ page }) => {
    await page.route('**/api/community/profiles/*', async (route) => {
      if (route.request().url().includes('/posts') || route.request().url().includes('/offers')) return route.continue();
      await new Promise((r) => setTimeout(r, 1200));
      return route.continue();
    });
    await page.goto(`/community/profile/${farmerId}`);
    await expect(page.getByRole('status', { name: 'Loading profile' })).toBeVisible();
    await expect(page.getByRole('heading', { level: 1, name: 'Farmer E2E' })).toBeVisible();
    await expect(page.getByRole('status', { name: 'Loading profile' })).toHaveCount(0);
  });
});

test.describe('a new member', () => {
  test('sees a Finish your profile card that follows their progress', async ({ browser }) => {
    const ctx = await browser.newContext({ baseURL: process.env.E2E_WEB_URL ?? 'http://localhost:4181' });
    await signIn(ctx, freshToken);
    const page = await ctx.newPage();
    await page.goto('/community/profile');
    const card = page.getByRole('region', { name: 'Finish your profile' });
    await expect(card).toContainText('0 of 3 done');
    await card.getByRole('button', { name: 'Add' }).first().click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('Headline').fill('Fresh farmer');
    await dialog.getByRole('button', { name: 'Save profile' }).click();
    await expect(card).toContainText('1 of 3 done');
    await ctx.close();
  });
});
