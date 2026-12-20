import { expect, test } from '../helpers/fixtures';
import type { Page } from '@playwright/test';
import { API, call, PASSWORD } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// Every close (X) button and round photo-viewer button must be a perfect circle. The global 52px minimum height on buttons used to
// stretch the small round ones into ovals (see components/CloseButton.tsx).
test.describe.configure({ mode: 'serial' });

// The server accepts only pictures uploaded here (a data: address is refused), so the seed uploads a real one.
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
async function uploadPng(token: string): Promise<string> {
  const form = new FormData();
  form.append('image', new Blob([PNG], { type: 'image/png' }), 'circle.png');
  const res = await fetch(`${API}/api/upload`, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: form });
  expect(res.status).toBe(200);
  return ((await res.json()) as { url: string }).url;
}

/** Asserts that every visible close/round button on the page is as wide as it is tall and has a 50% radius; returns how many it found. */
async function assertCircles(page: Page, minimum = 1): Promise<number> {
  const found = await page.locator('button.close-circle, button.lg-btn, button[aria-label^="Close"]').evaluateAll((els) =>
    els
      .map((el) => {
        const r = el.getBoundingClientRect();
        return { label: el.getAttribute('aria-label') ?? el.className, w: r.width, h: r.height, radius: getComputedStyle(el).borderRadius, shown: r.width > 0 && r.height > 0 };
      })
      .filter((b) => b.shown),
  );
  expect(found.length, 'no close button found').toBeGreaterThanOrEqual(minimum);
  for (const b of found) {
    expect(Math.abs(b.w - b.h), `${b.label} is ${b.w} x ${b.h}`).toBeLessThanOrEqual(1);
    expect(b.radius, `${b.label} is not round`).toMatch(/^(50%|9999px|\d+(\.\d+)?px)$/);
    expect(b.w, `${b.label} is not small enough to be an icon button`).toBeLessThanOrEqual(48);
  }
  return found.length;
}

let supplierToken = '';

test('seed a crop listing and a supply product with photos', async () => {
  const s = readState();
  const photos = [await uploadPng(s.tokens.farmerA), await uploadPng(s.tokens.farmerA)];
  expect((await call('POST', '/produce/listings', { cropName: 'Circle Corn', category: 'Grains', quantity: 50, unit: 'kg', pricePerUnit: 30, harvestDate: '2026-10-01', location: 'Poblacion', photos }, s.tokens.farmerA)).status).toBeLessThan(300);
  const inv = await call('POST', '/tenant/invites', { email: `circle.${Date.now()}@e2e.test`, firstName: 'Sup', lastName: 'Circle', role: 'supplier' }, s.tokens.adminA);
  const acc = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD });
  supplierToken = acc.body.token as string;
  expect((await call('POST', '/supply/products', { name: 'Circle Plow', category: 'tools', description: 'A plow.', price: 900, stockQuantity: 5, unit: 'piece', location: 'Valencia', images: [await uploadPng(supplierToken), await uploadPng(supplierToken)] }, supplierToken)).status).toBeLessThan(300);
});

test.describe('Municipal Admin', () => {
  test.use({ storageState: storage('adminA') });

  test('the shared dialog, the produce and supply details, the photo viewer, AgriBot and a guide', async ({ page }) => {
    await page.goto('/team');
    await page.getByRole('tab', { name: /Staff/ }).or(page.getByRole('button', { name: /^Staff/ })).first().click();
    await page.getByRole('button', { name: 'Add staff' }).click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await assertCircles(page);
    await page.keyboard.press('Escape');

    await page.goto('/produce');
    await page.getByText('Circle Corn').first().click();
    await expect(page.locator('.lg-stage')).toBeVisible();
    expect(await assertCircles(page, 3)).toBeGreaterThanOrEqual(3); // close and the two photo arrows
    await page.locator('.lg-stage').click();
    await expect(page.locator('.lg-full')).toBeVisible();
    await assertCircles(page, 4);
    await page.keyboard.press('Escape');
    await page.getByRole('button', { name: 'Close modal' }).click();

    await page.goto('/supply');
    await page.getByText('Circle Plow').first().click();
    await expect(page.locator('.lg-stage')).toBeVisible();
    await assertCircles(page, 3);
    await page.getByRole('button', { name: 'Close modal' }).click();

    await page.goto('/dashboard');
    await page.getByRole('button', { name: 'Open AgriBot' }).click();
    await assertCircles(page);
    const drawer = page.getByRole('complementary', { name: 'AgriBot' });
    await drawer.getByRole('button', { name: 'Guides', exact: true }).click();
    await drawer.getByRole('button', { name: 'Read the audit trail' }).click();
    await expect(page.getByRole('dialog', { name: /Guide: / })).toBeVisible();
    await assertCircles(page);
  });

  test('on a phone', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 780 });
    await page.goto('/produce');
    await page.getByText('Circle Corn').first().click();
    await expect(page.locator('.lg-stage')).toBeVisible();
    await assertCircles(page, 3);
  });
});

test.describe('Platform Admin', () => {
  test.use({ storageState: storage('super') });

  test('the plan form', async ({ page }) => {
    await page.goto('/platform/billing');
    await page.getByRole('button', { name: 'New plan' }).click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await assertCircles(page);
  });
});
