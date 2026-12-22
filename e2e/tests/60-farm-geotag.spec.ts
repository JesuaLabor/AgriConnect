import type { Browser, Page } from '@playwright/test';
import { expect, test, signIn } from '../helpers/fixtures';
import { call, PASSWORD } from '../helpers/api';
import { readState } from '../helpers/state';
import AxeBuilder from '@axe-core/playwright';

// Farm geotag: a farmer marks a farm, sends it to their municipality and the team with "Verify farm locations" checks it. The outline is a
// land location: only the owner and that municipality's verifiers ever receive it. The stack uses no real map pictures.
test.describe.configure({ mode: 'serial' });
test.setTimeout(180_000);

const D = 0.00045; // about 45 m, so a square of about 0.8 ha
const square = (lon: number, lat: number): [number, number][] => [[lon - D, lat - D], [lon + D, lat - D], [lon + D, lat + D], [lon - D, lat + D]];
const STAMP = Date.now().toString(36);

let farmer1 = '';
let farmer2 = '';
let verifierB = '';
let verifierA = '';
let plainStaffB = '';
let farmId = '';
let secondId = '';

async function invite(path: string, body: Record<string, unknown>, token: string): Promise<string> {
  const inv = await call('POST', path, body, token);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const accepted = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  expect(accepted.status, JSON.stringify(accepted.body)).toBeLessThan(300);
  return accepted.body.token as string;
}

test('the people of the scenario exist: two farmers and a verifier in B, a verifier in A, and plain staff', async () => {
  const s = readState();
  const who = (tag: string) => ({ email: `${tag}.${STAMP}.${Math.floor(Math.random() * 1e6)}@e2e.test`, firstName: tag, lastName: 'Farm' });
  farmer1 = await invite('/tenant/invites', { ...who('geo1'), role: 'farmer' }, s.tokens.adminB);
  farmer2 = await invite('/tenant/invites', { ...who('geo2'), role: 'farmer' }, s.tokens.adminB);
  verifierB = await invite('/tenant/staff', { ...who('verb'), preset: 'farm_verifier' }, s.tokens.adminB);
  verifierA = await invite('/tenant/staff', { ...who('vera'), preset: 'farm_verifier' }, s.tokens.adminA);
  plainStaffB = s.tokens.staffB; // records prices only
});

test('farm routes are for farmers; the team routes only for people who hold the permission', async () => {
  const s = readState();
  const body = { name: 'x', ring: square(125.13, 8.15), crops: [] };
  for (const [who, token] of [['admin', s.tokens.adminB], ['verifier', verifierB], ['super', s.tokens.super]] as const) {
    expect((await call('GET', '/farms', undefined, token)).status, `${who} GET /farms`).toBe(403);
    expect((await call('POST', '/farms', body, token)).status, `${who} POST /farms`).toBe(403);
  }
  expect((await call('GET', '/farms')).status).toBe(401);
  for (const [who, token, want] of [['farmer', farmer1, 403], ['Platform Admin', s.tokens.super, 403], ['staff without it', plainStaffB, 403], ['verifier', verifierB, 200], ['municipal admin', s.tokens.adminB, 200]] as const) {
    expect((await call('GET', '/lgu/farms', undefined, token)).status, `${who} list`).toBe(want);
    expect((await call('GET', '/lgu/farms/pending-count', undefined, token)).status, `${who} count`).toBe(want);
    expect((await call('GET', '/lgu/farms/export?format=csv', undefined, token)).status, `${who} export`).toBe(want);
  }
  expect((await call('GET', '/lgu/farms')).status).toBe(401);
});

test('a bad outline is refused with its reason and never echoes a coordinate', async () => {
  const cases: [Record<string, unknown>, RegExp][] = [
    [{ name: 'x', ring: [[125.13, 8.15], [125.131, 8.15]] }, /at least 3 corners/],
    [{ name: 'x', ring: [[125.13, 8.15], [125.1309, 8.1509], [125.1309, 8.15], [125.13, 8.1509]] }, /crosses itself/],
    [{ name: 'x', ring: [[10, 10], [10.001, 10], [10.001, 10.001]] }, /outside the Philippines/],
    [{ name: '', ring: square(125.13, 8.15) }, /name/],
  ];
  for (const [body, reason] of cases) {
    const r = await call('POST', '/farms', body, farmer1);
    expect(r.status, JSON.stringify(body)).toBe(400);
    expect(String(r.body.error)).toMatch(reason);
    expect(JSON.stringify(r.body)).not.toMatch(/125\.13|8\.15/);
  }
  expect((await call('POST', '/farms', { name: 'x', ring: square(125.13, 8.15), crops: [], extra: 1 }, farmer1)).status).toBe(400); // STRICT_JSON is on
});

