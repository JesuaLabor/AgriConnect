import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { expect, test, signIn } from '../helpers/fixtures';
import { call, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

// The farm calendar: real, saved, private to the farmer; status comes from the date; nothing made up.
test.setTimeout(120_000);

async function member(role: 'farmer' | 'buyer', tag: string) {
  const s = readState();
  const email = `${tag}.${Date.now()}.${Math.floor(Math.random() * 1e6)}@e2e.test`;
  const inv = await call('POST', '/tenant/invites', { email, firstName: tag, lastName: 'Calendar', role }, s.tokens.adminB);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const accepted = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  expect(accepted.status, JSON.stringify(accepted.body)).toBeLessThan(300);
  return accepted.body.token as string;
}
const ymd = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
const daysFromNow = (n: number) => { const d = new Date(); d.setDate(d.getDate() + n); return ymd(d); };
const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
const monthTitle = (d: Date) => `${MONTHS[d.getMonth()]} ${d.getFullYear()}`;
const add = (token: string, title: string, date: string, kind = 'other') => call('POST', '/farm-calendar/activities', { kind, title, date }, token);

async function seriousProblems(page: Page) {
  const found = (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()).violations;
  return found.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 120)}`);
}

test('a new farmer starts empty, adds from a template, ticks it off, edits it and deletes it', async ({ browser }) => {
  const token = await member('farmer', 'cal');
  const ctx = await browser.newContext();
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto('/finances#calendar');
  const now = new Date();

  // nothing made up
  await expect(page.getByRole('button', { name: /Farm Calendar/ })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByText(`Plan your first activity for ${monthTitle(now)}`)).toBeVisible();
  for (const fake of ['Planting (Tomato & Corn)', 'Main Crop Harvest', 'September 8', 'Fertilizing Application']) await expect(page.getByText(fake)).toHaveCount(0);
  expect(await seriousProblems(page), 'empty calendar').toEqual([]);

  // a template opens the form pre-filled; nothing is saved until Add to calendar
  await page.getByRole('button', { name: 'Planting', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByLabel('Kind of work')).toHaveValue('planting');
  await expect(dialog.getByLabel('What is the work?')).toHaveValue('Planting');
  expect(((await call('GET', '/farm-calendar/activities', undefined, token)).body as unknown[]).length).toBe(0);
  await dialog.getByLabel('What is the work?').fill('');
  await dialog.getByRole('button', { name: 'Add to calendar' }).click();
  await expect(dialog.getByText('Write what the work is.')).toBeVisible();
  expect(await seriousProblems(page), 'dialog with an error').toEqual([]);
  await dialog.getByLabel('What is the work?').fill('Transplant tomato seedlings');
  await dialog.getByLabel('Crop (optional)').fill('Tomato');
  await dialog.getByRole('button', { name: 'Add to calendar' }).click();
  await expect(page.getByText('Activity added')).toBeVisible();

  // it is today's work, and saved
  const row = page.locator('.cal-row').filter({ hasText: 'Transplant tomato seedlings' });
  await expect(row).toBeVisible();
  await expect(row.getByText('Today', { exact: true }).first()).toBeVisible();
  await expect(page.getByText(`1 to do and 0 done in ${monthTitle(now)}.`)).toBeVisible();
  expect(await seriousProblems(page), 'calendar with an activity').toEqual([]);
  await page.reload();
  await expect(row).toBeVisible();

  // tick off, filter, undo
  const tick = row.getByRole('button', { name: 'Mark done: Transplant tomato seedlings' });
  await tick.click();
  await expect(tick).toHaveAttribute('aria-pressed', 'true'); // the name stays, the state is aria-pressed
  await expect(page.getByText(`0 to do and 1 done in ${monthTitle(now)}.`)).toBeVisible();
  await page.getByRole('button', { name: 'To do', exact: true }).click();
  await expect(row).toHaveCount(0);
  await page.getByRole('button', { name: 'Done', exact: true }).click();
  await expect(row).toBeVisible();
  await page.getByRole('button', { name: 'All', exact: true }).click();
  await tick.click(); // undo
  await expect(tick).toHaveAttribute('aria-pressed', 'false');

  // edit
  await row.getByRole('button', { name: 'Edit: Transplant tomato seedlings' }).click();
  await dialog.getByLabel('Kind of work').selectOption('harvest');
  await dialog.getByLabel('What is the work?').fill('Harvest ripe tomatoes');
  await dialog.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Activity updated')).toBeVisible();
  const edited = page.locator('.cal-row').filter({ hasText: 'Harvest ripe tomatoes' });
  await expect(edited).toContainText('Harvest');
  await expect(page.locator('.cal-row').filter({ hasText: 'Transplant tomato seedlings' })).toHaveCount(0);

  // delete asks first
  await edited.getByRole('button', { name: 'Delete: Harvest ripe tomatoes' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Keep it' }).click();
  await expect(edited).toBeVisible();
  await edited.getByRole('button', { name: 'Delete: Harvest ripe tomatoes' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete activity' }).click();
  await expect(page.getByText('Activity deleted')).toBeVisible();
  await expect(edited).toHaveCount(0);
  await ctx.close();
});

test('status comes from the date: an open activity in the past is overdue, and the month moves', async ({ browser }) => {
  const token = await member('farmer', 'calst');
  expect((await add(token, 'Spray the beans', daysFromNow(-3), 'pest_control')).status).toBe(201);
  expect((await add(token, 'Water the nursery', daysFromNow(0), 'irrigation')).status).toBe(201);
  const next = new Date(); next.setDate(1); next.setMonth(next.getMonth() + 1);
  expect((await add(token, 'Plant next month', ymd(next), 'planting')).status).toBe(201);

  const ctx = await browser.newContext();
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto('/finances#calendar');
  await expect(page.getByText('1 activity is overdue and not marked done.')).toBeVisible();
  await page.getByRole('button', { name: 'Show them' }).click();
  const late = page.locator('.cal-row').filter({ hasText: 'Spray the beans' });
  await expect(late).toContainText('Overdue');
  await expect(late).toContainText('3 days overdue');
  await page.getByRole('button', { name: 'Today', exact: true }).click(); // back to this month, with today selected
  await expect(page.locator('.cal-row').filter({ hasText: 'Water the nursery' })).toContainText('Today');
  await expect(page.locator('.cal-row').filter({ hasText: 'Spray the beans' })).toHaveCount(0); // only today is shown while a day is selected
  await page.getByRole('button', { name: 'Show the whole month' }).click();

  // the next month
  await page.getByRole('button', { name: 'Next month' }).click();
  await expect(page.getByRole('heading', { name: monthTitle(next), level: 2 }).first()).toBeVisible();
  await expect(page.locator('.cal-row').filter({ hasText: 'Plant next month' })).toBeVisible();
  // a day with an activity is marked on the grid and picks the agenda
  await page.getByRole('button', { name: new RegExp(`^${MONTHS[next.getMonth()].slice(0, 3)} 1, ${next.getFullYear()}, 1 activity`) }).click();
  await expect(page.getByRole('button', { name: 'Add on this day' })).toBeVisible();
  await expect(page.getByRole('heading', { level: 2, name: /^[A-Z][a-z]+day, [A-Z][a-z]+ 1$/ })).toBeVisible(); // the agenda is now that one day
  await expect(page.locator('.cal-row')).toHaveCount(1);
  await page.getByRole('button', { name: 'Previous month' }).click();
  await expect(page.locator('.cal-row').filter({ hasText: 'Plant next month' })).toHaveCount(0);
  await ctx.close();
});

test('Coming up on the overview lists the next things to do, or says there are none', async ({ browser }) => {
  const token = await member('farmer', 'calup');
  const ctx = await browser.newContext();
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto('/finances');
  await expect(page.getByText('Nothing planned for the next 2 weeks.')).toBeVisible();
  expect((await add(token, 'Fertilize the corn', daysFromNow(1), 'fertilizing')).status).toBe(201);
  expect((await add(token, 'Far away job', daysFromNow(40))).status).toBe(201);
  await page.reload();
  const card = page.getByRole('region', { name: 'Coming up on the farm' });
  await expect(card).toContainText('Fertilize the corn');
  await expect(card).toContainText('Tomorrow');
  await expect(card).not.toContainText('Far away job');
  await card.getByRole('button', { name: 'Open calendar' }).click();
  await expect(page).toHaveURL(/#calendar$/);
  await ctx.close();
});

test('a calendar is private to its farmer, the server checks every value, and a buyer is turned away', async ({ browser }) => {
  const s = readState();
  const owner = await member('farmer', 'calown');
  const made = await add(owner, 'Private plan', daysFromNow(2));
  expect(made.status, JSON.stringify(made.body)).toBe(201);
  const id = made.body.id as string;

  const other = (await call('GET', '/farm-calendar/activities', undefined, s.tokens.farmerA)).body as { title: string }[];
  expect(other.some((a) => a.title === 'Private plan')).toBe(false);
  expect((await call('PUT', `/farm-calendar/activities/${id}`, { kind: 'other', title: 'Hijacked', date: daysFromNow(2) }, s.tokens.farmerA)).status).toBe(404);
  expect((await call('POST', `/farm-calendar/activities/${id}/done`, { done: true }, s.tokens.farmerA)).status).toBe(404);
  expect((await call('DELETE', `/farm-calendar/activities/${id}`, undefined, s.tokens.farmerA)).status).toBe(404);
  expect((await call('POST', `/farm-calendar/activities/${id}/done`, {}, owner)).status).toBe(400); // a body without done must not mean "not done"
  expect((await call('POST', `/farm-calendar/activities/${id}/done`, { finished: true }, owner)).status).toBe(400);
  const mine = (await call('GET', '/farm-calendar/activities', undefined, owner)).body as { title: string; done: boolean }[];
  expect(mine).toHaveLength(1);
  expect(mine[0]).toMatchObject({ title: 'Private plan', done: false });

  const bad = async (body: object) => (await call('POST', '/farm-calendar/activities', body, owner)).status;
  expect(await bad({ kind: 'party', title: 'x', date: daysFromNow(1) })).toBe(400);
  expect(await bad({ kind: 'other', title: '   ', date: daysFromNow(1) })).toBe(400);
  expect(await bad({ kind: 'other', title: 'x', date: 'September 25' })).toBe(400);
  expect(await bad({ kind: 'other', title: 'x', date: '2099-01-01' })).toBe(400);
  expect((await call('GET', '/farm-calendar/activities?startDate=2026-13-01', undefined, owner)).status).toBe(400);

  const buyer = await member('buyer', 'calbuy');
  expect((await call('GET', '/farm-calendar/activities', undefined, buyer)).status).toBe(403);
  const ctx = await browser.newContext();
  await signIn(ctx, buyer);
  const page = await ctx.newPage();
  await page.goto('/finances#calendar');
  await expect(page.getByText('This page is for farmer accounts.')).toBeVisible();
  await ctx.close();
});

test('on a phone the calendar fits the width and the dialog is usable', async ({ browser }) => {
  const token = await member('farmer', 'calphone');
  expect((await add(token, 'Phone job', daysFromNow(0), 'irrigation')).status).toBe(201);
  const ctx = await browser.newContext({ viewport: { width: 390, height: 800 } });
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto('/finances#calendar');
  await expect(page.locator('.cal-row')).toHaveCount(1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  const cells = await page.locator('.cal-cell').evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return [r.width, r.height, r.right]; }));
  for (const [w, h, right] of cells) { expect(w).toBeGreaterThanOrEqual(36); expect(h).toBeGreaterThanOrEqual(44); expect(right).toBeLessThanOrEqual(390.5); }
  await page.getByRole('button', { name: 'Add activity' }).click();
  const dialog = page.getByRole('dialog');
  const box = (await dialog.boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(390.5);
  expect(await seriousProblems(page), 'dialog on a phone').toEqual([]);
  await ctx.close();
});
