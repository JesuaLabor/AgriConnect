import { expect, test } from '../helpers/fixtures';
import { call, PASSWORD } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// The decisions on a registration: a rejection needs a reason, and the person sees that reason when they try to sign in.
test.describe.configure({ mode: 'serial' });

const stamp = Date.now().toString(36);
const register = async (label: string) => {
  const s = readState();
  const email = `${label}.${stamp}@e2e.test`;
  const res = await call('POST', '/auth/register', { email, password: PASSWORD, role: 'farmer', firstName: `Pend${label}`, lastName: 'Ing', locationCode: s.tenants.A.barangayCode });
  expect(res.status, JSON.stringify(res.body)).toBe(201);
  return { email, id: res.body.user.id as string, name: `Pend${label} Ing` };
};

test('a rejection needs a reason, and the person is shown it', async () => {
  const s = readState();
  const p = await register('api');
  const adminA = s.tokens.adminA;

  expect((await call('PUT', `/admin/users/${p.id}/reject`, {}, adminA)).status).toBe(400);
  expect((await call('PUT', `/admin/users/${p.id}/reject`, { reason: ' ' }, adminA)).status).toBe(400);
  expect((await call('PUT', `/admin/users/${p.id}/reject`, { reason: 'We could not find you in the barangay list' }, adminA)).status).toBe(200);

  const login = await call('POST', '/auth/login', { email: p.email, password: PASSWORD });
  expect(login.status).toBe(403);
  expect(login.body.error).toContain('We could not find you in the barangay list');
  // a decision is final: it cannot be reversed by approving
  expect((await call('PUT', `/admin/users/${p.id}/approve`, undefined, adminA)).status).toBe(400);
});

test.describe('in the approvals page', () => {
  test.use({ storageState: storage('adminA') });

  test('Reject asks why, and the reason reaches the person', async ({ page }) => {
    const p = await register('ui');
    await page.goto('/lgu/approvals');
    const row = page.locator('div').filter({ hasText: p.name }).filter({ has: page.getByRole('button', { name: /Reject/ }) }).last();
    await row.getByRole('button', { name: /Reject/ }).first().click();
    const dialog = page.getByRole('dialog', { name: /Reject/ });
    await expect(dialog).toBeVisible();
    await dialog.getByRole('button', { name: 'Reject registration' }).click();
    await expect(dialog.getByRole('alert')).toBeVisible(); // a reason is required
    await dialog.getByLabel('Reason').fill('Duplicate registration');
    await dialog.getByRole('button', { name: 'Reject registration' }).click();
    await expect(dialog).toHaveCount(0);

    const login = await call('POST', '/auth/login', { email: p.email, password: PASSWORD });
    expect(login.body.error).toContain('Duplicate registration');
  });
});

test('an invitation approves a waiting registration; a bulk invitation runs as a job only its starter can read', async () => {
  const s = readState();
  const adminA = s.tokens.adminA;
  const waiting = await register('inv');
  const rows = [
    { email: waiting.email, firstName: 'Pendinv', lastName: 'Ing', role: 'farmer' },
    { email: `bulk1.${stamp}@e2e.test`, firstName: 'Bulk', lastName: 'One', role: 'buyer' },
    { email: 'not-an-email', firstName: 'Bad', lastName: 'Row', role: 'farmer' },
  ];
  // a malformed row refuses the whole batch
  const refused = await call('POST', '/tenant/invites/bulk-jobs', { rows }, adminA);
  expect(refused.status).toBe(400);
  expect(refused.body.error).toContain('row 3');

  const started = await call('POST', '/tenant/invites/bulk-jobs', { rows: rows.slice(0, 2) }, adminA);
  expect(started.status, JSON.stringify(started.body)).toBe(202);
  let job = started.body;
  for (let i = 0; i < 40 && job.state !== 'done'; i++) {
    await new Promise((r) => setTimeout(r, 250));
    job = (await call('GET', `/tenant/invites/bulk-jobs/${started.body.id}`, undefined, adminA)).body;
  }
  expect(job.state).toBe('done');
  expect(job.results.map((r: { status: string }) => r.status)).toEqual(['approved', 'invited']);
  expect(JSON.stringify(job)).not.toContain('inviteLink');
  // the waiting person can now sign in with the password they chose themselves
  expect((await call('POST', '/auth/login', { email: waiting.email, password: PASSWORD })).status).toBe(200);
  // another municipality's admin cannot read the job
  expect((await call('GET', `/tenant/invites/bulk-jobs/${started.body.id}`, undefined, s.tokens.adminB)).status).toBe(404);
});
