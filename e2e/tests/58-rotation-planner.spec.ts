import type { Page } from '@playwright/test';
import { expect, test, signIn } from '../helpers/fixtures';
import { call, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

// The rotation planner: a farmer's planning aid. Stores nothing when suggesting; keeping a plan adds ordinary activities to the farmer's own calendar.
test.setTimeout(120_000);

async function member(role: 'farmer' | 'buyer', tag: string) {
  const s = readState();
  const email = `${tag}.${Date.now()}.${Math.floor(Math.random() * 1e6)}@e2e.test`;
  const inv = await call('POST', '/tenant/invites', { email, firstName: tag, lastName: 'Rotation', role }, s.tokens.adminB);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const accepted = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  expect(accepted.status, JSON.stringify(accepted.body)).toBeLessThan(300);
  return accepted.body.token as string;
}

const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
const nextMonth = () => (new Date().getMonth() + 1) % 12 + 1; // 1 to 12, the month after this one
const listCalendar = async (token: string) => (await call('GET', '/farm-calendar/activities', undefined, token)).body as { kind: string; title: string; date: string }[];

async function open(browser: import('@playwright/test').Browser, token: string, viewport?: { width: number; height: number }) {
  const ctx = await browser.newContext(viewport ? { viewport } : undefined);
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto('/finances#rotation');
  await expect(page.getByRole('heading', { name: 'Rotation Planner', level: 1 })).toBeVisible();
  return { ctx, page };
}

async function ask(page: Page, goals: string[]) {
  for (const g of goals) await page.getByRole('button', { name: new RegExp(`^${g}`) }).click();
  await page.getByRole('button', { name: 'Show rotation ideas' }).click();
  await expect(page.getByRole('heading', { name: /rotation ideas? for/ })).toBeVisible();
}

test('only farmers may use the planner; everyone else is refused and anonymous callers are signed out', async () => {
  const buyer = await member('buyer', 'rotbuy');
  const s = readState();
  for (const [method, path, body] of [['GET', '/rotation-planner/crops'], ['POST', '/rotation-planner/suggest', { goals: ['save_water'], startMonth: 3 }], ['POST', '/rotation-planner/apply', { startMonth: 3, crops: ['palay', 'mungbean'] }]] as const) {
    expect((await call(method, path, body, buyer)).status, `buyer ${method} ${path}`).toBe(403);
    expect((await call(method, path, body, s.tokens.adminB)).status, `admin ${method} ${path}`).toBe(403);
    expect((await call(method, path, body)).status, `anonymous ${method} ${path}`).toBe(401);
  }
});

test('the API refuses bad requests with the reason only, and a refused plan adds nothing to the calendar', async () => {
  const farmer = await member('farmer', 'rotapi');
  const crops = await call('GET', '/rotation-planner/crops', undefined, farmer);
  expect(crops.status).toBe(200);
  expect(crops.body.reviewed).toBe(false); // nobody has reviewed the data yet, and the API must say so
  expect(crops.body.disclaimer).toMatch(/not an official advisory/);
  expect(crops.body.crops.some((c: { key: string }) => c.key === 'palay')).toBe(true);

  for (const [body, reason] of [
    [{ goals: [], startMonth: 3 }, 'choose one to three goals'],
    [{ goals: ['fun'], startMonth: 3 }, 'unknown goal'],
    [{ goals: ['save_water', 'save_water'], startMonth: 3 }, 'chosen twice'],
    [{ goals: ['save_water', 'earn_more', 'build_soil', 'save_labor'], startMonth: 3 }, 'choose one to three goals'],
    [{ goals: ['save_water'], startMonth: 13 }, 'start month must be 1 to 12'],
    [{ goals: ['save_water'], startMonth: 3, previousCrop: 'nope' }, 'unknown previous crop'],
  ] as const) {
    const r = await call('POST', '/rotation-planner/suggest', body, farmer);
    expect(r.status, JSON.stringify(body)).toBe(400);
    expect(r.body.error).toContain(reason);
    expect(r.body.error).not.toContain('invalid rotation request');
  }
  // an object where a list is expected is a bad body, never a query
  expect((await call('POST', '/rotation-planner/suggest', { goals: { $ne: '' }, startMonth: 3 }, farmer)).status).toBe(400);

  for (const crops of [['yellow-corn', 'white-corn'], ['palay', 'nope'], ['palay']]) {
    expect((await call('POST', '/rotation-planner/apply', { startMonth: nextMonth(), crops }, farmer)).status, crops.join('>')).toBe(400);
  }
  expect(await listCalendar(farmer)).toEqual([]);
});

test('an answer is best first, with five different ideas, each with dated steps that follow the rules', async () => {
  const farmer = await member('farmer', 'rotsug');
  const r = await call('POST', '/rotation-planner/suggest', { goals: ['earn_more', 'save_water'], startMonth: 6, previousCrop: 'palay' }, farmer);
  expect(r.status, JSON.stringify(r.body)).toBe(200);
  expect(r.body.options).toHaveLength(5);
  const sets = new Set<string>();
  for (let i = 0; i < r.body.options.length; i++) {
    const o = r.body.options[i];
    if (i > 0) expect(r.body.options[i - 1].score).toBeGreaterThanOrEqual(o.score);
    sets.add([...new Set(o.steps.map((s: { crop: string }) => s.crop))].sort().join(','));
    expect(o.steps.length).toBeGreaterThanOrEqual(2);
    expect(o.steps[0].crop, 'the family of the last crop cannot come first').not.toBe('palay');
    expect(o.steps[0].crop).not.toBe('yellow-corn'); // same family as palay
    expect(o.steps[0].crop).not.toBe('white-corn');
    for (const s of o.steps) expect(s.startIdx + s.months).toBeLessThanOrEqual(12);
    expect(o.why).toBeInstanceOf(Array);
  }
  expect(sets.size, 'five different sets of crops').toBe(5);
});

test('keeping a plan adds planting and harvest on server-chosen dates, once, and only to this farmer\'s calendar', async () => {
  const farmer = await member('farmer', 'rotkeep');
  const other = await member('farmer', 'rotother');
  const start = nextMonth();
  const sug = await call('POST', '/rotation-planner/suggest', { goals: ['build_soil'], startMonth: start }, farmer);
  expect(sug.status).toBe(200);
  const steps = sug.body.options[0].steps as { crop: string; name: string; startIdx: number; months: number }[];
  const year = sug.body.startYear as number;

  const apply = { startMonth: start, crops: steps.map((s) => s.crop) };
  const first = await call('POST', '/rotation-planner/apply', apply, farmer);
  expect(first.status, JSON.stringify(first.body)).toBe(201);
  expect(first.body.created).toHaveLength(steps.length * 2);
  expect(first.body.skipped).toBe(0);

  const cal = await listCalendar(farmer);
  expect(cal).toHaveLength(steps.length * 2);
  for (const s of steps) {
    const month0 = start - 1 + s.startIdx;
    const plantDay = new Date(Date.UTC(year, month0, 1)).toISOString().slice(0, 10);
    const harvestDay = new Date(Date.UTC(year, month0 + s.months, 0)).toISOString().slice(0, 10); // the last day of the last month of the cycle
    expect(cal.find((a) => a.title === `Plant ${s.name}`)?.date.slice(0, 10), `plant ${s.name}`).toBe(plantDay);
    expect(cal.find((a) => a.title === `Harvest ${s.name}`)?.date.slice(0, 10), `harvest ${s.name}`).toBe(harvestDay);
    expect(cal.find((a) => a.title === `Plant ${s.name}`)?.kind).toBe('planting');
    expect(cal.find((a) => a.title === `Harvest ${s.name}`)?.kind).toBe('harvest');
  }

  // pressing it again adds nothing new
  const again = await call('POST', '/rotation-planner/apply', apply, farmer);
  expect(again.status).toBe(201);
  expect(again.body.created).toHaveLength(0);
  expect(again.body.skipped).toBe(steps.length * 2);
  expect(await listCalendar(farmer)).toHaveLength(steps.length * 2);

  // private to the farmer
  expect(await listCalendar(other)).toEqual([]);
});

test('on screen: goals are limited to three and ranked, the draft notice shows, and a plan is kept after a confirm', async ({ browser }) => {
  const token = await member('farmer', 'rotui');
  const { ctx, page } = await open(browser, token);

  // the notice is there before anything is asked
  await expect(page.getByText(/not an official advisory/)).toBeVisible();
  await expect(page.getByText(/have not yet been checked by an agronomist/)).toBeVisible();

  // nothing can be asked without a goal
  await expect(page.getByRole('button', { name: 'Show rotation ideas' })).toBeDisabled();
  await expect(page.getByText('Choose at least one goal to see ideas.')).toBeVisible();

  // three goals at most; the order tapped is the order of importance and is written, not only coloured
  await page.getByRole('button', { name: /^Earn more/ }).click();
  await page.getByRole('button', { name: /^Save water/ }).click();
  await page.getByRole('button', { name: /^Build the soil/ }).click();
  await page.getByRole('button', { name: /^Save labor/ }).click(); // a fourth is ignored
  await expect(page.getByRole('button', { name: /^Save labor/ })).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByRole('button', { name: /^Earn more/ })).toContainText('1st');
  await expect(page.getByRole('button', { name: /^Save water/ })).toContainText('2nd');
  await expect(page.getByRole('button', { name: /^Build the soil/ })).toContainText('3rd');
  await page.getByRole('button', { name: /^Save water/ }).click(); // removing one frees a place
  await page.getByRole('button', { name: /^Save labor/ }).click();
  await expect(page.getByRole('button', { name: /^Save labor/ })).toHaveAttribute('aria-pressed', 'true');

  await page.getByLabel('When do you plant next?').selectOption(String(nextMonth()));
  await page.getByRole('button', { name: 'Show rotation ideas' }).click();
  await expect(page.getByRole('heading', { name: /5 rotation ideas for/ })).toBeFocused(); // focus moves to the answer
  await expect(page.getByRole('button', { name: 'Add to my calendar' })).toHaveCount(5);
  await expect(page.getByText('Best match:')).toHaveCount(1);
  await expect(page.getByText('Income potential').first()).toBeVisible();
  await expect(page.getByText('(estimate)').first()).toBeVisible();

  // nothing is saved until the confirm
  await page.getByRole('button', { name: 'Add to my calendar' }).first().click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('Add this plan to your calendar?')).toBeVisible();
  expect(await listCalendar(token)).toEqual([]);
  await dialog.getByRole('button', { name: 'Not now' }).click();
  expect(await listCalendar(token)).toEqual([]);

  await page.getByRole('button', { name: 'Add to my calendar' }).first().click();
  await dialog.getByRole('button', { name: 'Add to calendar' }).click();
  await expect(page.getByText(/activities added to your Farm Calendar/)).toBeVisible();
  const saved = await listCalendar(token);
  expect(saved.length).toBeGreaterThanOrEqual(4);

  // pressing it for the same plan again says so and adds nothing
  await page.getByRole('button', { name: 'Add to my calendar' }).first().click();
  await dialog.getByRole('button', { name: 'Add to calendar' }).click();
  await expect(page.getByText('Those activities were already on your Farm Calendar.')).toBeVisible();
  expect(await listCalendar(token)).toHaveLength(saved.length);

  // and the activities are on the calendar tab
  await page.getByRole('button', { name: 'Open Farm Calendar' }).click();
  await expect(page.getByRole('heading', { name: 'Farm Calendar', level: 1 })).toBeVisible();
  await page.getByRole('button', { name: 'Next month' }).click(); // the plan starts next month
  await expect(page.locator('.cal-row').filter({ hasText: 'Plant ' }).first()).toBeVisible();
  await ctx.close();
});