test('a draft is private: the verifier cannot list or open it; the owner reads it without the team-only fields', async () => {
  const made = await call('POST', '/farms', { name: 'Upper rice field', ring: square(125.13, 8.15), crops: ['rice'] }, farmer1);
  expect(made.status, JSON.stringify(made.body)).toBe(201);
  farmId = made.body.id;
  expect(made.body).toMatchObject({ name: 'Upper rice field', status: 'draft', version: 1, crops: ['rice'] });
  expect(Object.keys(made.body)).not.toEqual(expect.arrayContaining(['checks', 'tenantId', 'consentAt']));
  expect(made.body.areaHa).toBeGreaterThan(0.5);
  expect(JSON.stringify((await call('GET', '/lgu/farms', undefined, verifierB)).body)).not.toContain(farmId); // other specs may have sent farms of their own
  expect((await call('GET', `/lgu/farms/${farmId}`, undefined, verifierB)).status).toBe(404);
  expect((await call('POST', `/lgu/farms/${farmId}/verify`, { version: 1 }, verifierB)).status).toBe(404);
  expect((await call('GET', `/farms/${farmId}`, undefined, farmer2)).status).toBe(404); // another farmer
  expect((await call('DELETE', `/farms/${farmId}`, undefined, farmer2)).status).toBe(404);
});

test('sending needs the farmer to agree; then the verifier sees the outline, the checks and the farmer', async () => {
  const refused = await call('POST', `/farms/${farmId}/submit`, { acceptShare: false }, farmer1);
  expect(refused.status).toBe(400);
  expect(String(refused.body.error)).toMatch(/agree/);
  const sent = await call('POST', `/farms/${farmId}/submit`, { acceptShare: true }, farmer1);
  expect(sent.status, JSON.stringify(sent.body)).toBe(200);
  expect(sent.body.status).toBe('submitted');
  expect((await call('POST', `/farms/${farmId}/submit`, { acceptShare: true }, farmer1)).status).toBe(409); // not twice
  expect((await call('PUT', `/farms/${farmId}`, { name: 'x', ring: square(125.13, 8.15), crops: [] }, farmer1)).status).toBe(409); // not while the team has it
  expect((await call('DELETE', `/farms/${farmId}`, undefined, farmer1)).status).toBe(409);

  const list = await call('GET', '/lgu/farms', undefined, verifierB);
  const farm = list.body.find((f: { id: string }) => f.id === farmId);
  expect(farm).toBeTruthy();
  expect(farm).toMatchObject({ id: farmId, name: 'Upper rice field', status: 'submitted', version: 1 });
  expect(farm.farmerName).toMatch(/geo1/);
  expect(farm.ring.length).toBe(4);
  expect(farm.checks.map((c: { key: string }) => c.key).sort()).toEqual(['boundary', 'overlap', 'shape', 'size', 'valid_shape']);
  expect(farm.checks.find((c: { key: string }) => c.key === 'boundary').result).toBe('unavailable');
  expect((await call('GET', '/lgu/farms/pending-count', undefined, verifierB)).body.pending).toBeGreaterThanOrEqual(1);
  expect((await call('GET', `/farms/${farmId}`, undefined, farmer1)).body).not.toHaveProperty('checks');
});

test('a farm drawn on top of another is flagged for the verifier, and the other farmer is never told', async () => {
  const made = await call('POST', '/farms', { name: 'Second plot', ring: square(125.13 + D, 8.15), crops: [] }, farmer2); // half on the first farm
  secondId = made.body.id;
  const sent = await call('POST', `/farms/${secondId}/submit`, { acceptShare: true }, farmer2);
  expect(sent.status, JSON.stringify(sent.body)).toBe(200);
  expect(JSON.stringify(sent.body)).not.toMatch(/overlap|Upper rice/i);
  const view = (await call('GET', `/lgu/farms/${secondId}`, undefined, verifierB)).body;
  const overlap = view.checks.find((c: { key: string }) => c.key === 'overlap');
  expect(overlap.result).toBe('flag');
  expect(overlap.message).not.toMatch(/Upper rice|geo1|125\./);
});

test("Municipality A's verifier sees none of B's farms and cannot decide them", async () => {
  expect((await call('GET', '/lgu/farms', undefined, verifierA)).body).toEqual([]);
  expect((await call('GET', '/lgu/farms/pending-count', undefined, verifierA)).body.pending).toBe(0);
  for (const id of [farmId, secondId]) {
    expect((await call('GET', `/lgu/farms/${id}`, undefined, verifierA)).status).toBe(404);
    expect((await call('POST', `/lgu/farms/${id}/verify`, { version: 1 }, verifierA)).status).toBe(404);
    expect((await call('POST', `/lgu/farms/${id}/reject`, { version: 1, reason: 'not mine' }, verifierA)).status).toBe(404);
  }
  const geo = await call('GET', '/lgu/farms/export?format=geojson&status=submitted', undefined, verifierA);
  expect(geo.status).toBe(200);
  expect(JSON.stringify(geo.body)).not.toMatch(/Upper rice|Second plot/);
});

