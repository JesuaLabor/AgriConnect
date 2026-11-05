import { expect, test, signIn } from '../helpers/fixtures';
import { API, call, FAKE_KEY } from '../helpers/api';
import { readState } from '../helpers/state';

// A program AgriBot saved as a draft: invisible to everyone but the owning team, publishable once, deletable, tenant-isolated.
const FAKE = `http://127.0.0.1:${process.env.E2E_AI_PORT ?? 8099}`;
test.describe.configure({ mode: 'serial' });

const TITLE = 'Draft Seed Support';
const titles = async (token?: string) => ((await call('GET', '/programs', undefined, token)).body as { title: string }[]).map((p) => p.title);
const drafts = async (token: string) => (await call('GET', '/programs/drafts', undefined, token)).body as { id: string; title: string; status: string }[];

async function proposeAndConfirm(page: import('@playwright/test').Page) {
  await page.goto('/dashboard');
  await page.getByRole('button', { name: 'Open AgriBot' }).click();
  const drawer = page.getByRole('complementary', { name: 'AgriBot' });
  await drawer.getByLabel('Your message').fill('please save a program draft');
  await drawer.getByRole('button', { name: 'Send' }).click();
  const card = drawer.getByRole('region', { name: 'Save a program draft (not published)' });
  await expect(card).toBeVisible();
  await expect(card.getByText(`Title: ${TITLE}`)).toBeVisible();
  await card.getByRole('button', { name: 'Confirm' }).click();
  await expect(card.getByText(/Saved as a draft/)).toBeVisible();
}

test('setup: the assistant is connected for municipality A', async () => {
  const s = readState();
  expect((await call('PUT', '/platform/plans/city', { aiAssistant: true }, s.tokens.super)).status).toBe(200);
  expect((await call('PUT', '/tenant/ai/settings', { preset: 'custom', baseUrl: `${FAKE}/v1`, model: 'fake-model', apiKey: FAKE_KEY }, s.tokens.adminA)).status).toBe(200);
  expect((await call('POST', '/tenant/ai/test', undefined, s.tokens.adminA)).body).toMatchObject({ ok: true });
  expect((await call('PUT', '/tenant/ai/settings', { enabled: true }, s.tokens.adminA)).status).toBe(200);
});

test('AgriBot saves only a draft after Confirm; the public, other municipalities and applicants never see it', async ({ page }) => {
  const s = readState();
  await signIn(page.context(), s.tokens.adminA);
  const before = (await drafts(s.tokens.adminA)).length;
  await proposeAndConfirm(page);

  const mine = await drafts(s.tokens.adminA);
  expect(mine).toHaveLength(before + 1);
  const draft = mine.find((d) => d.title === TITLE)!;
  expect(draft.status).toBe('draft');

  // not in the public list (anonymous, a member, another municipality's admin), not fetchable, not open to applications
  for (const token of [undefined, s.tokens.farmerA, s.tokens.adminB]) expect(await titles(token)).not.toContain(TITLE);
  expect((await call('GET', `/programs?status=draft`)).body).toEqual([]);
  expect((await call('GET', `/programs/${draft.id}`)).status).toBe(404);
  // applying to a draft answers exactly as applying to a program that does not exist
  const apply = async (id: string) => call('POST', `/programs/${id}/applications`, { farmSizeHectares: 1, cropsGrown: ['corn'], submittedDocs: [] }, s.tokens.farmerA);
  const unknown = await apply('000000000000000000000000');
  const forDraft = await apply(draft.id);
  expect(forDraft.status).toBeGreaterThanOrEqual(400);
  expect([forDraft.status, forDraft.body.error]).toEqual([unknown.status, unknown.body.error]);
  expect((await call('GET', `/programs/${draft.id}/list`, undefined, s.tokens.farmerA)).status).toBeGreaterThanOrEqual(400);

  // drafts route: team only; another municipality sees none of it and cannot publish or delete it
  expect((await drafts(s.tokens.adminB)).some((d) => d.id === draft.id)).toBe(false);
  expect((await call('GET', '/programs/drafts', undefined, s.tokens.farmerA)).status).toBe(403);
  expect((await call('GET', '/programs/drafts', undefined, s.tokens.viewerA)).status).toBe(403); // staff without the programs permission
  expect((await call('PUT', `/programs/${draft.id}/status`, { status: 'open' }, s.tokens.adminB)).status).toBe(404);
  expect((await call('DELETE', `/programs/${draft.id}`, undefined, s.tokens.adminB)).status).toBe(404);
  expect((await call('PUT', `/programs/${draft.id}/status`, { status: 'closed' }, s.tokens.adminA)).status).toBeGreaterThanOrEqual(400);
  expect((await drafts(s.tokens.adminA)).some((d) => d.id === draft.id)).toBe(true);
});

test('the team publishes the draft from Manage Programs, once; then everyone sees it', async ({ page }) => {
  const s = readState();
  await signIn(page.context(), s.tokens.adminA);
  await page.goto('/programs/manage');
  const box = page.getByRole('region', { name: 'Program drafts' });
  await expect(box.getByText(TITLE).first()).toBeVisible();
  await box.getByRole('button', { name: `Publish ${TITLE}` }).first().click();
  await expect(page.getByText(/is now open to applicants/)).toBeVisible();
  await expect(box.getByRole('button', { name: `Publish ${TITLE}` })).toHaveCount(0);
  expect(await titles()).toContain(TITLE);
  const audit = (await call('GET', '/audit-logs?action=program.status', undefined, s.tokens.adminA)).body as { items: { changes?: Record<string, string[]> }[] };
  expect(audit.items.some((e) => JSON.stringify(e.changes?.status) === JSON.stringify(['draft', 'open']))).toBe(true);
});

test('a draft can be deleted after a confirmation, and a published program cannot', async ({ page }) => {
  const s = readState();
  await signIn(page.context(), s.tokens.adminA);
  await proposeAndConfirm(page);
  await page.goto('/programs/manage');
  const box = page.getByRole('region', { name: 'Program drafts' });
  await box.getByRole('button', { name: `Delete ${TITLE}` }).first().click();
  await page.getByRole('button', { name: 'Keep it' }).click();
  await expect(box.getByRole('button', { name: `Delete ${TITLE}` })).toHaveCount(1);
  await box.getByRole('button', { name: `Delete ${TITLE}` }).first().click();
  await page.getByRole('button', { name: 'Yes, delete the draft' }).click();
  await expect(page.getByText('Draft deleted')).toBeVisible();
  expect((await drafts(s.tokens.adminA)).some((d) => d.title === TITLE)).toBe(false);

  // the program published in the previous test is not a draft: deleting it is refused and it stays
  const published = ((await call('GET', '/programs')).body as { id: string; title: string }[]).find((p) => p.title === TITLE)!;
  expect((await call('DELETE', `/programs/${published.id}`, undefined, s.tokens.adminA)).status).toBeGreaterThanOrEqual(400);
  expect(await titles()).toContain(TITLE);
  void API;
});
