import { expect, test , signInAs } from '../helpers/fixtures';
import { acceptInviteLink, API, call, jobsHeaders, place } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// Plans, the free pilot, billing statements and the data export. The stack runs with BILLING_PRICES_CONFIRMED=true;
// the placeholder-price guard is covered by the Go tests.

test.describe.configure({ mode: 'serial' });

async function acceptInvite(link: string): Promise<string> {
  return (await acceptInviteLink(link)).token; // a Municipal/City Admin has to set up two-step sign-in first
}

test('billing is closed to staff, other municipalities and members, and a tenant never sees a draft', async () => {
  const s = readState();
  const A = s.tenants.A.id;

  const plans = (await call('GET', '/platform/plans', undefined, s.tokens.super)).body as { code: string; pilot: boolean; monthlyCentavos: number }[];
  expect(plans.map((p) => p.code)).toEqual(expect.arrayContaining(['pilot', 'starter', 'standard', 'city', 'legacy']));
  expect(plans.find((p) => p.code === 'pilot')).toMatchObject({ pilot: true, monthlyCentavos: 0 });

  expect((await call('PUT', `/platform/tenants/${A}/subscription`, { planCode: 'city', billingCycle: 'monthly' }, s.tokens.super)).status).toBe(200);
  const draft = await call('POST', `/platform/tenants/${A}/invoices`, {}, s.tokens.super);
  expect(draft.status).toBe(201);
  expect(draft.body).toMatchObject({ status: 'draft', totalCentavos: 1_200_000, taxCentavos: 0, currency: 'PHP' });
  const id = draft.body.id as string;

  // a draft is the platform's: not even the tenant's own admin sees it
  expect((await call('GET', `/billing/invoices/${id}`, undefined, s.tokens.adminA)).status).toBe(404);
  expect(((await call('GET', '/billing', undefined, s.tokens.adminA)).body.invoices as unknown[]).length).toBe(0);

  const issued = await call('POST', `/platform/invoices/${id}/issue`, undefined, s.tokens.super);
  expect(issued.status).toBe(200);
  expect(issued.body.number).toMatch(/^INV-\d{4}-\d{4}$/);
  expect((await call('POST', `/platform/invoices/${id}/issue`, undefined, s.tokens.super)).status).toBe(409);

  // who can read it
  expect((await call('GET', `/billing/invoices/${id}`, undefined, s.tokens.adminA)).status).toBe(200);
  expect((await call('GET', `/billing/invoices/${id}`, undefined, s.tokens.adminB)).status).toBe(404); // another municipality's invoice does not exist for them
  const bView = (await call('GET', '/billing', undefined, s.tokens.adminB)).body;
  expect((bView.invoices as { id: string }[]).map((i) => i.id)).not.toContain(id);
  for (const role of ['staffA', 'viewerA', 'farmerA', 'staffB', 'super'] as const) {
    expect((await call('GET', '/billing', undefined, s.tokens[role])).status).toBe(403);
    expect((await call('GET', `/billing/invoices/${id}`, undefined, s.tokens[role])).status).toBe(403);
  }
  // billing management is the Platform Admin's alone
  for (const role of ['adminA', 'adminB', 'staffA', 'farmerA'] as const) {
    expect((await call('GET', '/platform/plans', undefined, s.tokens[role])).status).toBe(403);
    expect((await call('POST', `/platform/invoices/${id}/pay`, { method: 'cash', reference: '1' }, s.tokens[role])).status).toBe(403);
    expect((await call('PUT', `/platform/tenants/${A}/subscription`, { planCode: 'standard' }, s.tokens[role])).status).toBe(403);
  }
  expect((await call('PUT', `/platform/tenants/${A}/subscription`, { discountPercent: 10, discountNote: 'x' }, s.tokens.adminA)).status).toBe(403);

  // paying needs a method and a reference, and cannot happen twice
  expect((await call('POST', `/platform/invoices/${id}/pay`, { method: 'bank transfer' }, s.tokens.super)).status).toBe(400);
  expect((await call('POST', `/platform/invoices/${id}/pay`, { method: 'bank transfer', reference: 'TRX-1' }, s.tokens.super)).status).toBe(200);
  expect((await call('POST', `/platform/invoices/${id}/pay`, { method: 'cash', reference: 'TRX-2' }, s.tokens.super)).status).toBe(409);
  expect((await call('POST', `/platform/invoices/${id}/void`, { reason: 'too late' }, s.tokens.super)).status).toBe(409);
});