test('a decision needs the version that was looked at; sending back needs a reason the farmer then reads', async () => {
  expect((await call('POST', `/lgu/farms/${secondId}/reject`, { version: 1, reason: 'no' }, verifierB)).status).toBe(400); // too short
  expect((await call('POST', `/lgu/farms/${secondId}/verify`, { version: 7 }, verifierB)).status).toBe(409); // stale
  const rej = await call('POST', `/lgu/farms/${secondId}/reject`, { version: 1, reason: 'Half of this lies on the neighbour farm' }, verifierB);
  expect(rej.status, JSON.stringify(rej.body)).toBe(200);
  const mine = (await call('GET', `/farms/${secondId}`, undefined, farmer2)).body;
  expect(mine).toMatchObject({ status: 'rejected', decisionNote: 'Half of this lies on the neighbour farm' });
  expect((await call('POST', `/lgu/farms/${secondId}/verify`, { version: 1 }, verifierB)).status).toBe(409); // already decided
  const bell = (await call('GET', '/notifications', undefined, farmer2)).body;
  const items = (Array.isArray(bell) ? bell : bell.items ?? bell.notifications ?? []) as { title: string; message: string; link?: string }[];
  expect(items.some((n) => /sent back/i.test(n.title) && n.link === '/farms' && !/125\./.test(n.message))).toBe(true);
});

test('verifying records the visit, shows to the farmer, and the exports hold only verified farms, safely', async () => {
  const ok = await call('POST', `/lgu/farms/${farmId}/verify`, { version: 1, visited: new Date().toISOString().slice(0, 10) }, verifierB);
  expect(ok.status, JSON.stringify(ok.body)).toBe(200);
  expect(ok.body.status).toBe('verified');
  expect((await call('GET', `/farms/${farmId}`, undefined, farmer1)).body.status).toBe('verified');
  expect((await call('DELETE', `/farms/${farmId}`, undefined, farmer1)).status).toBe(409); // a verified farm is not deleted by the farmer

  const csv = await fetch(`${process.env.E2E_API_URL ?? 'http://localhost:8091'}/api/lgu/farms/export?format=csv`, { headers: { Authorization: `Bearer ${verifierB}` } });
  expect(csv.status).toBe(200);
  const bytes = new Uint8Array(await csv.arrayBuffer());
  expect([...bytes.slice(0, 3)]).toEqual([0xef, 0xbb, 0xbf]); // a byte order mark, so a spreadsheet reads UTF-8
  const text = new TextDecoder().decode(bytes);
  expect(text).toContain('Upper rice field');
  expect(text).not.toContain('Second plot'); // sent back, not verified
  expect(text.split('\n')[0]).toContain('centroid_lon');
  const geo = await call('GET', '/lgu/farms/export?format=geojson', undefined, verifierB);
  expect(geo.body.type).toBe('FeatureCollection');
  const mine = geo.body.features.filter((f: { properties: { name: string } }) => f.properties.name === 'Upper rice field');
  expect(mine).toHaveLength(1);
  const ring = mine[0].geometry.coordinates[0];
  expect(ring[0]).toEqual(ring[ring.length - 1]);
  expect(ring[0][0]).toBeGreaterThan(125);
});

