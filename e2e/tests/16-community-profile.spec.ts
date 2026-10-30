import { expect, test } from '@playwright/test';
import { call, API } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// Community profiles: anyone signed in may look at a member, but never at contact or payment details.
test.describe.configure({ mode: 'serial' });

const PHONE = '09171234567';
const GCASH = '09998887776';
let farmerId = '';
let farmerEmail = '';

test('seed: a farmer with private details, a profile and a post', async () => {
  const s = readState();
  farmerEmail = s.emails.farmerA;
  const me = await call('GET', '/users/me', undefined, s.tokens.farmerA);
  farmerId = me.body.id;
  expect((await call('PUT', '/users/me', { phone: PHONE, gcashNumber: GCASH, address: 'Secret Street 9' }, s.tokens.farmerA)).status).toBeLessThan(300);
  const saved = await call('PUT', '/community/profiles/me', { headline: 'Corn and rice farmer', bio: 'I grow corn in Valencia.', crops: ['Corn', 'Rice'] }, s.tokens.farmerA);
  expect(saved.status).toBe(200);
  expect((await call('POST', '/community/posts', { title: 'Profile e2e post', body: 'Hello from my farm', category: 'general' }, s.tokens.farmerA)).status).toBeLessThan(300);
});

test('the API: sign-in required, private details never sent, settings only to the owner', async () => {
  const s = readState();
  expect((await fetch(`${API}/api/community/profiles/${farmerId}`)).status).toBe(401);
  // a member of another municipality sees the public profile
  const other = await call('GET', `/community/profiles/${farmerId}`, undefined, s.tokens.adminB);
  expect(other.status).toBe(200);
  expect(other.body).toMatchObject({ name: 'Farmer E2E', role: 'farmer', headline: 'Corn and rice farmer', isMe: false });
  expect(other.body.settings).toBeUndefined();
  const raw = JSON.stringify(other.body);
  for (const secret of [PHONE, GCASH, 'Secret Street', farmerEmail, 'gcash', 'password']) expect(raw).not.toContain(secret);
  // the owner gets the settings
  const mine = await call('GET', '/community/profiles/me', undefined, s.tokens.farmerA);
  expect(mine.body).toMatchObject({ isMe: true, settings: { visibility: 'members', showBarangay: false } });
  // nobody can edit someone else's profile: the edit route has no id and uses the token
  const before = (await call('GET', `/community/profiles/${farmerId}`, undefined, s.tokens.adminB)).body.headline;
  await call('PUT', '/community/profiles/me', { headline: 'hijack' }, s.tokens.adminB);
  expect((await call('GET', `/community/profiles/${farmerId}`, undefined, s.tokens.adminB)).body.headline).toBe(before);
  // unknown ids look the same as hidden ones
  expect((await call('GET', '/community/profiles/000000000000000000000000', undefined, s.tokens.adminB)).status).toBe(404);
});

test('"only my municipality" hides the profile from another municipality', async () => {
  const s = readState();
  expect((await call('PUT', '/community/profiles/me', { visibility: 'municipality' }, s.tokens.farmerA)).status).toBe(200);
  expect((await call('GET', `/community/profiles/${farmerId}`, undefined, s.tokens.adminB)).status).toBe(404);
  expect((await call('GET', `/community/profiles/${farmerId}/posts`, undefined, s.tokens.adminB)).status).toBe(404);
  expect((await call('GET', `/community/profiles/${farmerId}`, undefined, s.tokens.adminA)).status).toBe(200);
  expect((await call('PUT', '/community/profiles/me', { visibility: 'members' }, s.tokens.farmerA)).status).toBe(200);
});

test.describe('another municipality looks at the farmer', () => {
  test.use({ storageState: storage('adminB') });

  test('clicking the author of a post opens a profile with no contact details and no Edit button', async ({ page }) => {
    await page.goto('/community');
    await page.getByRole('link', { name: "View Farmer E2E's profile" }).first().click();
    await expect(page).toHaveURL(new RegExp(`/community/profile/${farmerId}`));
    await expect(page.getByRole('heading', { name: 'Farmer E2E' })).toBeVisible();
    await expect(page.getByText('Corn and rice farmer')).toBeVisible();
    await expect(page.getByText('Profile e2e post')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Message', exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: /Edit profile/ })).toHaveCount(0);
    await page.getByRole('tab', { name: 'About' }).click();
    await expect(page.getByText('I grow corn in Valencia.')).toBeVisible();
    await expect(page.getByText('Rice', { exact: true })).toBeVisible();
    const text = await page.locator('main').innerText();
    for (const secret of [PHONE, GCASH, 'Secret Street', farmerEmail]) expect(text).not.toContain(secret);
    // the menu keeps Community Hub selected
    await expect(page.locator('.app-sidebar [data-guide="nav:/community"]')).toHaveAttribute('aria-current', 'page');
  });
});

test.describe('the farmer', () => {
  test.use({ storageState: storage('farmerA') });

  test('My Profile tab, editing, and a phone-width page without sideways scrolling', async ({ page }) => {
    await page.goto('/community');
    await page.getByRole('link', { name: 'My Profile' }).click();
    await expect(page).toHaveURL(/\/community\/profile$/);
    await expect(page.getByRole('heading', { name: 'Farmer E2E' })).toBeVisible();
    await page.getByRole('button', { name: /Edit profile/ }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('Headline').fill('Rice farmer in Valencia');
    await dialog.getByRole('button', { name: 'Save profile' }).click();
    await expect(page.getByText('Rice farmer in Valencia')).toBeVisible();
    await expect(page.getByRole('button', { name: /Edit profile/ })).toBeVisible();

    await page.setViewportSize({ width: 390, height: 780 });
    await page.reload();
    await expect(page.getByRole('heading', { name: 'Farmer E2E' })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  });

  test('a municipal admin shows only a title and the municipality, and cannot be edited by others', async ({ page }) => {
    const s = readState();
    const admin = await call('GET', '/users/me', undefined, s.tokens.adminA);
    await page.goto(`/community/profile/${admin.body.id}`);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(page.getByRole('button', { name: /Edit profile/ })).toHaveCount(0);
    await page.getByRole('tab', { name: 'About' }).click();
    await expect(page.getByText('Staff profiles show only a name, photo, job title and municipality.')).toBeVisible();
  });
});