test('the data export belongs to the tenant admin and the Platform Admin only', async () => {
  const s = readState();
  const get = (path: string, token: string) => fetch(`${API}/api${path}`, { headers: { Authorization: `Bearer ${token}` } });

  const own = await get('/tenant/export', s.tokens.adminA);
  expect(own.status).toBe(200);
  expect(own.headers.get('content-type')).toBe('application/zip');
  expect(own.headers.get('content-disposition')).toContain('.zip');
  const bytes = Buffer.from(await own.arrayBuffer());
  expect(bytes.subarray(0, 2).toString()).toBe('PK');
  for (const name of ['users.csv', 'invoices.csv', 'audit.csv', 'README.txt']) expect(bytes.includes(Buffer.from(name))).toBe(true);

  for (const role of ['staffA', 'viewerA', 'farmerA', 'super'] as const) {
    expect((await get('/tenant/export', s.tokens[role])).status).toBe(403);
  }
  expect((await get(`/platform/tenants/${s.tenants.B.id}/export`, s.tokens.adminA)).status).toBe(403);
  expect((await get(`/platform/tenants/${s.tenants.B.id}/export`, s.tokens.super)).status).toBe(200);
});

test('the free pilot has no end date and can be stopped at any time', async () => {
  test.setTimeout(90_000); // the account gate caches a tenant's status for up to 15 seconds, twice
  const s = readState();
  const email = `pilot.${s.run}@e2e.test`;
  const created = await call('POST', '/platform/tenants', {
    name: `Pilot Town ${s.run}`, type: 'municipality', locationCode: (await place('Sumilao')).code, seatLimit: 3, status: 'trial',
    admin: { email, firstName: 'Pilot', lastName: 'Admin' },
  }, s.tokens.super);
  expect(created.status).toBe(201);
  const id = created.body.tenant.id as string;
  expect(created.body.tenant.trialEndsAt).toBeTruthy(); // it starts as a 30-day trial...

  const assigned = await call('PUT', `/platform/tenants/${id}/subscription`, { planCode: 'pilot', intendedPlanCode: 'standard' }, s.tokens.super);
  expect(assigned.status).toBe(200);
  expect(assigned.body).toMatchObject({ status: 'active', effectiveStatus: 'active', seatLimit: 0, subscription: { planCode: 'pilot' } });
  expect(assigned.body.trialEndsAt).toBeUndefined(); // ...and the pilot clears that clock

  expect((await call('POST', `/platform/tenants/${id}/invoices`, {}, s.tokens.super)).status).toBe(400); // a pilot is never billed

  const adminToken = await acceptInvite(created.body.admin.inviteLink);
  const view = (await call('GET', '/billing', undefined, adminToken)).body;
  expect(view).toMatchObject({ pilot: true, quoteIsPilotPreview: true, status: 'active' });
  expect(view.quote).toMatchObject({ planCode: 'standard', totalCentavos: expect.any(Number) });
  expect(view.invoices).toEqual([]);

  // stop it: the admin is locked out; start it again: back in
  expect((await call('PUT', `/platform/tenants/${id}/status`, { status: 'suspended', note: 'pilot ended' }, s.tokens.super)).status).toBe(200);
  await expect.poll(async () => (await call('GET', '/billing', undefined, adminToken)).status, { timeout: 25_000, intervals: [1000] }).toBe(401); // the account gate refuses the tokens of a stopped tenant's team
  expect((await call('PUT', `/platform/tenants/${id}/status`, { status: 'active' }, s.tokens.super)).status).toBe(200);
  await expect.poll(async () => (await call('GET', '/billing', undefined, adminToken)).status, { timeout: 25_000, intervals: [1000] }).toBe(200);

  // converting it to a paid plan creates the first statement as a draft
  const converted = await call('POST', `/platform/tenants/${id}/convert-pilot`, { planCode: 'standard', cycle: 'annual' }, s.tokens.super);
  expect(converted.status).toBe(200);
  expect(converted.body.invoice).toMatchObject({ status: 'draft', cycle: 'annual', totalCentavos: 5_000_000 });
});

test('the scheduler runs the daily jobs with its secret, and nobody else can', async () => {
  const s = readState();
  const run = (headers: Record<string, string> = {}, token?: string) =>
    fetch(`${API}/api/internal/jobs/run`, { method: 'POST', headers: { ...headers, ...(token ? { Authorization: `Bearer ${token}` } : {}) } });
  // (the route allows 5 requests a minute: this test uses exactly 5; the timestamp window and the other tamperings are in the Go tests)
  expect((await run({ 'X-Jobs-Secret': 'e2e-jobs-secret' })).status).toBe(401); // the secret itself is no longer accepted
  expect((await run(jobsHeaders('wrong-secret'))).status).toBe(401);
  expect((await run({}, s.tokens.super)).status).toBe(401); // an admin's token is not the scheduler's signature

  const signed = jobsHeaders('e2e-jobs-secret');
  const ok = await run(signed);
  expect(ok.status).toBe(200);
  const body = (await ok.json()) as { runs: { name: string; error?: string; counts: Record<string, number> }[] };
  expect(body.runs.map((r) => r.name)).toContain('billing.reminders');
  expect(body.runs.every((r) => !r.error)).toBe(true);
  expect((await run(signed)).status).toBe(401); // the same signed request cannot be used twice
  // (the overview's "last ran" line is covered by a Go test: the overview is cached for a minute, so it may not show this run yet)
});