test('a verifier withdraws a verification with a reason; the farmer reads it, fixes the farm and sends it again', async () => {
  const made = await call('POST', '/farms', { name: 'Withdrawn plot', ring: square(125.3, 8.3), crops: [] }, farmer1);
  expect(made.status, JSON.stringify(made.body)).toBeLessThan(300);
  const id = made.body.id as string;
  expect((await call('POST', `/farms/${id}/submit`, { acceptShare: true }, farmer1)).status).toBe(200);
  expect((await call('POST', `/lgu/farms/${id}/revoke`, { version: 1, reason: 'not verified yet' }, verifierB)).status).toBe(409); // only a verified farm
  expect((await call('POST', `/lgu/farms/${id}/verify`, { version: 1 }, verifierB)).status).toBe(200);
  expect((await call('POST', `/lgu/farms/${id}/revoke`, { version: 1, reason: 'x' }, verifierB)).status).toBe(400);
  expect((await call('POST', `/lgu/farms/${id}/revoke`, { version: 1, reason: 'cross-tenant probe' }, verifierA)).status).toBe(404);
  expect((await call('POST', `/lgu/farms/${id}/revoke`, { version: 1, reason: 'no permission' }, plainStaffB)).status).toBe(403);
  expect((await call('POST', `/lgu/farms/${id}/revoke`, { version: 1, reason: 'the farmer cannot' }, farmer1)).status).toBe(403);
  const out = await call('POST', `/lgu/farms/${id}/revoke`, { version: 1, reason: 'The title was not shown' }, verifierB);
  expect(out.status, JSON.stringify(out.body)).toBe(200);
  expect(await call('GET', `/farms/${id}`, undefined, farmer1).then((r) => r.body)).toMatchObject({ status: 'rejected', decisionNote: 'The title was not shown' });
  const bell = (await call('GET', '/notifications', undefined, farmer1)).body;
  const items = (Array.isArray(bell) ? bell : bell.items ?? bell.notifications ?? []) as { title: string; message: string }[];
  expect(items.some((n) => /withdrawn/i.test(n.title) && !/125\./.test(n.message))).toBe(true);
  expect((await call('POST', `/farms/${id}/submit`, { acceptShare: true }, farmer1)).status).toBe(200);
  expect((await call('DELETE', `/farms/${id}`, undefined, farmer1)).status).toBe(409); // submitted again: the team has it
});

const API = process.env.E2E_API_URL ?? 'http://localhost:8091';
const PDF = Buffer.from('%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF');
async function uploadEvidence(token: string, name: string, body: Buffer, type: string, kind = 'farm_evidence') {
  const form = new FormData();
  form.append('file', new Blob([new Uint8Array(body)], { type }), name);
  form.append('kind', kind);
  const res = await fetch(`${API}/api/files`, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: form });
  return { status: res.status, body: (await res.json().catch(() => ({}))) as { url?: string } };
}

test('a program can ask for a verified farm: the farmer applies with it, the reviewer sees it as it is now, and the numbers stay tenant-scoped', async () => {
  const s = readState();
  const deadline = new Date(Date.now() + 30 * 86_400_000).toISOString().slice(0, 10);
  const prog = await call('POST', '/programs', { title: `Verified farm only ${STAMP}`, description: 'Needs a verified farm', agency: 'MAO', deadline, eligibilityCriteria: [], requiredDocuments: [], requireVerifiedFarm: true }, s.tokens.adminB);
  expect(prog.status, JSON.stringify(prog.body)).toBeLessThan(300);
  expect(prog.body.requireVerifiedFarm).toBe(true);
  const pid = prog.body.id as string;
  const apply = (token: string, body: Record<string, unknown>) => call('POST', `/programs/${pid}/applications`, { farmSizeHectares: 9, cropsGrown: ['typed'], submittedDocs: [], ...body }, token);

  expect((await apply(farmer1, {})).status).toBe(400); // no farm
  const fid = await sendFarm(farmer1, 'Apply plot', 125.6, 8.6);
  const early = await apply(farmer1, { farmId: fid });
  expect(early.status).toBe(400);
  expect(String(early.body.error)).toMatch(/verified/);
  expect((await apply(farmer2, { farmId: fid })).status).toBe(400); // somebody else's farm
  expect((await call('POST', `/lgu/farms/${fid}/verify`, { version: 1 }, verifierB)).status).toBe(200);
  const done = await apply(farmer1, { farmId: fid });
  expect(done.status, JSON.stringify(done.body)).toBe(201);
  const mine = (await call('GET', `/farms/${fid}`, undefined, farmer1)).body;
  expect(done.body.farmSizeHectares).toBe(mine.areaHa); // the farm's size, not the typed 9
  expect(done.body.farmVerifiedAtApply).toBe(true);

  const seen = (await call('GET', `/programs/${pid}/applications`, undefined, s.tokens.adminB)).body as { farm?: { name: string; verified: boolean } }[];
  expect(seen[0].farm).toMatchObject({ name: 'Apply plot', verified: true });
  expect(JSON.stringify(seen)).not.toMatch(/"ring"|centroid|125\.6/);
  expect((await call('GET', `/programs/${pid}/applications`, undefined, s.tokens.adminA)).status).toBeGreaterThanOrEqual(403); // not A's program
  expect(JSON.stringify((await call('GET', `/programs/${pid}/applications`, undefined, s.tokens.super)).body)).not.toContain('Apply plot'); // the Platform Admin gets no farm summary

  const stats = (await call('GET', '/lgu/farms/stats', undefined, verifierB)).body;
  expect(stats.farms).toBeGreaterThanOrEqual(1);
  expect(JSON.stringify(stats)).not.toMatch(/Apply plot|125\.6/);
  expect((await call('GET', '/lgu/farms/stats', undefined, verifierA)).body.farms).toBe(0);
  expect((await call('GET', '/lgu/farms/stats', undefined, plainStaffB)).status).toBe(403);
  expect((await call('GET', '/lgu/farms/stats', undefined, s.tokens.super)).status).toBe(403);
  expect((await call('GET', '/lgu/farms/stats', undefined, farmer1)).status).toBe(403);

  expect((await call('POST', `/lgu/farms/${fid}/revoke`, { version: 1, reason: 'Checked again and not enough' }, verifierB)).status).toBe(200);
  const later = (await call('GET', `/programs/${pid}/applications`, undefined, s.tokens.adminB)).body as { farm?: { verified: boolean }; farmVerifiedAtApply?: boolean }[];
  expect(later[0].farm?.verified).toBe(false);
  expect(later[0].farmVerifiedAtApply).toBe(true);
});