test('the plan that is kept is the one that was shown, not what the form says now', async ({ browser }) => {
  const token = await member('farmer', 'rotask');
  const { ctx, page } = await open(browser, token);
  const asked = nextMonth();
  await page.getByLabel('When do you plant next?').selectOption(String(asked));
  await ask(page, ['Save water']);
  // change the form after the answer, without asking again
  const other = (asked % 12) + 2 > 12 ? 1 : (asked % 12) + 2;
  await page.getByLabel('When do you plant next?').selectOption(String(other));
  await page.getByLabel('What did you harvest last?').selectOption('palay');
  await expect(page.getByRole('heading', { name: new RegExp(`for ${MONTHS[asked - 1]} \\d{4}`) })).toBeVisible();

  await page.getByRole('button', { name: 'Add to my calendar' }).first().click();
  const sent = page.waitForRequest((r) => r.url().includes('/api/rotation-planner/apply'));
  await page.getByRole('dialog').getByRole('button', { name: 'Add to calendar' }).click();
  const body = (await sent).postDataJSON();
  expect(body.startMonth).toBe(asked);
  expect(body.previousCrop, 'the harvest chosen after the answer must not leak into it').toBeUndefined();
  await ctx.close();
});

test('a refusal from the server is shown in words and nothing looks saved', async ({ browser }) => {
  const token = await member('farmer', 'rotfail');
  const { ctx, page } = await open(browser, token);
  await page.route('**/api/rotation-planner/suggest', (route) => route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ error: 'start month must be 1 to 12' }) }));
  await page.getByRole('button', { name: /^Save water/ }).click();
  await page.getByRole('button', { name: 'Show rotation ideas' }).click();
  await expect(page.getByRole('alert')).toContainText('start month must be 1 to 12');
  await expect(page.getByRole('button', { name: 'Add to my calendar' })).toHaveCount(0);
  await ctx.close();
});

