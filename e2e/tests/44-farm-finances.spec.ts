import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { expect, test, signIn } from '../helpers/fixtures';
import { call, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

// Farm finances: real, saved records; no sample numbers; a farmer sees only their own.
test.setTimeout(120_000);

async function member(role: 'farmer' | 'buyer', tag: string) {
  const s = readState();
  const email = `${tag}.${Date.now()}.${Math.floor(Math.random() * 1e6)}@e2e.test`;
  const inv = await call('POST', '/tenant/invites', { email, firstName: tag, lastName: 'Finance', role }, s.tokens.adminB);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const accepted = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  expect(accepted.status, JSON.stringify(accepted.body)).toBeLessThan(300);
  return accepted.body.token as string;
}
/** Serious and critical accessibility problems on what is on screen now (WCAG 2.1 A and AA). */
async function seriousProblems(page: Page) {
  const found = (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()).violations;
  return found.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 120)}`);
}
const ymd = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;

test('a new farmer starts empty, saves a sale and an expense that survive a reload, and can delete one', async ({ browser }) => {
  const token = await member('farmer', 'fin');
  const ctx = await browser.newContext();
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto('/finances');

  // nothing made up: no sample records, no invented comparison
  await expect(page.getByRole('heading', { name: 'Farm Earnings & Expenses' })).toBeVisible();
  await expect(page.getByText('No records for this month').first()).toBeVisible();
  await expect(page.locator('.fin-card-value')).toHaveText(['₱0.00', '₱0.00', '₱0.00']);
  for (const fake of ['Yellow Corn', 'Red Tomatoes', '14.2%', 'Healthy cash balance', 'Metro CDO']) await expect(page.getByText(fake)).toHaveCount(0);

  // the form says what is wrong, and saves nothing
  const toolbar = page.locator('.fin-toolbar');
  await toolbar.getByRole('button', { name: 'Add money earned' }).click();
  const dialog = page.getByRole('dialog');
  expect(await seriousProblems(page), 'empty page').toEqual([]);
  await dialog.getByRole('button', { name: 'Save record' }).click();
  await expect(dialog.getByText('Write what this record is for.')).toBeVisible();
  expect(await seriousProblems(page), 'dialog with errors').toEqual([]);
  await expect(dialog.getByText('Enter the amount in pesos.')).toBeVisible();
  await dialog.getByLabel('What is this for?').fill('Sold 100 kg tomatoes');
  await dialog.getByLabel('Amount in pesos').fill('0');
  await dialog.getByRole('button', { name: 'Save record' }).click();
  await expect(dialog.getByText('The amount must be more than zero.')).toBeVisible();
  await dialog.getByLabel('Amount in pesos').fill('2,50');
  await dialog.getByRole('button', { name: 'Save record' }).click();
  await expect(dialog.getByText(/commas only for thousands/)).toBeVisible(); // not saved as 250
  await dialog.getByLabel('Amount in pesos').fill('12.345');
  await dialog.getByRole('button', { name: 'Save record' }).click();
  await expect(dialog.getByText(/at most 2 decimals/)).toBeVisible();
  await dialog.getByLabel('Amount in pesos').fill('8,750.50');
  const future = new Date(); future.setDate(future.getDate() + 3);
  await dialog.getByLabel('Date').fill(ymd(future));
  await dialog.getByRole('button', { name: 'Save record' }).click();
  await expect(dialog.getByText('The date cannot be in the future.')).toBeVisible();
  expect(((await call('GET', '/finances/entries', undefined, token)).body as unknown[]).length).toBe(0);
  await dialog.getByLabel('Date').fill(ymd(new Date()));
  // a sale offers only the categories that fit a sale
  await expect(dialog.getByLabel('Category').locator('option')).toHaveText(['Produce sale', 'Other']);
  let listReads = 0;
  page.on('request', (r) => { if (r.method() === 'GET' && r.url().includes('/api/finances/entries')) listReads++; });
  await dialog.getByRole('button', { name: 'Save record' }).click();
  await expect(page.getByText('Sale saved')).toBeVisible();
  await page.waitForTimeout(1500);
  expect(listReads, 'saving reloads the numbers once, and showing the toast does not reload them again').toBe(1);
  await expect(dialog).toHaveCount(0);
  await expect(page.locator('.fin-card--in .fin-card-value')).toHaveText('₱8,750.50');

  // an expense: switch the side inside the form and the categories change
  await toolbar.getByRole('button', { name: 'Add money spent' }).click();
  await expect(page.getByRole('dialog').getByLabel('Category').locator('option')).toHaveText(['Seeds', 'Fertilizer', 'Labor', 'Equipment', 'Other']);
  await page.getByRole('dialog').getByLabel('What is this for?').fill('Bought 3 bags of fertilizer');
  await page.getByRole('dialog').getByLabel('Amount in pesos').fill('3000.25');
  await page.getByRole('dialog').getByRole('button', { name: 'Save record' }).click();
  await expect(page.getByText('Expense saved')).toBeVisible();
  await expect(page.locator('.fin-card--out .fin-card-value')).toHaveText('₱3,000.25');
  await expect(page.locator('.fin-card--net .fin-card-value')).toHaveText('₱5,750.25');
  await expect(page.getByText('Most spent on fertilizer')).toBeVisible();
  expect(await seriousProblems(page), 'filled overview').toEqual([]);

  // saved on the server: still there after a reload; the log lists both, newest first
  await page.reload();
  await expect(page.locator('.fin-card--net .fin-card-value')).toHaveText('₱5,750.25');
  await page.getByRole('button', { name: /Records Log/ }).click();
  await expect(page.locator('.fin-row')).toHaveCount(2);
  await expect(page.locator('.fin-row').first()).toContainText('Bought 3 bags of fertilizer');
  await expect(page.locator('.fin-row').first()).toContainText('Fertilizer');
  expect(await seriousProblems(page), 'records log').toEqual([]);
  await page.getByRole('button', { name: 'Money spent', exact: true }).click();
  await expect(page.locator('.fin-row')).toHaveCount(1);
  await page.getByRole('button', { name: 'All', exact: true }).click();

  // delete asks first, then the totals follow
  await page.getByRole('button', { name: 'Delete record: Bought 3 bags of fertilizer' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Keep it' }).click();
  await expect(page.locator('.fin-row')).toHaveCount(2);
  await page.getByRole('button', { name: 'Delete record: Bought 3 bags of fertilizer' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete record' }).click();
  await expect(page.getByText('Record deleted')).toBeVisible();
  await expect(page.locator('.fin-row')).toHaveCount(1);
  await expect(page.locator('.fin-card--out .fin-card-value')).toHaveText('₱0.00');
  await expect(page.locator('.fin-card--net .fin-card-value')).toHaveText('₱8,750.50');

  // the period chips: an old record only shows under All time
  expect((await call('POST', '/finances/entries', { type: 'income', category: 'produce_sale', title: 'Sold corn long ago', amount: 1000, date: '2020-06-15' }, token)).status).toBe(201);
  await page.reload();
  await page.getByRole('button', { name: /Records Log/ }).click();
  await expect(page.locator('.fin-row')).toHaveCount(1);
  await page.getByRole('button', { name: 'All time' }).click();
  await expect(page.locator('.fin-row')).toHaveCount(2);
  await expect(page.locator('.fin-card--in .fin-card-value')).toHaveText('₱9,750.50');
  await ctx.close();
});

test('records are private to their farmer, and a buyer is told the page is for farmers', async ({ browser }) => {
  const s = readState();
  const owner = await member('farmer', 'finown');
  const made = await call('POST', '/finances/entries', { type: 'expense', category: 'seeds', title: 'Private seed purchase', amount: 321, date: ymd(new Date()) }, owner);
  expect(made.status, JSON.stringify(made.body)).toBe(201);

  const other = (await call('GET', '/finances/entries', undefined, s.tokens.farmerA)).body as { title: string }[];
  expect(other.some((e) => e.title === 'Private seed purchase')).toBe(false);
  const del = await call('DELETE', `/finances/entries/${made.body.id}`, undefined, s.tokens.farmerA);
  expect(del.status).toBeGreaterThanOrEqual(400); // another farmer cannot delete it
  expect(((await call('GET', '/finances/entries', undefined, owner)).body as unknown[]).length).toBe(1);

  const buyer = await member('buyer', 'finbuy');
  expect((await call('GET', '/finances/entries', undefined, buyer)).status).toBe(403);
  const ctx = await browser.newContext();
  await signIn(ctx, buyer);
  const page = await ctx.newPage();
  await page.goto('/finances');
  await expect(page.getByText('This page is for farmer accounts.')).toBeVisible();
  await ctx.close();
});

test('on a phone the page fits the width and the dialog is usable', async ({ browser }) => {
  const token = await member('farmer', 'finphone');
  const ctx = await browser.newContext({ viewport: { width: 390, height: 800 } });
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto('/finances');
  await expect(page.locator('.fin-card')).toHaveCount(3);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.locator('.fin-toolbar').getByRole('button', { name: 'Add money earned' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toBeVisible();
  const box = (await dialog.boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(390.5);
  await dialog.getByLabel('What is this for?').fill('Sold lettuce');
  await dialog.getByLabel('Amount in pesos').fill('450');
  await dialog.getByRole('button', { name: 'Save record' }).click();
  await expect(page.locator('.fin-card--in .fin-card-value')).toHaveText('₱450.00');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await ctx.close();
});

test('the comparison with the earlier period uses the same days, not the whole earlier month', async ({ browser }) => {
  const token = await member('farmer', 'fincmp');
  const now = new Date();
  const day = (offsetMonths: number, d: number) => ymd(new Date(now.getFullYear(), now.getMonth() + offsetMonths, d));
  const add = (amount: number, date: string) => call('POST', '/finances/entries', { type: 'income', category: 'produce_sale', title: `Sale ${date}`, amount, date }, token);
  expect((await add(1500, ymd(now))).status).toBe(201); // this month, today
  expect((await add(1000, day(-1, 1))).status).toBe(201); // last month, day 1: inside "the same days"
  if (now.getDate() < 28) expect((await add(5000, day(-1, 28))).status).toBe(201); // late last month: must NOT count against a month that has barely started
  const ctx = await browser.newContext();
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto('/finances');
  await expect(page.locator('.fin-card--in .fin-card-value')).toHaveText('₱1,500.00');
  await expect(page.getByText('50% more than the same days last month')).toBeVisible();
  await ctx.close();
});