test('a farmer attaches a PDF to a farm; only the owner and the municipality verifiers can open it', async () => {
  const up = await uploadEvidence(farmer1, 'title deed.pdf', PDF, 'application/pdf');
  expect(up.status, JSON.stringify(up.body)).toBe(201);
  const fileUrl = up.body.url as string;
  expect((await uploadEvidence(verifierB, 'x.pdf', PDF, 'application/pdf')).status).toBe(403); // staff do not attach files
  expect((await uploadEvidence(farmer1, 'x.pdf', PDF, 'application/pdf', 'payment_proof')).status).toBe(400); // a PDF is only farm evidence
  const made = await call('POST', '/farms', { name: 'Documented plot', ring: square(125.4, 8.4), crops: [], evidence: [{ url: fileUrl, name: 'title deed.pdf' }] }, farmer1);
  expect(made.status, JSON.stringify(made.body)).toBeLessThan(300);
  expect(made.body.evidence).toHaveLength(1);
  expect(made.body.evidence[0]).toMatchObject({ name: 'title deed.pdf', kind: 'document' });
  const id = made.body.id as string;
  // another farmer cannot attach the first farmer's file to their own farm
  const stolen = await call('POST', '/farms', { name: 'Not mine', ring: square(125.45, 8.45), crops: [], evidence: [{ url: fileUrl, name: 'x.pdf' }] }, farmer2);
  expect(stolen.status).toBe(400);
  expect((await call('POST', `/farms/${id}/submit`, { acceptShare: true }, farmer1)).status).toBe(200);
  const seen = (await call('GET', `/lgu/farms/${id}`, undefined, verifierB)).body;
  expect(seen.evidence).toHaveLength(1);
  const link = `${API}${seen.evidence[0].url}`;
  const opened = await fetch(link);
  expect(opened.status).toBe(200);
  expect(opened.headers.get('content-type')).toBe('application/pdf');
  expect(opened.headers.get('content-disposition')).toMatch(/^attachment/);
  expect(Buffer.from(await opened.arrayBuffer()).equals(PDF)).toBe(true);
  expect((await fetch(link.split('?')[0])).status).toBe(404); // no signed link, no file
  expect((await fetch(link.replace(/sig=[^&]+/, 'sig=AAAA'))).status).toBe(404);
  // municipality A's verifier never receives the file or the farm
  expect((await call('GET', `/lgu/farms/${id}`, undefined, verifierA)).status).toBe(404);
  // the verifier's decision log and the audit trail carry no file name
  const trail = JSON.stringify((await call('GET', '/audit-logs?limit=100', undefined, verifierB)).body);
  expect(trail).not.toMatch(/title deed/);
  // detaching: sent back, the farmer removes the file and it stops opening
  expect((await call('POST', `/lgu/farms/${id}/reject`, { version: 1, reason: 'Please send a clearer document' }, verifierB)).status).toBe(200);
  const edited = await call('PUT', `/farms/${id}`, { name: 'Documented plot', ring: square(125.4, 8.4), crops: [], evidence: [] }, farmer1);
  expect(edited.status, JSON.stringify(edited.body)).toBe(200);
  expect(edited.body.evidence ?? []).toHaveLength(0);
  expect((await fetch(link)).status).toBe(404);
});

