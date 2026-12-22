import type { Browser, Page } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { expect, test, signIn } from '../helpers/fixtures';
import { call, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

// Farm geotag adoption (web): the "how to mark your farm" walkthrough, a verifier marking a farm WITH a farmer, and the turnaround target.
// The marking flow is driven as a staff member holding only "Verify farm locations"; the change/delete case runs as the Municipal Admin of B.
test.describe.configure({ mode: 'serial' });
test.setTimeout(180_000);

const D = 0.00045;
const square = (lon: number, lat: number): [number, number][] => [[lon - D, lat - D], [lon + D, lat - D], [lon + D, lat + D], [lon - D, lat + D]];
const STAMP = Date.now().toString(36);
const FIRST = `assist${STAMP}`;
const SEEN = 'agriconnect_farm_howto_seen';

let farmer = '';
let verifier = '';

async function inviteFarmer(first: string): Promise<string> {
  const s = readState();
  const inv = await call('POST', '/tenant/invites', { email: `${first}.${Math.floor(Math.random() * 1e6)}@e2e.test`, firstName: first, lastName: 'Walker', role: 'farmer' }, s.tokens.adminB);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const ok = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  expect(ok.status, JSON.stringify(ok.body)).toBeLessThan(300);
  return ok.body.token as string;
}

async function open(browser: Browser, token: string, path: string, viewport?: { width: number; height: number }) {
  const ctx = await browser.newContext(viewport ? { viewport } : undefined);
  await ctx.route('**/api.mapbox.com/**', (r) => r.abort());
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto(path);
  return { ctx, page };
}

async function drawSquare(page: Page) {
  const zoomIn = page.getByRole('button', { name: 'Zoom in' });
  for (let i = 0; i < 8; i++) {
    await zoomIn.click();
    await page.waitForTimeout(450);
  }
  const box = (await page.locator('.fr-map').boundingBox())!;
  const cx = box.x + box.width / 2;
  const cy = box.y + box.height / 2;
  for (const [dx, dy] of [[-85, -85], [85, -85], [85, 85], [-85, 85]]) {
    await page.mouse.click(cx + dx, cy + dy);
    await page.waitForTimeout(120);
  }
}

async function serious(page: Page): Promise<string[]> {
  const res = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze();
  return res.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.target.join(' ')}`);
}

test('a farmer and a verifier exist', async () => {
  farmer = await inviteFarmer(FIRST);
  const s = readState();
  const inv = await call('POST', '/tenant/staff', { email: `assistver.${STAMP}@e2e.test`, firstName: 'assistver', lastName: 'Staff', preset: 'farm_verifier' }, s.tokens.adminB);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const ok = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  expect(ok.status, JSON.stringify(ok.body)).toBeLessThan(300);
  verifier = ok.body.token as string;
});

test('the walkthrough shows once, can be skipped, and comes back with "Show me again"', async ({ browser }) => {
  const { ctx, page } = await open(browser, await inviteFarmer(`howto${STAMP}`), '/farms', { width: 360, height: 740 });
  await expect(page.getByRole('heading', { name: 'My Farms', level: 1 })).toBeVisible();

  await page.getByRole('button', { name: /Mark a farm/ }).click();
  const dlg = page.getByRole('dialog', { name: 'How to mark your farm' });
  await expect(dlg).toBeVisible();
  await expect(dlg.getByText('Step 1 of 3')).toBeVisible();
  expect(await serious(page)).toEqual([]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  for (const b of await dlg.getByRole('button', { name: /^(Skip|Next|Back|Got it)$/ }).all()) expect((await b.boundingBox())!.height, 'tap target').toBeGreaterThanOrEqual(44);

  await dlg.getByRole('button', { name: 'Next' }).click();
  await expect(dlg.getByText('Step 2 of 3')).toBeVisible();
  await dlg.getByRole('button', { name: 'Back' }).click();
  await expect(dlg.getByText('Step 1 of 3')).toBeVisible();
  await dlg.getByRole('button', { name: 'Skip' }).click();
  await expect(dlg).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Save as a draft' })).toBeVisible(); // Skip still opens the editor
  expect(await page.evaluate((k) => localStorage.getItem(k), SEEN)).toBe('1');

  await page.reload();
  await page.getByRole('button', { name: /Mark a farm/ }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0); // seen: straight to the editor
  await expect(page.getByRole('button', { name: 'Save as a draft' })).toBeVisible();

  await page.reload();
  await page.getByRole('button', { name: 'Show me again how to mark a farm' }).click();
  await expect(page.getByRole('dialog', { name: 'How to mark your farm' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Show me again how to mark a farm' })).toBeFocused(); // focus goes back to what opened it; the editor did not open
  await ctx.close();
});

test('a verifier marks a farm with a farmer; the farmer sees the note and sends it with consent; the verifier can no longer change it', async ({ browser }) => {
  const team = await open(browser, verifier, '/lgu/farms');
  const page = team.page;
  await page.getByRole('button', { name: 'Help a farmer mark a farm' }).click();
  await expect(page.getByText('You have not marked a farm with anyone yet.')).toBeVisible();
  await page.getByRole('button', { name: /Mark a farm with a farmer/ }).click();
  expect(await serious(page)).toEqual([]);

  await page.getByLabel("Farmer's name").fill('a');
  await expect(page.getByRole('list', { name: 'Farmers found' })).toHaveCount(0); // 2 letters at least
  await page.getByLabel("Farmer's name").fill('zzzqq');
  await expect(page.getByText('No approved farmer found with that name.')).toBeVisible();
  await page.getByLabel("Farmer's name").fill(FIRST);
  await page.getByRole('button', { name: new RegExp(`${FIRST} Walker`) }).click();

  await expect(page.getByRole('heading', { name: 'Mark a farm with help' })).toBeVisible();
  await expect(page.getByText(/must check it and send it themselves/)).toBeVisible();
  await expect(page.getByLabel('Add a photo or PDF')).toHaveCount(0);
  await page.getByLabel('Farm name').fill('Helped paddy');
  await drawSquare(page);
  await page.getByRole('button', { name: 'Save as a draft' }).click();
  await expect(page.getByText('Saved as a draft for the farmer')).toBeVisible();
  const card = page.getByRole('listitem').filter({ hasText: 'Helped paddy' });
  await expect(card.getByText('Draft with the farmer')).toBeVisible();
  await expect(card.getByRole('button', { name: /Send/ })).toHaveCount(0); // staff can never send

  // the farmer sees the note and must agree before sending
  const f = await open(browser, farmer, '/farms');
  const mine = f.page.getByRole('listitem').filter({ hasText: 'Helped paddy' });
  await expect(mine.getByText('Marked with help from your municipality')).toBeVisible();
  await mine.getByRole('button', { name: /Send to my municipality/ }).click();
  const send = f.page.getByRole('dialog');
  await expect(send.getByRole('button', { name: 'Send for checking' })).toBeDisabled();
  await send.getByRole('checkbox').check();
  await send.getByRole('button', { name: 'Send for checking' }).click();
  await expect(f.page.getByText('Farm sent')).toBeVisible();
  await f.ctx.close();

  // after sending, it leaves the verifier's list of drafts
  await page.reload();
  await page.getByRole('button', { name: 'Help a farmer mark a farm' }).click();
  await expect(page.getByText('You have not marked a farm with anyone yet.')).toBeVisible(); // the list holds drafts only, so there is nothing left to change
  await team.ctx.close();
});

test('a verifier can change and delete a draft they marked, with a confirmation and no browser pop-up', async ({ browser }) => {
  const s = readState();
  const second = await inviteFarmer(`${FIRST}b`);
  const me = await call('GET', '/users/me', undefined, second);
  const made = await call('POST', '/lgu/farms/assist', { farmerId: me.body.id, name: 'Draft to remove', ring: square(125.14, 8.16), crops: ['rice'] }, s.tokens.adminB);
  expect(made.status, JSON.stringify(made.body)).toBe(201);

  const team = await open(browser, s.tokens.adminB, '/lgu/farms');
  const page = team.page;
  page.on('dialog', () => { throw new Error('a browser dialog was used'); });
  await page.getByRole('button', { name: 'Help a farmer mark a farm' }).click();
  const card = page.getByRole('listitem').filter({ hasText: 'Draft to remove' });
  await card.getByRole('button', { name: /Change/ }).click();
  await expect(page.getByLabel('Farm name')).toHaveValue('Draft to remove');
  await page.getByRole('button', { name: 'Cancel' }).click();
  await card.getByRole('button', { name: /Delete/ }).click();
  const dlg = page.getByRole('dialog', { name: 'Delete this draft?' });
  await dlg.getByRole('button', { name: 'Keep it' }).click();
  await expect(card).toBeVisible();
  await card.getByRole('button', { name: /Delete/ }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete draft' }).click();
  await expect(page.getByText('Draft deleted')).toBeVisible();
  await expect(card).toHaveCount(0);
  await team.ctx.close();
});

test('a stale save is refused with 409 and says so; a farmer\'s own edit ends the verifier\'s access', async ({ browser }) => {
  const s = readState();
  const token = await inviteFarmer(`${FIRST}c`);
  const me = await call('GET', '/users/me', undefined, token);
  const made = await call('POST', '/lgu/farms/assist', { farmerId: me.body.id, name: 'Stale draft', ring: square(125.16, 8.17), crops: ['rice'] }, s.tokens.adminB);
  expect(made.status, JSON.stringify(made.body)).toBe(201);
  const id = made.body.id as string;

  const team = await open(browser, s.tokens.adminB, '/lgu/farms');
  const page = team.page;
  await page.getByRole('button', { name: 'Help a farmer mark a farm' }).click();
  await page.getByRole('listitem').filter({ hasText: 'Stale draft' }).getByRole('button', { name: /Change/ }).click();
  await expect(page.getByLabel('Farm name')).toHaveValue('Stale draft');
  // someone else with the same rights saves first (here: the API), so the screen's copy is out of date
  const first = await call('PUT', `/lgu/farms/assist/${id}`, { name: 'Stale draft 2', ring: square(125.16, 8.17), crops: ['rice'], version: made.body.version }, s.tokens.adminB);
  expect(first.status, JSON.stringify(first.body)).toBe(200);
  await page.getByLabel('Farm name').fill('Stale draft 3');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('The farmer has changed this farm since you opened it. Reload to see it.')).toBeVisible();
  await team.ctx.close();

  // the farmer edits it: it is the farmer's now
  const edited = await call('PUT', `/farms/${id}`, { name: 'Mine now', ring: square(125.16, 8.17), crops: ['rice'] }, token);
  expect(edited.status, JSON.stringify(edited.body)).toBe(200);
  const list = await call('GET', '/lgu/farms/assist', undefined, s.tokens.adminB);
  expect(JSON.stringify(list.body)).not.toContain(id);
  const late = await call('PUT', `/lgu/farms/assist/${id}`, { name: 'x', ring: square(125.16, 8.17), crops: [], version: edited.body.version }, s.tokens.adminB);
  expect(late.status).toBe(404);
});

test('the waiting list is oldest first and marks farms past the target; the admin can change the target', async ({ browser }) => {
  const s = readState();
  const token = await inviteFarmer(`wait${STAMP}`);
  for (const [name, lat] of [['Newer farm', 8.2], ['Older farm', 8.21]] as const) {
    const made = await call('POST', '/farms', { name, ring: square(125.15, lat), crops: ['rice'] }, token);
    expect(made.status).toBe(201);
    expect((await call('POST', `/farms/${made.body.id}/submit`, { acceptShare: true }, token)).status).toBe(200);
  }
  const ctx = await browser.newContext({ viewport: { width: 390, height: 800 } });
  await ctx.route('**/api.mapbox.com/**', (r) => r.abort());
  await signIn(ctx, s.tokens.adminB);
  const page = await ctx.newPage();

  await page.goto('/settings');
  const input = page.getByLabel('Days (1 to 30)');
  const before = await input.inputValue();
  await input.fill('40');
  await page.getByRole('button', { name: 'Save target' }).click();
  await expect(page.getByText('Enter a whole number of days from 1 to 30.')).toBeVisible();
  await input.fill('3');
  await page.getByRole('button', { name: 'Save target' }).click();
  await expect(page.getByText('Target saved')).toBeVisible();

  try {
    // the real list is brand new, so the browser sees the farms as sent 9 and 1 days ago (the server clock cannot be moved)
    await page.route(/\/api\/lgu\/farms\?status=submitted/, async (route) => {
      const res = await route.fetch();
      const list = (await res.json()) as { name: string; submittedAt: string }[];
      const ago = (d: number) => new Date(Date.now() - d * 86_400_000).toISOString();
      for (const f of list) f.submittedAt = f.name === 'Older farm' ? ago(9) : f.name === 'Newer farm' ? ago(1) : f.submittedAt;
      await route.fulfill({ response: res, json: list });
    });
    await page.goto('/lgu/farms');
    const rows = page.getByRole('list', { name: 'Waiting farms' }).getByRole('button');
    await expect(rows.filter({ hasText: 'Older farm' })).toContainText('Waiting 9 days, target 3');
    await expect(rows.filter({ hasText: 'Newer farm' })).not.toContainText('target');
    const names = await rows.allInnerTexts();
    expect(names.findIndex((t) => t.includes('Older farm'))).toBeLessThan(names.findIndex((t) => t.includes('Newer farm')));
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    expect(await serious(page)).toEqual([]);
  } finally {
    await page.unroute(/\/api\/lgu\/farms\?status=submitted/);
    await page.goto('/settings');
    await page.getByLabel('Days (1 to 30)').fill(before);
    await page.getByRole('button', { name: 'Save target' }).click();
    await expect(page.getByText('Target saved')).toBeVisible();
    await ctx.close();
  }
});