test.describe('Platform Admin in the browser', () => {
  test.use({ storageState: storage('super') });

  test('edits a plan, assigns it, previews the quote, bills and records the payment', async ({ page, browser }) => {
    const s = readState();
    await page.goto('/platform/billing');
    await expect(page.getByRole('heading', { name: 'Billing', exact: true })).toBeVisible();
    await expect(page.getByText('Pilot (free)')).toBeVisible();

    await page.getByRole('button', { name: 'Edit City' }).click();
    await page.getByLabel('Monthly price (pesos)').fill('12500');
    await page.getByRole('button', { name: 'Save plan' }).click();
    await expect(page.getByRole('cell', { name: '₱12,500.00' })).toBeVisible();

    // assign it to municipality B from its detail dialog and preview what it pays
    await page.goto('/platform/tenants');
    await page.getByRole('row', { name: new RegExp(s.tenants.B.name) }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('Plan', { exact: true }).selectOption('city');
    await dialog.getByRole('button', { name: 'Save plan' }).click();
    await expect(page.getByText('Subscription saved')).toBeVisible();
    await dialog.getByRole('button', { name: 'Preview quote' }).click();
    await expect(dialog.getByRole('cell', { name: '₱12,500.00' }).first()).toBeVisible();
    await dialog.getByRole('button', { name: 'Create a draft billing statement' }).click();
    await expect(page.getByText('Draft created')).toBeVisible();
    await page.keyboard.press('Escape');

    // issue it and mark it paid
    await page.goto('/platform/billing');
    await page.getByRole('tab', { name: 'Billing statements' }).click();
    const row = page.getByRole('row', { name: new RegExp(`${s.tenants.B.name}.*Draft`) });
    await row.getByRole('button', { name: 'Issue' }).click();
    await expect(page.getByText('Statement issued')).toBeVisible();
    const issued = page.getByRole('row', { name: new RegExp(`${s.tenants.B.name}.*Issued`) });
    await expect(issued.getByRole('link', { name: /^INV-\d{4}-\d{4}$/ })).toBeVisible();
    await issued.getByRole('button', { name: 'Mark paid' }).click();
    await page.getByLabel('Reference number').fill('E2E-TRX-1');
    await page.getByRole('button', { name: 'Record payment' }).click();
    await expect(page.getByRole('row', { name: new RegExp(`${s.tenants.B.name}.*Paid`) })).toBeVisible();

    // the tenant's admin sees the plan and the statement, and can open the printable page
    const ctx = await browser.newContext({ storageState: storage('adminB') });
    await signInAs(ctx, 'adminB');
    const tenant = await ctx.newPage();
    await tenant.goto('/billing');
    await expect(tenant.getByRole('heading', { name: 'Billing and plan' })).toBeVisible();
    await expect(tenant.getByText('City', { exact: true }).first()).toBeVisible();
    await tenant.getByRole('link', { name: /^INV-\d{4}-\d{4}$/ }).click();
    await expect(tenant.getByRole('heading', { name: 'Billing statement' })).toBeVisible();
    await expect(tenant.getByText('not an official receipt or a BIR invoice')).toBeVisible();
    await expect(tenant.getByText('Paid').first()).toBeVisible();
    await ctx.close();
  });

  test('shows a pilot with its badge and lets the admin stop it', async ({ page }) => {
    const s = readState();
    const name = `Second Pilot ${s.run}`;
    const created = await call('POST', '/platform/tenants', { name, type: 'municipality', locationCode: (await place('Libona')).code, status: 'trial' }, s.tokens.super);
    expect(created.status).toBe(201);
    expect((await call('PUT', `/platform/tenants/${created.body.tenant.id}/subscription`, { planCode: 'pilot' }, s.tokens.super)).status).toBe(200);

    await page.goto('/platform/tenants');
    const row = page.getByRole('row', { name: new RegExp(name) });
    await expect(row.getByText('PILOT', { exact: true })).toBeVisible();
    await row.click();
    await expect(page.getByRole('button', { name: 'Stop pilot' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Cancel pilot' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Convert pilot' })).toBeVisible();
  });
});

test.describe('staff', () => {
  test.use({ storageState: storage('staffA') });

  test('never see billing in the app', async ({ page }) => {
    await page.goto('/billing');
    await expect(page).toHaveURL(/\/dashboard/);
    await expect(page.getByRole('link', { name: /Billing/ })).toHaveCount(0);
  });
});

