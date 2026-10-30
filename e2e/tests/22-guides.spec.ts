import { expect, test } from '@playwright/test';
import { call, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';

// Learn & Field Guides: a Municipal/City Admin gives staff the "Publish field guides" permission; those staff write and publish guides that
// only their own municipality's members (plus every platform guide) can read.
test.describe.configure({ mode: 'serial' });

let editorToken = '';
const title = `Rice field guide ${Date.now().toString(36)}`;

test('the admin makes a Guide editor, who can write; plain staff cannot', async () => {
  const s = readState();
  const email = `guideeditor.${Date.now().toString(36)}@e2e.test`;
  const made = await call('POST', '/tenant/staff', { email, firstName: 'Gina', lastName: 'Guide', preset: 'guide_editor' }, s.tokens.adminA);
  expect([200, 201]).toContain(made.status);
  const acc = await call('POST', '/auth/accept-invite', { token: new URL(made.body.inviteLink).searchParams.get('token'), password: PASSWORD });
  editorToken = acc.body.token;

  const draft = { title: 'x', summary: 's', topic: 'crop', language: 'english', overview: 'o', materials: [], steps: [{ title: 'a', details: 'b' }], warning: '', coverUrl: '' };
  expect((await call('POST', '/guides', draft, s.tokens.staffA)).status).toBe(403); // price encoder
  expect((await call('POST', '/guides', draft, s.tokens.viewerA)).status).toBe(403);
  expect((await call('POST', '/guides', draft, s.tokens.farmerA)).status).toBe(403);
  expect((await call('POST', '/guides', draft, editorToken)).status).toBe(201);
});

test('the guide editor writes and publishes a guide in the browser', async ({ page }) => {
  const s = readState();
  await page.addInitScript((t) => localStorage.setItem('agriconnect_token', t), editorToken);
  await page.goto('/community#guides');
  await page.getByRole('button', { name: /Write a guide/ }).click();
  await page.locator('#g-title').fill(title);
  await page.locator('#g-summary').fill('Plant spacing and water for rice.');
  await page.locator('#g-overview').fill('How to start a rice paddy.');
  await page.getByLabel('Step 1 title').fill('Prepare the field');
  await page.getByLabel('Step 1 details').fill('Level the soil and flood it.');
  await page.getByRole('button', { name: 'Publish', exact: true }).click();
  await expect(page.getByRole('heading', { name: title })).toBeVisible();

  // The municipality's farmer reads it; staff of the other municipality do not see it.
  const mine = (await call('GET', '/guides', undefined, s.tokens.farmerA)).body as { title: string }[];
  expect(mine.map((g) => g.title)).toContain(title);
  const other = (await call('GET', '/guides', undefined, s.tokens.adminB)).body as { title: string }[];
  expect(other.map((g) => g.title)).not.toContain(title);
});

test('a farmer reads the guide and sees the starter guides, with no writing controls', async ({ browser }) => {
  const s = readState();
  const ctx = await browser.newContext();
  const page = await ctx.newPage();
  await page.addInitScript((t) => localStorage.setItem('agriconnect_token', t), s.tokens.farmerA);
  await page.goto('/community#guides');
  await expect(page.getByRole('heading', { name: title })).toBeVisible();
  await expect(page.getByRole('heading', { name: /Fall Armyworm/ })).toBeVisible();
  await expect(page.getByRole('button', { name: /Write a guide/ })).toHaveCount(0);
  await page.getByRole('article').filter({ hasText: title }).getByRole('button', { name: 'Read guide' }).click();
  await expect(page.getByText('Level the soil and flood it.')).toBeVisible();
  await ctx.close();
});

test('archiving hides the guide from members; another municipality cannot touch it', async ({ page }) => {
  const s = readState();
  const list = (await call('GET', '/guides', undefined, editorToken)).body as { id: string; title: string }[];
  const id = list.find((g) => g.title === title)!.id;
  expect((await call('GET', `/guides/${id}`, undefined, s.tokens.adminB)).status).toBe(404);
  expect((await call('PUT', `/guides/${id}`, { title: 'hijack', summary: 's', topic: 'crop', language: 'english', overview: 'o', materials: [], steps: [{ title: 'a', details: 'b' }], warning: '', coverUrl: '' }, s.tokens.adminB)).status).toBe(404);
  expect((await call('POST', `/guides/${id}/archive`, undefined, s.tokens.staffB)).status).toBe(404);

  await page.addInitScript((t) => localStorage.setItem('agriconnect_token', t), editorToken);
  await page.goto('/community#guides');
  await page.getByRole('button', { name: 'Manage', exact: true }).click();
  await page.getByRole('article').filter({ hasText: title }).getByRole('button', { name: /Archive/ }).click();
  await expect.poll(async () => ((await call('GET', '/guides', undefined, s.tokens.farmerA)).body as { title: string }[]).map((g) => g.title)).not.toContain(title);
});
