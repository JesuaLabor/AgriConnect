import { expect, test } from '../../helpers/fixtures';
import { call } from '../../helpers/api';
import { readState, storage } from '../../helpers/state';

// The phone app as the accessibility tree describes it (see tests/26-screen-reader-tree.spec.ts for the web app).
test.use({ storageState: storage('farmerA') });

test('screens have their own titles, the current tab is announced, and the back arrow is not read out', async ({ page }) => {
  await page.goto('/community');
  await expect(page).toHaveTitle('Community · AgriConnect');
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('button', { name: 'More' })).toHaveAttribute('aria-current', 'page'); // Community lives under More for a farmer
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('button')).toContainText(['Home', 'Market', 'Orders', 'Chat', 'More']);
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('button', { name: 'Home' })).not.toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('button', { name: 'Back', exact: true })).toBeVisible(); // "Back", not "left arrow Back"
  await page.goto('/guides');
  await expect(page).toHaveTitle('Field guides · AgriConnect');
});

test('post actions have names, and the comments sheet is a named dialog with a close button', async ({ page }) => {
  const s = readState();
  await call('POST', '/community/posts', { body: 'Phone reader sample', category: 'general' }, s.tokens.farmerA);
  await page.goto('/community');
  const card = page.getByTestId('post-card').filter({ hasText: 'Phone reader sample' });
  for (const name of ['Like', 'React', 'Comment', 'Share', 'More options']) {
    await expect(card.getByRole('button', { name, exact: true }).or(card.getByRole('button', { name: new RegExp(name) })).first()).toBeVisible();
  }
  await expect(card.getByRole('button', { name: 'Like', exact: true })).toHaveAttribute('aria-pressed', 'false');
  await card.getByRole('button', { name: 'Comment' }).click();
  const dialog = page.getByRole('dialog', { name: 'Comments' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('button', { name: 'Close' })).toBeVisible();
  await expect(dialog.getByLabel('Write a comment')).toBeVisible();
});

test('the feed switch and topic chips say which is selected', async ({ page }) => {
  await page.goto('/community');
  await expect(page.getByRole('group', { name: 'Whose posts' }).getByRole('button', { name: 'Everyone' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button', { name: 'All', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button', { name: 'Pest control' })).toHaveAttribute('aria-pressed', 'false');
});
