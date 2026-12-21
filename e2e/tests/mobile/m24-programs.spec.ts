import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { expect, test } from '../../helpers/fixtures';
import { API, call } from '../../helpers/api';
import { readState } from '../../helpers/state';
import { refuse, freshFarmer, makeFarm, noSideScroll, openAs, targetsAndText, verifyFarm } from '../../helpers/pwa';

// Phone Programs (PRG-1 to PRG-6, X-2, X-3, X-5): browse, apply, my applications, beneficiary list, offline.
test.describe.configure({ mode: 'serial' });
test.setTimeout(120_000);

const STAMP = Date.now().toString(36);
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
const day = (n: number) => new Date(Date.now() + n * 86_400_000).toISOString().slice(0, 10);
let farmer = '';
let soon = ''; let plain = ''; let closed = ''; let needFarm = ''; let listProg = ''; let other = '';
const T = (n: string) => `${n} ${STAMP}`;

async function program(token: string, body: Record<string, unknown>): Promise<string> {
  const r = await call('POST', '/programs', { description: 'Seeds for farmers', agency: 'MAO', eligibilityCriteria: [], requiredDocuments: [], ...body }, token);
  expect(r.status, JSON.stringify(r.body)).toBeLessThan(300);
  return r.body.id as string;
}
const apps = async (token: string) => (await call('GET', '/programs/applications/my', undefined, token)).body as { id: string; programId: string; rsbsaNumber: string; submittedDocs: string[]; status: string; farmSizeHectares: number }[];
async function axe(page: Page, label: string) {
  const bad = (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()).violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 100)}`);
  expect(bad, label).toEqual([]);
}
async function fillCard(page: Page) {
  await page.getByLabel('RSBSA Card / Stub Photo').setInputFiles({ name: 'card.png', mimeType: 'image/png', buffer: PNG });
}

test('setup: programs of both towns and a fresh farmer', async () => {
  const s = readState();
  farmer = await freshFarmer('prg');
  soon = await program(s.tokens.adminA, { title: T('Soon Seeds'), deadline: day(5) });
  plain = await program(s.tokens.adminA, { title: T('Plain Fertilizer'), deadline: day(60) });
  closed = await program(s.tokens.adminA, { title: T('Old Subsidy'), deadline: day(60) });
  expect((await call('PUT', `/programs/${closed}/status`, { status: 'closed' }, s.tokens.adminA)).status).toBeLessThan(300);
  needFarm = await program(s.tokens.adminA, { title: T('Verified Farm Grant'), deadline: day(60), requireVerifiedFarm: true });
  listProg = await program(s.tokens.adminA, { title: T('Beneficiary Roll'), deadline: day(60), type: 'beneficiary_list' });
  const form = new FormData();
  form.append('file', new Blob([`%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF ${STAMP}`], { type: 'application/pdf' }), 'roll.pdf');
  const up = await fetch(`${API}/api/programs/${listProg}/list`, { method: 'PUT', headers: { Authorization: `Bearer ${s.tokens.adminA}` }, body: form });
  expect(up.status, await up.clone().text()).toBe(200);
  other = await program(s.tokens.adminB, { title: T('Other Town Program'), deadline: day(60) });
});

test('only farmers see it: another role gets a plain note and no programs call', async ({ page }) => {
  const s = readState();
  const calls: string[] = [];
  page.on('request', (r) => { if (/\/api\/programs/.test(r.url())) calls.push(r.url()); });
  await openAs(page, s.tokens.supplierA, '/programs');
  await expect(page.getByText('This screen is for farmer accounts. Staff use the website.')).toBeVisible();
  expect(calls).toEqual([]);
});

test('PRG-1/2 the list shows my town only, with deadlines only when set, chips, search, and the honest states', async ({ page }) => {
  await openAs(page, farmer, '/programs');
  await expect(page).toHaveTitle('Programs · AgriConnect');
  await expect(page.getByRole('heading', { name: T('Soon Seeds') })).toBeVisible();
  await expect(page.getByRole('heading', { name: T('Other Town Program') })).toHaveCount(0);
  const soonCard = page.getByRole('listitem').filter({ hasText: T('Soon Seeds') });
  await expect(soonCard).toContainText('Deadline:');
  await expect(soonCard.getByRole('button', { name: 'Apply' })).toBeVisible();
  const roll = page.getByRole('listitem').filter({ hasText: T('Beneficiary Roll') });
  await expect(roll).not.toContainText('Deadline');
  await expect(roll.getByRole('button', { name: 'View list' })).toBeVisible();
  await expect(roll.getByRole('button', { name: 'Apply' })).toHaveCount(0);
  await expect(page.getByRole('listitem').filter({ hasText: T('Old Subsidy') })).toContainText('Closed');

  await page.getByRole('button', { name: 'Closing in 14 days' }).click();
  await expect(page.getByRole('heading', { name: T('Soon Seeds') })).toBeVisible();
  await expect(page.getByRole('heading', { name: T('Plain Fertilizer') })).toHaveCount(0);
  await page.getByRole('button', { name: 'Closing in 14 days' }).click();
  await page.getByLabel('Search programs').fill('zzz-none');
  await expect(page.getByText('No programs match your search.')).toBeVisible();
  await page.getByLabel('Search programs').fill('plain fert');
  await expect(page.getByRole('heading', { name: T('Plain Fertilizer') })).toBeVisible();

  // another town's program is "not available", like an unknown id
  for (const id of [other, '000000000000000000000000']) {
    await page.goto(`/programs/${id}`);
    await expect(page.getByText('This program is not available.')).toBeVisible();
  }
  // details come from the list; a verified-farm program points to My Farms
  await page.goto(`/programs/${needFarm}`);
  await expect(page.getByText('This program needs a farm that your municipality has verified.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Go to My Farms' })).toBeVisible();
});

test('PRG-1 an empty town and a failed load are different screens; the server text is shown as it is', async ({ page }) => {
  await openAs(page, farmer, '/dashboard');
  await page.route('**/api/programs', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: '[]', headers: { 'access-control-allow-origin': r.request().headers()['origin'] ?? '*', 'access-control-allow-credentials': 'true', vary: 'Origin' } }));
  await page.goto('/programs');
  await expect(page.getByText('No programs are open in your town right now. Check again later.')).toBeVisible();
  await page.unroute('**/api/programs');
  const msg = "your municipality's AgriConnect service is not active right now, so programs are unavailable. The marketplace is not affected";
  await page.route('**/api/programs', (r) => refuse(r, 403, msg));
  await page.goto('/programs');
  await expect(page.getByRole('alert')).toContainText(msg);
  await expect(page.getByRole('button', { name: 'Try again' })).toBeVisible();
  await expect(page.getByText('No programs are open')).toHaveCount(0);
  await page.unroute('**/api/programs');
  // a server fault with a saved copy shows the copy and says so; with nothing saved it is an error, never the empty screen
  await page.route('**/api/programs', (r) => refuse(r, 500, 'boom'));
  await page.goto('/programs');
  await expect(page.getByText(/Saved copy from/)).toBeVisible();
  await page.unroute('**/api/programs');
  await openAs(page, await freshFarmer('prgnone'), '/dashboard');
  await page.route('**/api/programs', (r) => refuse(r, 500, 'boom'));
  await page.goto('/programs');
  await expect(page.getByRole('alert')).toBeVisible();
  await expect(page.getByText('No programs are open')).toHaveCount(0);
});

test('PRG-3 apply: checks first, keeps the form on a refusal, sends a private card, and shows the real application', async ({ page }) => {
  await openAs(page, farmer, `/programs/${plain}/apply`);
  await page.getByRole('button', { name: 'Send application' }).click();
  await expect(page.getByRole('alert')).toContainText('RSBSA number');
  await page.getByLabel('RSBSA number').fill(`RS-${STAMP}`);
  await page.getByRole('button', { name: 'Send application' }).click();
  await expect(page.getByRole('alert')).toContainText('size');
  await expect(page.getByLabel('Farm size (hectares)')).toHaveValue(''); // no invented defaults
  await expect(page.getByLabel(/Crops grown/)).toHaveValue('');
  await page.getByLabel('Farm size (hectares)').fill('1.5');
  await page.getByLabel(/Crops grown/).fill('rice, corn');
  await page.getByRole('button', { name: 'Send application' }).click();
  await expect(page.getByRole('alert')).toContainText('photo');
  await fillCard(page);

  // a refusal keeps the form and says the server's words (429 gets a wait)
  await page.route(`**/api/programs/${plain}/applications`, (r) => refuse(r, 429, 'too many applications', { 'retry-after': '3600' }), { times: 1 });
  await page.getByRole('button', { name: 'Send application' }).click();
  await expect(page.getByRole('alert')).toContainText('too many applications');
  await expect(page.getByRole('alert')).toContainText('Try again in about 1 hour');
  await expect(page.getByLabel('RSBSA number')).toHaveValue(`RS-${STAMP}`);
  expect((await apps(farmer)).length).toBe(0);

  await page.getByRole('button', { name: 'Send application' }).click();
  await expect(page.getByRole('heading', { name: 'Application sent' })).toBeVisible();
  const mine = (await apps(farmer)).filter((a) => a.programId === plain);
  expect(mine).toHaveLength(1);
  expect(mine[0].rsbsaNumber).toBe(`RS-${STAMP}`);
  expect(mine[0].submittedDocs.some((d) => d.startsWith('/api/files/'))).toBe(true); // the card is private, never a public address
  expect(JSON.stringify(mine[0].submittedDocs)).not.toContain('/uploads/');
  await expect(page.getByText('Sent', { exact: true })).toBeVisible();
});

test('PRG-3 a lost answer never makes a second application: the retry looks first', async ({ page }) => {
  await openAs(page, farmer, `/programs/${soon}/apply`);
  let posts = 0;
  await page.route(`**/api/programs/${soon}/applications`, async (route) => {
    posts++;
    if (posts === 1) { await route.fetch(); await route.abort('connectionreset'); return; } // the server saved it, the phone never heard
    await route.continue();
  });
  await page.getByLabel('RSBSA number').fill(`RS2-${STAMP}`);
  await page.getByLabel('Farm size (hectares)').fill('2');
  await page.getByLabel(/Crops grown/).fill('rice');
  await fillCard(page);
  await page.getByRole('button', { name: 'Send application' }).click();
  await expect(page.getByRole('alert')).toBeVisible();
  await page.getByRole('button', { name: 'Send application' }).click();
  await expect(page.getByRole('heading', { name: 'Application sent' })).toBeVisible();
  expect(posts).toBe(1);
  expect((await apps(farmer)).filter((a) => a.programId === soon)).toHaveLength(1);
});

test('PRG-2 an applied program shows its status and no Apply; a closed one cannot be applied to', async ({ page }) => {
  await openAs(page, farmer, '/programs');
  const card = page.getByRole('listitem').filter({ hasText: T('Plain Fertilizer') });
  await expect(card).toContainText('Applied:');
  await expect(card.getByRole('button', { name: 'Apply' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Applied', exact: true }).click();
  await expect(page.getByRole('heading', { name: T('Soon Seeds') })).toBeVisible();
  await expect(page.getByRole('heading', { name: T('Old Subsidy') })).toHaveCount(0);
  await page.goto(`/programs/${plain}`);
  await page.getByRole('button', { name: 'See my application' }).click();
  await expect(page).toHaveURL(/\/programs\/applications$/);
  await page.goto(`/programs/${closed}/apply`);
  await expect(page.getByText('Closed')).toBeVisible();
});

test('PRG-3 a program that needs a verified farm: no verified farm blocks Submit, a verified one is chosen and its numbers are used', async ({ page }) => {
  const f2 = await freshFarmer('prgfarm');
  await openAs(page, f2, `/programs/${needFarm}/apply`);
  await expect(page.getByText('You have no verified farm yet.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Send application' })).toBeDisabled();
  const sentId = await makeFarm(f2, 'Waiting plot', 125.13, 8.15, true); // sent but not verified: still not usable here
  await page.reload();
  await expect(page.getByRole('option', { name: /Waiting plot/ })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Send application' })).toBeDisabled();
  await verifyFarm(sentId);
  await page.reload();
  await page.getByLabel(/Apply with one of my farms/).selectOption({ index: 1 });
  await expect(page.getByLabel('Farm size (hectares)')).toHaveCount(0); // the farm's numbers replace what would be typed
  await page.getByLabel('RSBSA number').fill(`RS3-${STAMP}`);
  await fillCard(page);
  await page.getByRole('button', { name: 'Send application' }).click();
  await expect(page.getByRole('heading', { name: 'Application sent' })).toBeVisible();
  const mine = (await apps(f2)).find((a) => a.programId === needFarm)!;
  expect(mine.farmSizeHectares).toBeGreaterThan(0.5);
});

test('X-3 offline: the form says why it cannot send, and nothing is queued', async ({ page }) => {
  const f3 = await freshFarmer('prgoff');
  await openAs(page, f3, `/programs/${soon}/apply`);
  await page.getByLabel('RSBSA number').fill('x');
  await page.context().setOffline(true);
  await expect(page.getByText('You are offline. Connect to the internet to send an application.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Send application' })).toBeDisabled();
  const queued = await page.evaluate(async () => {
    const open = indexedDB.open('AgriConnectDB');
    const db: IDBDatabase = await new Promise((res, rej) => { open.onsuccess = () => res(open.result); open.onerror = () => rej(open.error); });
    const n: number = await new Promise((res) => { const r = db.transaction('offlineQueue').objectStore('offlineQueue').count(); r.onsuccess = () => res(r.result); });
    db.close();
    return n;
  });
  expect(queued).toBe(0);
  await page.context().setOffline(false);
});

test('PRG-3 leaving a half-filled form asks first', async ({ page }) => {
  await openAs(page, await freshFarmer('prgleave'), `/programs/${soon}/apply`);
  await page.getByRole('button', { name: 'Back' }).click(); // nothing typed: leaves at once
  await expect(page).toHaveURL(new RegExp(`/programs/${soon}$`));
  await page.goto(`/programs/${soon}/apply`);
  await page.getByLabel('RSBSA number').fill('half');
  await page.getByRole('button', { name: 'Back' }).click();
  await expect(page.getByRole('dialog', { name: 'Leave without sending?' })).toBeVisible();
  await page.getByRole('button', { name: 'Go back' }).click();
  await expect(page.getByLabel('RSBSA number')).toHaveValue('half');
  await page.getByRole('button', { name: 'Back' }).click();
  await page.getByRole('button', { name: 'Leave' }).click();
  await expect(page).toHaveURL(new RegExp(`/programs/${soon}$`));
});

test('PRG-4 my applications: words, the municipality note, a private card photo, expired links, and a notification that opens Programs', async ({ page }) => {
  const s = readState();
  const mine = (await apps(farmer)).find((a) => a.programId === plain)!;
  const rev = await call('PUT', `/programs/applications/${mine.id}/status`, { status: 'approved', remarks: 'Come on Monday' }, s.tokens.adminA);
  expect(rev.status, JSON.stringify(rev.body)).toBeLessThan(300);
  await openAs(page, farmer, '/programs/applications');
  await expect(page).toHaveTitle('My applications · AgriConnect');
  const card = page.getByRole('listitem').filter({ hasText: T('Plain Fertilizer') });
  await expect(card).toContainText('Approved');
  await expect(card).toContainText('Note from your municipality');
  await expect(card).toContainText('Come on Monday');
  await expect(card.getByRole('img', { name: 'Your RSBSA card photo' })).toBeVisible();
  await expect(page.getByRole('listitem').first()).toContainText(T('Soon Seeds')); // newest first

  await page.route('**/api/files/**', (r) => r.fulfill({ status: 403, body: 'expired' }));
  await page.reload();
  await expect(page.getByText('The photo link expired. Reload.').first()).toBeVisible();
  await page.unroute('**/api/files/**');

  // Q5: the decision notification's link opens a screen that exists
  await page.goto('/dashboard');
  await page.getByRole('button', { name: 'Notifications' }).click();
  await page.getByText(/application/i).first().click();
  await expect(page).toHaveURL(/\/programs$/);
  await expect(page.getByRole('heading', { name: T('Plain Fertilizer') })).toBeVisible();
});

test('PRG-5 the beneficiary list is fetched only on tap, opened from a Blob, and disabled offline', async ({ page }) => {
  const listCalls: string[] = [];
  page.on('request', (r) => { if (/\/api\/programs\/[0-9a-f]{24}\/list/.test(r.url())) listCalls.push(r.method()); });
  await openAs(page, farmer, `/programs/${listProg}`);
  await expect(page.getByRole('heading', { name: 'Beneficiary list' })).toBeVisible();
  expect(listCalls).toEqual([]); // not prefetched
  await page.getByRole('button', { name: 'View list' }).click();
  await expect(page.getByRole('link', { name: 'Open' })).toHaveAttribute('href', /^blob:/);
  await expect(page.getByRole('link', { name: 'Download' })).toBeVisible();
  expect(listCalls).toEqual(['GET']);
  // nothing of the PDF is left in Cache Storage or IndexedDB
  const stored = await page.evaluate(async () => {
    const names = await caches.keys();
    let hit = false;
    for (const n of names) for (const k of await (await caches.open(n)).keys()) if (/\/list/.test(k.url)) hit = true;
    return hit;
  });
  expect(stored).toBe(false);

  await page.goto(`/programs/${listProg}`);
  await page.context().setOffline(true);
  await expect(page.getByRole('button', { name: 'View list' })).toBeDisabled();
  await expect(page.getByText('You are offline. Connect to the internet to open the list.')).toBeVisible();
  await page.context().setOffline(false);
  // no Apply on a list program, and a refusal reads as the server's words
  await expect(page.getByRole('button', { name: 'Apply' })).toHaveCount(0);
  await page.route('**/api/programs/*/list', (r) => refuse(r, 404, 'not found'));
  await page.getByRole('button', { name: 'View list' }).click();
  await expect(page.getByRole('alert')).toContainText('not found');
});

test('PRG-6 offline read: a saved copy with a note, and no signed card link in the saved data', async ({ page }) => {
  await openAs(page, farmer, '/programs/applications');
  await expect(page.getByRole('img', { name: 'Your RSBSA card photo' }).first()).toBeVisible();
  await page.goto('/programs');
  await expect(page.getByRole('heading', { name: T('Soon Seeds') })).toBeVisible();
  await page.route(/\/api\/programs/, (r) => r.abort());
  await page.goto('/programs');
  await expect(page.getByText(/Saved copy from/)).toBeVisible();
  await expect(page.getByRole('heading', { name: T('Soon Seeds') })).toBeVisible();
  await page.goto('/programs/applications');
  await expect(page.getByText(/Saved copy from/)).toBeVisible();
  await expect(page.getByRole('img', { name: 'Your RSBSA card photo' })).toHaveCount(0);
  const rows = await page.evaluate(async () => {
    const open = indexedDB.open('AgriConnectDB');
    const db: IDBDatabase = await new Promise((res, rej) => { open.onsuccess = () => res(open.result); open.onerror = () => rej(open.error); });
    const all: { key: string; json: string }[] = await new Promise((res) => { const r = db.transaction('apiCache').objectStore('apiCache').getAll(); r.onsuccess = () => res(r.result); });
    db.close();
    return all;
  });
  expect(rows.find((r) => r.key === 'programs:apps')).toBeTruthy();
  expect(rows.map((r) => r.json).join(' ')).not.toContain('/api/files/');
  expect(rows.find((r) => r.key === 'programs:apps')!.json).not.toContain('RS-'); // the RSBSA number is not kept either
});

test('X-2 layout at 360 px and axe on every Programs screen', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 740 });
  await openAs(page, farmer, '/programs');
  await expect(page.getByRole('heading', { name: T('Soon Seeds') })).toBeVisible();
  for (const path of ['/programs', `/programs/${plain}`, `/programs/${soon}/apply`, '/programs/applications', `/programs/${listProg}`]) {
    await page.goto(path);
    await page.waitForLoadState('networkidle');
    await noSideScroll(page);
    await targetsAndText(page);
    await axe(page, path);
  }
});
