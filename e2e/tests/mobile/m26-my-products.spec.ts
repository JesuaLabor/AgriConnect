import AxeBuilder from '@axe-core/playwright';
import { expect, test, signIn } from '../../helpers/fixtures';
import { call } from '../../helpers/api';
import { readState } from '../../helpers/state';

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
const inStore = async (name: string) => ((await call('GET', `/supply/products?q=${encodeURIComponent(name)}`)).body as { name: string }[]).some((p) => p.name === name);

test('a supplier adds a product with a photo, changes it, pauses and resumes it, and deletes it', async ({ page, context }) => {
  const s = readState();
  await signIn(context, s.tokens.supplierA);
  await page.goto('/dashboard');
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('button')).toContainText(['Home', 'My Products', 'Orders', 'Chat', 'More']);
  await page.getByRole('navigation', { name: 'Main' }).getByRole('button', { name: 'My Products' }).click();
  await expect(page).toHaveTitle('My Products · AgriConnect');

  const name = `Phone Urea ${Date.now()}`;
  await page.getByRole('button', { name: '+ Add' }).click();
  const sheet = page.getByRole('dialog', { name: 'Add a product' });
  await sheet.getByRole('button', { name: 'Add to the store' }).click();
  await expect(sheet.getByText('Enter the product name.')).toBeVisible(); // checked before anything is sent
  await sheet.getByLabel('Name').fill(name);
  await sheet.getByLabel('Price (₱)').fill('950');
  await sheet.getByLabel('In stock').fill('4');
  await page.locator('#mp-photo').setInputFiles({ name: 'urea.png', mimeType: 'image/png', buffer: PNG });
  await expect(sheet.getByRole('img', { name: 'Product photo' })).toBeVisible();
  await sheet.getByRole('button', { name: 'Add to the store' }).click();
  await expect(sheet).toBeHidden();
  const card = page.getByRole('article', { name });
  await expect(card).toContainText('4 in stock (low)');
  await expect(card.locator('img')).toHaveAttribute('src', /\/uploads\//); // the uploaded photo, never a local preview address
  expect(await inStore(name)).toBe(true);

  await card.getByRole('button', { name: 'Change' }).click();
  await page.getByRole('dialog', { name: 'Change product' }).getByLabel('In stock').fill('40');
  await page.getByRole('dialog', { name: 'Change product' }).getByRole('button', { name: 'Save changes' }).click();
  await expect(card).toContainText('40 in stock');
  await expect(card).not.toContainText('(low)');

  await card.getByRole('button', { name: 'Pause' }).click();
  await expect(card.getByRole('button', { name: 'Resume' })).toHaveAttribute('aria-pressed', 'true');
  await expect(card).toContainText('Paused: hidden from the store');
  expect(await inStore(name)).toBe(false); // the server hides it, not only the screen
  await page.reload();
  await expect(page.getByRole('article', { name })).toContainText('Paused'); // still listed for its owner
  await page.getByRole('article', { name }).getByRole('button', { name: 'Resume' }).click();
  await expect(page.getByRole('article', { name }).getByRole('button', { name: 'Pause' })).toBeVisible();
  expect(await inStore(name)).toBe(true);

  await page.setViewportSize({ width: 360, height: 780 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  const bad = (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()).violations
    .filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 120)}`);
  expect(bad).toEqual([]);

  await page.getByRole('article', { name }).getByRole('button', { name: 'Delete' }).click();
  const confirm = page.getByRole('dialog', { name: 'Delete this product?' });
  await confirm.getByRole('button', { name: 'Go back' }).click();
  expect(await inStore(name)).toBe(true); // going back deletes nothing
  await page.getByRole('article', { name }).getByRole('button', { name: 'Delete' }).click();
  await confirm.getByRole('button', { name: 'Delete product' }).click();
  await expect(page.getByRole('article', { name })).toHaveCount(0);
  expect(await inStore(name)).toBe(false);
});

test('a server refusal is shown as it is and nothing is added', async ({ page, context }) => {
  const s = readState();
  await signIn(context, s.tokens.supplierA);
  await page.route('**/api/supply/products', (r) => (r.request().method() === 'POST' ? r.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ error: 'the picture must be one uploaded to AgriConnect' }) }) : r.fallback()));
  await page.goto('/supply/manage?add=1');
  const sheet = page.getByRole('dialog', { name: 'Add a product' });
  await sheet.getByLabel('Name').fill(`Refused ${Date.now()}`);
  await sheet.getByLabel('Price (₱)').fill('10');
  await sheet.getByLabel('In stock').fill('1');
  await sheet.getByRole('button', { name: 'Add to the store' }).click();
  await expect(sheet.getByText('the picture must be one uploaded to AgriConnect')).toBeVisible();
  await expect(sheet).toBeVisible();
});

test('other roles see no product list and make no call for it', async ({ page, context }) => {
  const s = readState();
  await signIn(context, s.tokens.farmerA);
  let asked = false;
  page.on('request', (r) => { if (r.url().includes('/api/supply/my-products')) asked = true; });
  await page.goto('/supply/manage');
  await expect(page.getByText('This screen is for supplier accounts.')).toBeVisible();
  expect(asked).toBe(false);
});
