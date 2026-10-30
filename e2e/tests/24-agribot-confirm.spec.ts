import { expect, test } from '@playwright/test';
import { API, call, FAKE_KEY, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

// AgriBot proposes a price; nothing is saved until the person presses Confirm. The card in the browser, the rules around it
// (own person only, once, cancel), and the audit trail.
const FAKE = `http://127.0.0.1:${process.env.E2E_AI_PORT ?? 8099}`;
test.describe.configure({ mode: 'serial' });

let staffToken = '';
let crop = '';

test('setup: the assistant is connected, a price encoder may use it, and a crop exists', async () => {
  const s = readState();
  expect((await call('PUT', '/tenant/ai/settings', { preset: 'custom', baseUrl: `${FAKE}/v1`, model: 'fake-model', apiKey: FAKE_KEY }, s.tokens.adminA)).status).toBe(200);
  expect((await call('POST', '/tenant/ai/test', undefined, s.tokens.adminA)).body).toMatchObject({ ok: true });
  expect((await call('PUT', '/tenant/ai/settings', { enabled: true }, s.tokens.adminA)).status).toBe(200);

  const made = await call('POST', '/tenant/staff', { email: `agribot.price.${s.run}@e2e.test`, firstName: 'Pia', lastName: 'Encoder', permissions: ['prices.record', 'ai.use'] }, s.tokens.adminA);
  expect([200, 201]).toContain(made.status);
  const acc = await call('POST', '/auth/accept-invite', { token: new URL(made.body.inviteLink).searchParams.get('token'), password: PASSWORD });
  staffToken = acc.body.token;

  crop = `Confirmcorn${s.run}`;
  expect((await call('POST', '/platform/crops', { name: crop, category: 'grains_cereals', defaultUnit: 'kg', units: ['kg', 'sack'], localNames: [] }, s.tokens.super)).status).toBe(201);
});

test('the card shows the details; nothing is saved until Confirm; the price is then recorded under the person with an AgriBot note', async ({ page }) => {
  const s = readState();
  await page.addInitScript((t) => localStorage.setItem('agriconnect_token', t), staffToken);
  const before = ((await call('GET', `/market-prices?cropName=${crop}`)).body as unknown[]).length;
  await page.goto('/dashboard');
  await page.getByRole('button', { name: 'Open AgriBot' }).click();
  const drawer = page.getByRole('complementary', { name: 'AgriBot' });
  await drawer.getByLabel('Your message').fill(`please propose price for ${crop} at 24.5`);
  await drawer.getByRole('button', { name: 'Send' }).click();

  const card = drawer.getByRole('region', { name: 'Record a market price' });
  await expect(card).toBeVisible();
  await expect(card.getByText(`Crop: ${crop}`)).toBeVisible();
  await expect(card.getByText(/24\.50 per kg/)).toBeVisible();
  await expect(card.getByText('Nothing is saved until you confirm.')).toBeVisible();
  expect(((await call('GET', `/market-prices?cropName=${crop}`)).body as unknown[]).length).toBe(before); // still nothing saved

  await card.getByRole('button', { name: 'Confirm' }).click();
  await expect(card.getByText(/Recorded: .*24\.50 per kg/)).toBeVisible();
  await expect(card.getByRole('button', { name: 'Confirm' })).toHaveCount(0); // single use

  const rows = (await call('GET', `/market-prices?cropName=${crop}`)).body as { price: number; marketLocation: string }[];
  expect(rows).toHaveLength(before + 1);
  expect(rows[rows.length - 1]).toMatchObject({ price: 24.5, marketLocation: 'E2E Public Market' });
  const audit = (await call('GET', '/audit-logs?action=price.record', undefined, s.tokens.adminA)).body as { items: { note?: string }[] };
  expect(audit.items.some((e) => (e.note ?? '').includes('AgriBot'))).toBe(true);
});

test('Cancel saves nothing, and nobody else can answer a proposal', async ({ page }) => {
  const s = readState();
  await page.addInitScript((t) => localStorage.setItem('agriconnect_token', t), staffToken);
  const before = ((await call('GET', `/market-prices?cropName=${crop}`)).body as unknown[]).length;
  await page.goto('/dashboard');
  await page.getByRole('button', { name: 'Open AgriBot' }).click();
  const drawer = page.getByRole('complementary', { name: 'AgriBot' });
  await drawer.getByLabel('Your message').fill(`please propose price for ${crop} at 26`);
  await drawer.getByRole('button', { name: 'Send' }).click();
  const card = drawer.getByRole('region', { name: 'Record a market price' });
  await expect(card.getByRole('button', { name: 'Cancel' })).toBeVisible();

  // the proposal's id is in the stored conversation; read it the way the browser would
  const convs = (await call('GET', '/ai/conversations', undefined, staffToken)).body as { id: string }[];
  const msgs = (await call('GET', `/ai/conversations/${convs[0].id}`, undefined, staffToken)).body as { actions?: { actionId?: string }[] }[];
  const id = msgs.flatMap((m) => m.actions ?? []).map((a) => a.actionId).filter(Boolean).pop()!;
  for (const [who, token] of [['own admin', s.tokens.adminA], ['other municipality admin', s.tokens.adminB]] as const) {
    expect((await call('POST', `/ai/actions/${id}/confirm`, undefined, token)).status, who).toBe(404);
    expect((await call('POST', `/ai/actions/${id}/cancel`, undefined, token)).status, who).toBe(404);
  }

  await card.getByRole('button', { name: 'Cancel' }).click();
  await expect(card.getByText('Cancelled.')).toBeVisible();
  expect((await call('POST', `/ai/actions/${id}/confirm`, undefined, staffToken)).status).toBe(404); // a cancelled proposal never runs
  expect(((await call('GET', `/market-prices?cropName=${crop}`)).body as unknown[]).length).toBe(before);
  void API;
});