test('on a 360 px phone: no sideways scroll, every control is at least 44 px, and the tabs fit', async ({ browser }) => {
  const token = await member('farmer', 'rotphone');
  const { ctx, page } = await open(browser, token, { width: 360, height: 800 });
  const sideways = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(await sideways(), 'before asking').toBeLessThanOrEqual(0);
  for (const name of ['Overview', 'Farm Calendar', 'Rotation Planner', 'Records Log']) await expect(page.getByRole('button', { name })).toBeVisible();
  await ask(page, ['Save water', 'Earn more']);
  expect(await sideways(), 'with answers').toBeLessThanOrEqual(0);
  const small = await page.evaluate(() => [...document.querySelectorAll('.rot-form button, .rot-form select, .rot-option button, .fin-tab')].map((e) => ({ t: (e.textContent || '').trim().slice(0, 30), h: e.getBoundingClientRect().height })).filter((x) => x.h < 44));
  expect(small, 'controls under 44 px').toEqual([]);
  const tiny = await page.evaluate(() => [...document.querySelectorAll('.rot-option *')].filter((e) => e.children.length === 0 && (e.textContent || '').trim() && parseFloat(getComputedStyle(e).fontSize) < 11).length);
  expect(tiny, 'text under 11 px').toBe(0);
  await ctx.close();
});
