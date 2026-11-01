import { expect, test } from '../helpers/fixtures';
import type { Page } from '@playwright/test';
import { BUKIDNON, call } from '../helpers/api';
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

    // the same city again is refused by the server, and a place is never taken from names alone
    const s = readState();
    const maramag = (await call('GET', `/locations?parent=${BUKIDNON}`)).body.find((k: { name: string }) => k.name === 'Maramag').code as string;
    expect((await call('POST', '/platform/tenants', { name: 'Maramag again', locationCode: maramag }, s.tokens.super)).status).toBe(409);
    expect((await call('POST', '/platform/tenants', { name: 'By names', region: REGION_X, province: 'Bukidnon', municipality: 'Atlantis City' }, s.tokens.super)).status).toBe(400);
  });
});

test('registering with a place code brings the official names and the municipality', async () => {
  const s = readState();
  const val = (await call('GET', '/locations/search?q=baungon&level=municipality')).body as { code: string }[]; // a place with no tenant, so no other spec counts this farmer
  const kids = (await call('GET', `/locations?parent=${val[0].code}`)).body as { code: string; name: string }[];
  const email = `coded.${Date.now().toString(36)}@e2e.test`;
  const reg = await call('POST', '/auth/register', { email, password: 'Sunrise-Harvest-2026', role: 'farmer', firstName: 'Co', lastName: 'Ded', locationCode: kids[0].code, municipality: 'ignored' });
  expect(reg.status).toBe(201);
  expect(reg.body.user.barangayCode).toBe(kids[0].code);
  expect(reg.body.user.region).toBe(REGION_X);
  expect(reg.body.user.municipality).toBe('Baungon');
  expect((await call('POST', '/auth/register', { email: `bad.${Date.now().toString(36)}@e2e.test`, password: 'Sunrise-Harvest-2026', role: 'farmer', firstName: 'B', lastName: 'B', locationCode: '123' })).status).toBe(400);
  // names alone are not a place
  expect((await call('POST', '/auth/register', { email: `names.${Date.now().toString(36)}@e2e.test`, password: 'Sunrise-Harvest-2026', role: 'farmer', firstName: 'N', lastName: 'N', region: REGION_X, province: 'Bukidnon', municipality: 'Atlantis City', barangay: 'Poblacion' })).status).toBe(400);
  void s;
});
