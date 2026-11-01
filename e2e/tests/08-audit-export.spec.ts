import { expect, test } from '../helpers/fixtures';
import { readFileSync } from 'node:fs';
import { call } from '../helpers/api';
import { readState, storage } from '../helpers/state';
import { dayOffset } from '../helpers/ui';

test.use({ storageState: storage('adminA') });

test('the audit trail exports as CSV, only for the signed-in municipality', async ({ page }) => {
  const s = readState();
  const crops = (await call('GET', '/crops')).body as { id: string; name: string }[];
  const rice = crops.find((c) => c.name === 'Milled Rice')!;
  const record = (token: string, market: string) => call('POST', '/market-prices', { cropId: rice.id, price: 48, unit: 'kg', marketLocation: market }, token);
  expect((await record(s.tokens.staffA, 'ExportMarkerA')).status).toBe(201);
  expect((await record(s.tokens.staffB, 'ExportMarkerB')).status).toBe(201);

  await page.goto('/lgu/audit');
  const exportButton = page.getByRole('button', { name: 'Export CSV' });
  await expect(exportButton).toBeDisabled(); // a date range is required
  await page.getByLabel('From', { exact: true }).fill(dayOffset(-1));
  await page.getByLabel('To', { exact: true }).fill(dayOffset(1));
  await expect(exportButton).toBeEnabled();

  const [download] = await Promise.all([page.waitForEvent('download'), exportButton.click()]);
  expect(download.suggestedFilename()).toMatch(/^audit-.*\.csv$/);
  const csv = readFileSync((await download.path())!, 'utf8');
  expect(csv.startsWith('﻿timestamp,actor,')).toBe(true);
  expect(csv).toContain('ExportMarkerA');
  expect(csv).not.toContain('ExportMarkerB');

  // Exporting is itself in the trail.
  const trail = await call('GET', '/audit-logs?action=audit.export', undefined, s.tokens.adminA);
  expect((trail.body.items as unknown[]).length).toBeGreaterThan(0);

  // Staff without audit.view cannot export.
  const denied = await call('GET', `/audit-logs/export?from=${dayOffset(-1)}&to=${dayOffset(1)}`, undefined, s.tokens.staffA);
  expect(denied.status).toBe(403);
});
