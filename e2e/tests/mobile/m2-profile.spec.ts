import { expect, test } from '../../helpers/fixtures';
import { call, PASSWORD } from '../../helpers/api';
import { readState, storage } from '../../helpers/state';

// Profiles and people on the phone: edit your own, follow, find people, blocked people.
test.describe.configure({ mode: 'serial' });
test.use({ storageState: storage('farmerA') });

let other = { token: '', id: '', first: '' };

test('another farmer of the municipality', async () => {
  const s = readState();
  const first = `Profi${s.run}`;
  const inv = await call('POST', '/tenant/invites', { email: `mobile.prof.${s.run}@e2e.test`, firstName: first, lastName: 'Peer', role: 'farmer' }, s.tokens.adminA);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300); // say why when an invitation is refused
  const acc = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD });
  other = { token: acc.body.token, id: acc.body.user.id, first };
});

test('edit my own community profile', async ({ page }) => {
  await page.goto('/profile');
  await page.getByRole('button', { name: /My community profile/ }).click();
  await expect(page).toHaveURL(/\/people\/me/);
  await page.getByRole('button', { name: 'Edit profile' }).click();
  await page.getByLabel('Headline').fill('Rice farmer on a phone');
  await page.getByLabel('About you').fill('Growing rice and corn.');
  await page.getByLabel('Crops you grow or deal in').fill('Rice, Corn');
  await page.getByRole('button', { name: 'Save profile' }).click();
  await expect(page.getByText('Rice farmer on a phone')).toBeVisible();
  await expect(page.getByText('Growing rice and corn.')).toBeVisible();
  await expect(page.getByText('Corn', { exact: true })).toBeVisible();
});

test('follow and unfollow someone from their profile', async ({ page }) => {
  const s = readState();
  await page.goto(`/people/${other.id}`);
  await page.getByRole('button', { name: 'Follow', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Following', exact: true })).toBeVisible();
  await expect(page.getByText('1 followers')).toBeVisible();
  await page.getByRole('button', { name: 'Following', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Follow', exact: true })).toBeVisible();
  void s;
});

test('find people by name (three letters or more)', async ({ page }) => {
  await page.goto('/people');
  await page.getByLabel('Search people by name').fill('Pr');
  await expect(page.getByText('Type at least three letters of a name.')).toBeVisible();
  await page.getByLabel('Search people by name').fill(other.first.slice(0, 6));
  await page.getByRole('button', { name: new RegExp(other.first) }).click();
  await expect(page).toHaveURL(new RegExp(`/people/${other.id}`));
});

test('block from the profile, find them in the blocked list, unblock', async ({ page }) => {
  const s = readState();
  await page.goto(`/people/${other.id}`);
  await page.locator('.profile-actions').getByRole('button', { name: 'More options' }).click();
  await page.getByRole('button', { name: new RegExp(`^Block ${other.first}`) }).click();
  await expect(page.getByText(`You blocked ${other.first}`)).toBeVisible();
  // blocked people no longer appear in the search
  const found = (await call('GET', `/community/people?q=${other.first.slice(0, 6)}`, undefined, s.tokens.farmerA)).body as { id: string }[];
  expect(found.map((f) => f.id)).not.toContain(other.id);

  await page.goto('/people/me');
  await page.locator('.profile-actions').getByRole('button', { name: 'More options' }).click();
  await page.getByRole('button', { name: 'People I blocked' }).click();
  await page.locator('.blocked-row').filter({ hasText: other.first }).getByRole('button', { name: 'Unblock' }).click();
  await expect.poll(async () => ((await call('GET', '/community/blocks', undefined, s.tokens.farmerA)).body as { id: string }[]).map((b) => b.id)).not.toContain(other.id);
});