test('on screen the farmer attaches a file in the editor and the verifier opens it from the farm', async ({ browser }) => {
  const made = await call('POST', '/farms', { name: 'Files on screen', ring: square(125.5, 8.5), crops: [] }, farmer1);
  expect(made.status, JSON.stringify(made.body)).toBe(201);
  const { ctx, page } = await openFarms(browser, farmer1);
  const card = page.getByRole('listitem').filter({ hasText: 'Files on screen' });
  await card.getByRole('button', { name: /Change/ }).click();
  await page.getByLabel('Add a photo or PDF').setInputFiles({ name: 'ui-deed.pdf', mimeType: 'application/pdf', buffer: PDF });
  await expect(page.getByText('ui-deed.pdf')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Remove ui-deed.pdf' })).toBeVisible();
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(card).toContainText('1 file attached');
  await ctx.close();
  expect((await call('POST', `/farms/${made.body.id}/submit`, { acceptShare: true }, farmer1)).status).toBe(200);

  const team = await openTeam(browser, verifierB);
  await team.page.getByRole('button', { name: /Files on screen/ }).click();
  const link = team.page.getByRole('link', { name: 'ui-deed.pdf' });
  await expect(link).toBeVisible();
  expect(await link.getAttribute('href')).toMatch(/\/api\/files\/[0-9a-f]{24}\?exp=\d+&sig=/);
  await team.ctx.close();
});

test('the audit trail records each step and no outline', async () => {
  const s = readState();
  const log = (await call('GET', '/audit-logs?limit=100', undefined, s.tokens.adminB)).body;
  const actions = (log.items as { action: string }[]).map((e) => e.action);
  for (const a of ['farm.submit', 'farm.verify', 'farm.reject', 'farm.list_view', 'farm.export']) expect(actions, a).toContain(a);
  const farmEntries = JSON.stringify((log.items as { action: string }[]).filter((e) => e.action.startsWith('farm.')));
  expect(farmEntries).not.toMatch(/125\.1[23]\d{2}|8\.1[45]\d{2}/);
  const a = (await call('GET', '/audit-logs?limit=100', undefined, s.tokens.adminA)).body;
  expect((a.items as { action: string }[]).filter((e) => e.action.startsWith('farm.') && /Upper rice|Second plot/.test(JSON.stringify(e)))).toEqual([]);
});

test('editing a verified farm: a new name keeps it verified, a new outline sends it back to a draft', async () => {
  const renamed = await call('PUT', `/farms/${farmId}`, { name: 'Upper rice paddy', ring: square(125.13, 8.15), crops: ['rice'] }, farmer1);
  expect(renamed.body).toMatchObject({ status: 'verified', version: 1, name: 'Upper rice paddy' });
  const moved = await call('PUT', `/farms/${farmId}`, { name: 'Upper rice paddy', ring: square(125.13, 8.1507), crops: ['rice'] }, farmer1);
  expect(moved.body).toMatchObject({ status: 'draft', version: 2 });
  expect(JSON.stringify((await call('GET', '/lgu/farms?status=verified', undefined, verifierB)).body)).not.toContain(farmId);
});

// ── the farmer's screen ─────────────────────────────────────────────────────────────────────────────────────────────────────────────

async function openFarms(browser: Browser, token: string, viewport?: { width: number; height: number }) {
  const ctx = await browser.newContext(viewport ? { viewport } : undefined);
  await ctx.route('**/api.mapbox.com/**', (r) => r.abort()); // no real map tiles in a test
  await ctx.addInitScript(() => localStorage.setItem('agriconnect_farm_howto_seen', '1')); // the walkthrough has its own spec (61)
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto('/farms');
  await expect(page.getByRole('heading', { name: 'My Farms', level: 1 })).toBeVisible();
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

test('a farmer marks a farm on the map, saves a draft, and sends it only after agreeing', async ({ browser }) => {
  const s = readState();
  const fresh = await invite('/tenant/invites', { email: `geoui.${STAMP}@e2e.test`, firstName: 'geoui', lastName: 'Farm', role: 'farmer' }, s.tokens.adminB);
  const { ctx, page } = await openFarms(browser, fresh);
  await expect(page.getByText('You have not marked a farm yet.')).toBeVisible();

  await page.getByRole('button', { name: /Mark a farm/ }).click();
  await expect(page.getByRole('button', { name: 'Save as a draft' })).toBeDisabled(); // no name, no outline
  await page.getByLabel('Farm name').fill('Hillside corn');
  await page.getByLabel(/Crops/).fill('corn, Corn, banana');
  await drawSquare(page);
  await expect(page.getByRole('status').filter({ hasText: '4 corners' })).toContainText('ha');
  await page.getByRole('button', { name: 'Save as a draft' }).click();

  const card = page.getByRole('listitem').filter({ hasText: 'Hillside corn' });
  await expect(card).toContainText('Draft');
  await expect(card).toContainText('Corn, Banana');
  await card.getByRole('button', { name: /Send to my municipality/ }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('button', { name: 'Send for checking' })).toBeDisabled();
  await dialog.getByLabel(/I agree/).check();
  await dialog.getByRole('button', { name: 'Send for checking' }).click();
  await expect(card).toContainText('Sent for checking');
  await expect(card.getByRole('button', { name: /Change/ })).toHaveCount(0);
  await expect(card.getByRole('button', { name: /Delete/ })).toHaveCount(0);

  // the team decides; the farmer reads it on reload
  const team = (await call('GET', '/lgu/farms?status=submitted', undefined, verifierB)).body as { id: string; name: string; version: number }[];
  const mine = team.find((f) => f.name === 'Hillside corn')!;
  expect((await call('POST', `/lgu/farms/${mine.id}/reject`, { version: mine.version, reason: 'Please redraw along the road' }, verifierB)).status).toBe(200);
  await page.reload();
  await expect(card).toContainText('Sent back');
  await expect(card).toContainText('Please redraw along the road');
  await card.getByRole('button', { name: /Delete/ }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete farm' }).click();
  await expect(page.getByText('You have not marked a farm yet.')).toBeVisible();
  await ctx.close();
});

test('the farmers page works on a 360 px phone: no sideways scroll, 44 px buttons', async ({ browser }) => {
  const { ctx, page } = await openFarms(browser, farmer1, { width: 360, height: 740 });
  await expect(page.getByRole('listitem').filter({ hasText: 'Upper rice paddy' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  for (const b of await page.getByRole('main').getByRole('button').all()) {
    const box = await b.boundingBox();
    if (box) expect(box.height, await b.innerText()).toBeGreaterThanOrEqual(43.5);
  }
  await ctx.close();
});

test('other roles see the farmers-only message, and the menu item is only the farmer\'s', async ({ browser }) => {
  const s = readState();
  const ctx = await browser.newContext();
  await signIn(ctx, s.tokens.adminB);
  const page = await ctx.newPage();
  await page.goto('/farms');
  await expect(page.getByText('My Farms is for farmer accounts.')).toBeVisible();
  await expect(page.locator('aside').getByText('My Farms', { exact: true })).toHaveCount(0);
  await ctx.close();
});

// ── the municipality team's screen ───────────────────────────────────────────────────────────────────────────────────────────────────

async function sendFarm(token: string, name: string, lon: number, lat: number): Promise<string> {
  const made = await call('POST', '/farms', { name, ring: square(lon, lat), crops: ['rice'] }, token);
  expect(made.status, JSON.stringify(made.body)).toBe(201);
  expect((await call('POST', `/farms/${made.body.id}/submit`, { acceptShare: true }, token)).status).toBe(200);
  return made.body.id as string;
}

async function openTeam(browser: Browser, token: string, viewport?: { width: number; height: number }) {
  const ctx = await browser.newContext(viewport ? { viewport } : undefined);
  await ctx.route('**/api.mapbox.com/**', (r) => r.abort());
  await signIn(ctx, token);
  const page = await ctx.newPage();
  await page.goto('/lgu/farms');
  return { ctx, page };
}

test('staff without the permission, and the Platform Admin, have no Farm Verification and are turned away', async ({ browser }) => {
  const s = readState();
  for (const token of [plainStaffB, s.tokens.super]) {
    const { ctx, page } = await openTeam(browser, token);
    await page.waitForLoadState('networkidle');
    await expect(page.getByRole('heading', { name: 'Farm Verification', level: 1 })).toHaveCount(0);
    await expect(page.locator('aside').getByText('Farm Verification')).toHaveCount(0);
    await expect(page).toHaveURL(/\/dashboard/); // turned away
    await ctx.close();
  }
});

test('a verifier sees the waiting farm with its checks, verifies it with a visit date, and sends another back with a reason', async ({ browser }) => {
  const a = await sendFarm(farmer1, 'Queue farm one', 125.14, 8.16);
  const b = await sendFarm(farmer2, 'Queue farm two', 125.15, 8.17);
  const { ctx, page } = await openTeam(browser, verifierB);
  await expect(page.getByRole('heading', { name: 'Farm Verification', level: 1 })).toBeVisible();
  await expect(page.locator('aside').getByText('Farm Verification')).toBeVisible();
  await expect(page.getByText('does not prove who owns the land')).toBeVisible();
  const one = page.getByRole('button', { name: /Queue farm one/ });
  await expect(one).toBeVisible();
  await one.click();
  await expect(page.getByRole('heading', { name: 'Queue farm one', level: 2 })).toBeVisible();
  await expect(page.getByText('Automatic checks')).toBeVisible();
  await expect(page.getByText('Inside the municipality')).toBeVisible();
  await expect(page.getByText('Not available').first()).toBeVisible();

  await page.getByRole('button', { name: 'Verify', exact: true }).click();
  await page.getByLabel(/Visited on site/).fill(new Date().toISOString().slice(0, 10));
  await page.getByRole('dialog').getByRole('button', { name: 'Verify farm' }).click();
  await expect(page.getByText('Farm verified')).toBeVisible();
  expect((await call('GET', `/farms/${a}`, undefined, farmer1)).body.status).toBe('verified');

  await page.getByRole('button', { name: /Queue farm two/ }).click();
  await page.getByRole('button', { name: 'Send back' }).click();
  const dlg = page.getByRole('dialog');
  await dlg.getByLabel(/Reason the farmer will read/).fill('ab');
  await dlg.getByRole('button', { name: 'Send back' }).click();
  await expect(dlg.getByRole('alert')).toContainText('at least 3');
  await dlg.getByLabel(/Reason the farmer will read/).fill('The corner near the river looks wrong');
  await dlg.getByRole('button', { name: 'Send back' }).click();
  await expect(page.getByText('Farm sent back')).toBeVisible();
  expect((await call('GET', `/farms/${b}`, undefined, farmer2)).body).toMatchObject({ status: 'rejected', decisionNote: 'The corner near the river looks wrong' });

  await page.getByRole('tab', { name: 'Verified' }).click();
  await expect(page.getByRole('button', { name: /Queue farm one/ })).toBeVisible();
  await page.getByRole('tab', { name: 'Sent back' }).click();
  await expect(page.getByRole('button', { name: /Queue farm two/ })).toBeVisible();
  await ctx.close();
});

test('if a colleague decides first, the verifier is told the farm changed and the list reloads', async ({ browser }) => {
  const s = readState();
  const other = await invite('/tenant/staff', { email: `verb2.${STAMP}@e2e.test`, firstName: 'Second', lastName: 'Verifier', preset: 'farm_verifier' }, s.tokens.adminB);
  const id = await sendFarm(farmer1, 'Race farm', 125.16, 8.18);
  const { ctx, page } = await openTeam(browser, verifierB);
  await page.getByRole('button', { name: /Race farm/ }).click();
  expect((await call('POST', `/lgu/farms/${id}/verify`, { version: 1 }, other)).status).toBe(200);
  await page.getByRole('button', { name: 'Verify', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Verify farm' }).click();
  await expect(page.getByText('This farm changed')).toBeVisible();
  await expect(page.getByRole('button', { name: /Race farm/ })).toHaveCount(0); // it left the waiting list
  await ctx.close();
});

test("the Verified tab shows the municipality's farms on one map and downloads both exports", async ({ browser }) => {
  const { ctx, page } = await openTeam(browser, verifierB);
  await page.getByRole('tab', { name: 'Verified' }).click();
  await expect(page.getByRole('region', { name: /Map of the farms/ })).toBeVisible();
  const csv = page.waitForEvent('download');
  await page.getByRole('button', { name: /Download CSV/ }).click();
  expect((await csv).suggestedFilename()).toMatch(/\.csv$/);
  const geo = page.waitForEvent('download');
  await page.getByRole('button', { name: /Download GeoJSON/ }).click();
  expect((await geo).suggestedFilename()).toMatch(/\.geojson$/);
  await ctx.close();
});

test("Municipality A's team sees an empty queue on screen", async ({ browser }) => {
  const { ctx, page } = await openTeam(browser, verifierA);
  await expect(page.getByText('No farms are waiting.')).toBeVisible();
  await expect(page.getByText(/Queue farm|Race farm|Upper rice/)).toHaveCount(0);
  await ctx.close();
});

test('both farm pages, with data, have no serious accessibility problems in either theme or size', async ({ browser }) => {
  for (const theme of ['light', 'dark']) {
    for (const size of [{ width: 1280, height: 900 }, { width: 390, height: 844 }]) {
      for (const [who, token, path] of [['farmer', farmer1, '/farms'], ['team', verifierB, '/lgu/farms']] as const) {
        const ctx = await browser.newContext({ viewport: size });
        await ctx.route('**/api.mapbox.com/**', (r) => r.abort());
        await ctx.addInitScript((t) => localStorage.setItem('agriconnect_theme', t), theme);
        await signIn(ctx, token);
        const page = await ctx.newPage();
        await page.goto(path);
        await page.waitForLoadState('networkidle');
        await page.waitForTimeout(500);
        if (who === 'team') await page.getByRole('tab', { name: 'Verified' }).click();
        await page.waitForTimeout(300);
        const res = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze();
        const blocking = res.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes.slice(0, 2).map((n) => n.target.join(' ')).join(' | ')}`);
        expect(blocking, `${who} ${theme} ${size.width}`).toEqual([]);
        await ctx.close();
      }
    }
  }
});
