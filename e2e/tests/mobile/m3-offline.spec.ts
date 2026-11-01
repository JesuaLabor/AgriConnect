import { expect, test } from '../../helpers/fixtures';
import { readState, storage } from '../../helpers/state';
import { call } from '../../helpers/api';

// Offline on the phone: the feed you already opened stays readable, and writing says clearly that you are offline (nothing is queued).
test.use({ storageState: storage('farmerA') });

test('offline: saved posts stay readable, posting and reacting explain themselves', async ({ page, context }) => {
  const s = readState();
  await call('POST', '/community/posts', { body: `Offline reading ${s.run}`, category: 'general' }, s.tokens.farmerA);
  await page.goto('/community');
  await expect(page.getByText(`Offline reading ${s.run}`)).toBeVisible();

  await context.setOffline(true);
  await page.getByRole('button', { name: 'Following', exact: true }).click();
  await expect(page.getByText('The feed could not be loaded.')).toBeVisible(); // nothing saved for this view yet
  await page.getByRole('button', { name: 'Everyone', exact: true }).click();
  await expect(page.getByText('Showing the posts saved on this phone.')).toBeVisible();
  await expect(page.getByText(`Offline reading ${s.run}`)).toBeVisible();

  await page.getByRole('button', { name: '+ Post' }).click();
  await expect(page.getByText('You are offline. Connect to the internet to post.')).toBeVisible();
  await page.getByTestId('post-card').first().getByRole('button', { name: 'Like', exact: true }).click();
  await expect(page.getByText('You are offline. Connect to the internet and try again.')).toBeVisible();

  await context.setOffline(false);
  await expect(page.getByText('Showing the posts saved on this phone.')).toHaveCount(0);
});
