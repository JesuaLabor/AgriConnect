import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { call } from '../helpers/api';
import { readState, storage } from '../helpers/state';

const REGION_X = 'Region X - Northern Mindanao';

// Picks a place in the location dropdown, one level at a time.
async function pickPlace(page: Page, ...steps: string[]) {
  await page.getByRole('button', { name: /Select Location|Registered Location|Change/ }).first().click();
  for (const step of steps) {
    await page.getByRole('option', { name: new RegExp(`^${step}`) }).first().click();
  }
}

test('the PSGC place list is served by the API', async () => {
  const regions = (await call('GET', '/locations')).body as { code: string; name: string }[];
  expect(regions).toHaveLength(18);
  expect(regions.map((r) => r.name)).toContain('NIR - Negros Island Region');
  const x = regions.find((r) => r.name === REGION_X)!;
  const kids = (await call('GET', `/locations?parent=${x.code}`)).body as { name: string; level: string }[];
  expect(kids.some((k) => k.name === 'Bukidnon' && k.level === 'province')).toBe(true);
  const found = (await call('GET', '/locations/search?q=valencia&level=city')).body as { name: string }[];
  expect(found.map((f) => f.name)).toContain('City of Valencia');
  expect((await call('GET', '/locations?parent=nope')).status).toBe(404);
});

test.describe('Platform Admin', () => {
  test.use({ storageState: storage('super') });

  test('adds a municipality by choosing it from the official list, and cannot add the same city twice', async ({ page }) => {
    await page.goto('/platform/tenants');
    await page.getByRole('button', { name: 'Add municipality' }).first().click();
    const dialog = page.getByRole('dialog');
    await pickPlace(page, REGION_X, 'Bukidnon', 'Maramag');
    await expect(dialog.getByText('Maramag')).toBeVisible();
    await dialog.getByRole('button', { name: 'Add municipality' }).click();
    await expect(page.getByRole('dialog').getByRole('heading', { name: 'Municipality added' })).toBeVisible();
    await page.getByRole('button', { name: /Done|Close/ }).first().click().catch(() => undefined);

    // the same city again, even typed by hand under another spelling, is refused by the server
    const s = readState();
    const again = await call('POST', '/platform/tenants', { name: 'Maramag again', region: REGION_X, province: 'Bukidnon', municipality: 'Maramag' }, s.tokens.super);
    expect(again.status).toBe(409);
  });

  test('settles an unmatched place', async ({ page }) => {
    const email = `atlantis.${Date.now().toString(36)}@e2e.test`;
    const reg = await call('POST', '/auth/register', { email, password: 'e2e-Password-1', role: 'farmer', firstName: 'Atl', lastName: 'Antis', region: REGION_X, province: 'Bukidnon', municipality: 'Atlantis City', barangay: 'Poblacion' });
    expect(reg.status).toBe(201);

    await page.goto('/platform/places');
    const row = page.getByText('Atlantis City').first();
    await expect(row).toBeVisible();
    await page.getByRole('button', { name: 'Choose the real place for Atlantis City' }).click();
    await pickPlace(page, REGION_X, 'Bukidnon', 'City of Valencia');
    await page.getByRole('dialog').getByRole('button', { name: 'Assign' }).click();
    await expect(page.getByText('Place assigned')).toBeVisible();
    await expect(page.getByText('Atlantis City')).toHaveCount(0);
  });
});

test('registering with a place code brings the official names and the municipality', async () => {
  const s = readState();
  const val = (await call('GET', '/locations/search?q=valencia&level=city')).body as { code: string }[];
  const kids = (await call('GET', `/locations?parent=${val[0].code}`)).body as { code: string; name: string }[];
  const email = `coded.${Date.now().toString(36)}@e2e.test`;
  const reg = await call('POST', '/auth/register', { email, password: 'e2e-Password-1', role: 'farmer', firstName: 'Co', lastName: 'Ded', locationCode: kids[0].code, municipality: 'ignored' });
  expect(reg.status).toBe(201);
  expect(reg.body.user.barangayCode).toBe(kids[0].code);
  expect(reg.body.user.region).toBe(REGION_X);
  expect(reg.body.user.municipality).toBe('City of Valencia');
  expect((await call('POST', '/auth/register', { email: `bad.${Date.now().toString(36)}@e2e.test`, password: 'e2e-Password-1', role: 'farmer', firstName: 'B', lastName: 'B', locationCode: '123' })).status).toBe(400);
  void s;
});
