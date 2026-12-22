import { expect, test } from '../helpers/fixtures';
import { API, call, acceptInviteLink, PASSWORD } from '../helpers/api';
import { readState, storage } from '../helpers/state';

// Municipality A's people try every governed record of Municipality B through the real API. Each attempt must be refused as if the
// record did not exist (404, so its existence is not confirmed) and must leave B's data unchanged. This spec is the proof behind
// AUTHZ_MATRIX.md: when a governed route is added, add its attempts here (the route list is pinned by internal/router/testdata/routes.golden).
test.describe.configure({ mode: 'serial' });

type Reply = { status: number; body: any };
const B: Record<string, any> = {}; // what Municipality B owns
let farmerBToken = '';
const looks: string[] = []; // every attempt, for the table printed at the end

/** A refused attempt: 404 (the record "does not exist"). Anything else is recorded and fails the test. */
async function refused(label: string, res: Reply | Promise<Reply>, ...also: number[]) {
  const r = await res;
  looks.push(`${String(r.status).padEnd(4)} ${label}`);
  expect.soft([404, ...also], `${label} answered ${r.status} ${JSON.stringify(r.body)}`).toContain(r.status);
}

// every id of a governed route is checked: an id that is not an id is "not found" too
test('a malformed id is "not found", not an error page', async () => {
  const s = readState();
  for (const [method, path] of [
    ['PUT', '/admin/users/nope/approve'], ['PUT', '/tenant/staff/nope'], ['DELETE', '/tenant/invites/nope'], ['POST', '/tenant/invites/nope/resend'],
    ['PUT', '/programs/nope/status'], ['GET', '/programs/nope/applications'], ['PUT', '/programs/applications/nope/status'], ['GET', '/programs/nope/list'],
    ['PUT', '/market-prices/nope'], ['DELETE', '/market-prices/nope'], ['GET', '/lgu/farms/nope'], ['POST', '/lgu/farms/nope/verify'], ['POST', '/lgu/farms/nope/reject'], ['POST', '/lgu/farms/nope/revoke'], ['PUT', '/lgu/farms/assist/nope'], ['DELETE', '/lgu/farms/assist/nope'], ['GET', '/guides/nope'], ['GET', '/billing/invoices/nope'],
  ] as const) {
    await refused(`adminA: ${method} ${path}`, call(method, path, method === 'GET' ? undefined : {} /* an empty body: the id is what is wrong */, s.tokens.adminA));
  }
});

test('Municipality B owns a pending farmer, an invite, a program with a beneficiary list, an application, a price, a guide and staff', async () => {
  const s = readState();
  const adminB = s.tokens.adminB;
  const place = s.tenants.B;
  const stamp = `${s.run}${Date.now().toString(36)}`.slice(-8);

  // a pending self-registered farmer attached to B by place
  const reg = await call('POST', '/auth/register', { email: `pendingb.${stamp}@e2e.test`, password: PASSWORD, role: 'farmer', firstName: 'Pen', lastName: 'Ding', locationCode: place.barangayCode });
  expect(reg.status, JSON.stringify(reg.body)).toBe(201);
  B.pendingId = reg.body.user.id;

  // an invited, not yet accepted member, and an accepted farmer
  const inv = await call('POST', '/tenant/invites', { email: `invb.${stamp}@e2e.test`, firstName: 'Inv', lastName: 'Ited', role: 'buyer' }, adminB);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  B.invitedId = inv.body.userId;
  const fInv = await call('POST', '/tenant/invites', { email: `farmb.${stamp}@e2e.test`, firstName: 'Far', lastName: 'Mer', role: 'farmer' }, adminB);
  farmerBToken = (await acceptInviteLink(fInv.body.inviteLink)).token;
  B.farmerId = (await call('GET', '/users/me', undefined, farmerBToken)).body.id;

  // staff
  const staff = (await call('GET', '/tenant/staff', undefined, adminB)).body as { id: string; email: string }[];
  B.staffId = staff.find((u) => u.email.toLowerCase() === s.emails.staffB.toLowerCase())!.id;

  // programs: one open for applications, one with a beneficiary list
  const prog = await call('POST', '/programs', { title: `B seed program ${stamp}`, description: 'd', agency: 'DA', eligibilityCriteria: [], requiredDocuments: [], deadline: '2030-01-01' }, adminB);
  expect(prog.status, JSON.stringify(prog.body)).toBeLessThan(300);
  B.programId = prog.body.id;
  const app = await call('POST', `/programs/${B.programId}/applications`, { farmSizeHectares: 1, cropsGrown: ['Rice'], submittedDocs: [] }, farmerBToken);
  expect(app.status, JSON.stringify(app.body)).toBeLessThan(300);
  B.applicationId = app.body.id;
  const lst = await call('POST', '/programs', { title: `B beneficiaries ${stamp}`, description: 'd', agency: 'DA', eligibilityCriteria: [], requiredDocuments: [], deadline: '2030-01-01', type: 'beneficiary_list' }, adminB);
  expect(lst.status, JSON.stringify(lst.body)).toBeLessThan(300);
  B.listProgramId = lst.body.id;
  const form = new FormData();
  form.append('file', new Blob([`%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF B ${stamp}`], { type: 'application/pdf' }), 'beneficiaries.pdf');
  const up = await fetch(`${API}/api/programs/${B.listProgramId}/list`, { method: 'PUT', headers: { Authorization: `Bearer ${adminB}` }, body: form });
  expect(up.status, await up.clone().text()).toBe(200);

  // a catalog crop and a price recorded by B's staff
  const crop = await call('POST', '/platform/crops', { name: `Isocrop${stamp}`, category: 'grains_cereals', defaultUnit: 'kg', units: ['kg'], localNames: [] }, s.tokens.super);
  expect(crop.status, JSON.stringify(crop.body)).toBe(201);
  B.cropId = crop.body.id;
  const price = await call('POST', '/market-prices', { cropId: B.cropId, unit: 'kg', price: 40, marketLocation: 'B market', recordedAt: new Date().toISOString().slice(0, 10), source: 'e2e' }, s.tokens.staffB);
  expect(price.status, JSON.stringify(price.body)).toBeLessThan(300);
  B.priceId = price.body.id;

  // a guide of B's (a draft: only B's managers may even read it)
  const guide = await call('POST', '/guides', { title: `B guide ${stamp}`, summary: 's', topic: 'crop', language: 'english', overview: 'o', materials: [], steps: [{ title: 'a', details: 'b' }], warning: '', coverUrl: '' }, adminB);
  expect(guide.status, JSON.stringify(guide.body)).toBe(201);
  B.guideId = guide.body.id;

  // a farm of B's farmer, sent for checking (only B's verifiers may read its outline)
  const farm = await call('POST', '/farms', { name: `B farm ${stamp}`, ring: [[125.2, 8.2], [125.2009, 8.2], [125.2009, 8.2009], [125.2, 8.2009]], crops: [] }, farmerBToken);
  expect(farm.status, JSON.stringify(farm.body)).toBe(201);
  B.farmId = farm.body.id;
  expect((await call('POST', `/farms/${B.farmId}/submit`, { acceptShare: true }, farmerBToken)).status).toBe(200);
});

for (const actor of ['adminA', 'staffA'] as const) {
  test(`${actor} (Municipality A) cannot reach B's people`, async () => {
    const s = readState();
    const t = s.tokens[actor];
    for (const [what, id] of [['pending farmer', B.pendingId], ['staff member', B.staffId]] as const) {
      for (const action of ['approve', 'reject', 'suspend', 'unsuspend']) {
        await refused(`${actor}: PUT /admin/users/{B ${what}}/${action}`, call('PUT', `/admin/users/${id}/${action}`, action === 'reject' ? { reason: 'Not eligible for this program' } : undefined, t));
      }
    }
    const users = (await call('GET', '/admin/users', undefined, t)).body as { id: string }[] | { users: { id: string }[] };
    const list = (Array.isArray(users) ? users : users.users) ?? []; // a staff member without users.approve is refused the list
    expect(list.map((u) => u.id), 'B users in A\'s list').not.toContain(B.pendingId);
    expect(list.map((u) => u.id)).not.toContain(B.farmerId);
  });
}

test("adminA cannot manage B's staff or invitations", async () => {
  const s = readState();
  const t = s.tokens.adminA;
  await refused('adminA: PUT /tenant/staff/{B staff}', call('PUT', `/tenant/staff/${B.staffId}`, { permissions: ['users.approve'] }, t));
  await refused('adminA: POST /tenant/invites/{B invite}/resend', call('POST', `/tenant/invites/${B.invitedId}/resend`, undefined, t));
  await refused('adminA: DELETE /tenant/invites/{B invite}', call('DELETE', `/tenant/invites/${B.invitedId}`, undefined, t));
  const staff = (await call('GET', '/tenant/staff', undefined, t)).body as { id: string }[];
  expect(staff.map((u) => u.id)).not.toContain(B.staffId);
  const invites = (await call('GET', '/tenant/invites', undefined, t)).body as { id: string }[];
  expect(invites.map((u) => u.id)).not.toContain(B.invitedId);
  // the Platform Admin's routes are not for a municipality at all
  await refused('adminA: GET /platform/tenants', call('GET', '/platform/tenants', undefined, t), 403);
  await refused("adminA: GET /platform/tenants/{B}/export", call('GET', `/platform/tenants/${s.tenants.B.id}/export`, undefined, t), 403);
  await refused("adminA: POST /platform/tenants/{B}/admin", call('POST', `/platform/tenants/${s.tenants.B.id}/admin`, { email: 'x@e2e.test', firstName: 'X', lastName: 'Y' }, t), 403);
});

for (const actor of ['adminA', 'staffA'] as const) {
  test(`${actor} cannot touch B's programs, applications, beneficiary list, prices or guides`, async () => {
    const s = readState();
    const t = s.tokens[actor];
    await refused(`${actor}: PUT /programs/{B}/status`, call('PUT', `/programs/${B.programId}/status`, { status: 'closed' }, t));
    await refused(`${actor}: GET /programs/{B}/applications`, call('GET', `/programs/${B.programId}/applications`, undefined, t));
    await refused(`${actor}: PUT /programs/applications/{B app}/status`, call('PUT', `/programs/applications/${B.applicationId}/status`, { status: 'approved', remarks: 'x' }, t));
    await refused(`${actor}: GET /programs/{B list}/list`, call('GET', `/programs/${B.listProgramId}/list`, undefined, t));
    await refused(`${actor}: DELETE /programs/{B list}/list`, call('DELETE', `/programs/${B.listProgramId}/list`, undefined, t));
    const form = new FormData();
    form.append('file', new Blob(['%PDF-1.4 replaced'], { type: 'application/pdf' }), 'x.pdf');
    await refused(`${actor}: PUT /programs/{B list}/list`, (async () => { const r = await fetch(`${API}/api/programs/${B.listProgramId}/list`, { method: 'PUT', headers: { Authorization: `Bearer ${t}` }, body: form }); return { status: r.status, body: await r.text() }; })());
    await refused(`${actor}: PUT /market-prices/{B}`, call('PUT', `/market-prices/${B.priceId}`, { price: 1 }, t));
    await refused(`${actor}: DELETE /market-prices/{B}`, call('DELETE', `/market-prices/${B.priceId}`, { reason: 'x' }, t));
    await refused(`${actor}: GET /guides/{B draft}`, call('GET', `/guides/${B.guideId}`, undefined, t));
    await refused(`${actor}: PUT /guides/{B}`, call('PUT', `/guides/${B.guideId}`, { title: 'hijack', summary: 's', topic: 'crop', language: 'english', overview: 'o', materials: [], steps: [{ title: 'a', details: 'b' }], warning: '', coverUrl: '' }, t));
    await refused(`${actor}: POST /guides/{B}/publish`, call('POST', `/guides/${B.guideId}/publish`, undefined, t));
    await refused(`${actor}: POST /guides/{B}/archive`, call('POST', `/guides/${B.guideId}/archive`, undefined, t));
  });
}

for (const actor of ['adminA', 'staffA', 'farmerA'] as const) {
  test(`${actor} cannot reach B's farm outline`, async () => {
    const s = readState();
    const t = s.tokens[actor];
    // the admin holds the permission in A and is refused as if the farm did not exist; staff and the farmer lack it (403)
    await refused(`${actor}: GET /lgu/farms/{B farm}`, call('GET', `/lgu/farms/${B.farmId}`, undefined, t), 403);
    await refused(`${actor}: POST /lgu/farms/{B farm}/verify`, call('POST', `/lgu/farms/${B.farmId}/verify`, { version: 1 }, t), 403);
    await refused(`${actor}: POST /lgu/farms/{B farm}/reject`, call('POST', `/lgu/farms/${B.farmId}/reject`, { version: 1, reason: 'not yours' }, t), 403);
    await refused(`${actor}: GET /farms/{B farm}`, call('GET', `/farms/${B.farmId}`, undefined, t), 403);
    // assisted marking: A's team cannot mark a farm for B's farmer, nor change or delete anything of B's by id (the farmer role and staff without the permission get 403)
    const ring = [[125.3, 8.3], [125.3009, 8.3], [125.3009, 8.3009], [125.3, 8.3009]];
    await refused(`${actor}: POST /lgu/farms/assist for B's farmer`, call('POST', '/lgu/farms/assist', { farmerId: B.farmerId, name: 'x', ring }, t), 403);
    await refused(`${actor}: PUT /lgu/farms/assist/{B farm}`, call('PUT', `/lgu/farms/assist/${B.farmId}`, { name: 'x', ring }, t), 403);
    await refused(`${actor}: DELETE /lgu/farms/assist/{B farm}`, call('DELETE', `/lgu/farms/assist/${B.farmId}`, undefined, t), 403);
    await refused(`${actor}: GET /lgu/farms/assist/farmers`, call('GET', '/lgu/farms/assist/farmers?q=Far', undefined, t), 403, 200);
    const farmerSearch = await call('GET', '/lgu/farms/assist/farmers?q=Far', undefined, t);
    if (farmerSearch.status === 200) expect(JSON.stringify(farmerSearch.body)).not.toContain(B.farmerId);
    const list = await call('GET', '/lgu/farms', undefined, t);
    if (list.status === 200) expect(JSON.stringify(list.body)).not.toContain(B.farmId);
    const exp = await call('GET', '/lgu/farms/export?format=geojson&status=submitted', undefined, t);
    if (exp.status === 200) expect(JSON.stringify(exp.body)).not.toContain('B farm');
  });
}

test("A's farmer cannot read B's beneficiary list or answer for B's people", async () => {
  const s = readState();
  await refused('farmerA: GET /programs/{B list}/list', call('GET', `/programs/${B.listProgramId}/list`, undefined, s.tokens.farmerA));
  await refused('farmerA: PUT /admin/users/{B}/approve', call('PUT', `/admin/users/${B.pendingId}/approve`, undefined, s.tokens.farmerA), 403);
  // B's own farmer can read it (the control)
  const own = await fetch(`${API}/api/programs/${B.listProgramId}/list`, { headers: { Authorization: `Bearer ${farmerBToken}` } });
  expect(own.status).toBe(200);
});

test("A's audit trail and exports carry nothing of B's", async () => {
  const s = readState();
  const t = s.tokens.adminA;
  const log = (await call('GET', '/audit-logs?limit=100', undefined, t)).body;
  const entries = log.items as { tenantId?: string }[];
  expect(entries.length).toBeGreaterThan(0);
  expect(entries.filter((e) => e.tenantId === s.tenants.B.id), "B's entries in A's audit trail").toEqual([]);
  // the filters cannot be used to reach another municipality
  for (const q of [`tenantId=${s.tenants.B.id}`, `municipality=${encodeURIComponent(s.tenants.B.municipality)}`]) {
    const r = (await call('GET', `/audit-logs?${q}&limit=100`, undefined, t)).body;
    const rows = r.items as { tenantId?: string }[];
    expect(rows.filter((e) => e.tenantId === s.tenants.B.id), `?${q}`).toEqual([]);
  }
  const prices = (await call('GET', '/market-prices?limit=100')).body as { id: string }[]; // public by design: prices are published to everyone
  expect(Array.isArray(prices)).toBe(true);
});

test.describe("in the web app, A's admin opens B's addresses", () => {
  test.use({ storageState: storage('adminA') });

  test("a guide of B's, by its address, is not found and shows nothing of B's", async ({ page }) => {
    const answers: number[] = [];
    page.on('response', (r) => { if (r.url().includes(`/api/guides/${B.guideId}`)) answers.push(r.status()); });
    await page.goto(`/community/guides/${B.guideId}/edit`);
    await page.waitForLoadState('networkidle');
    expect(answers.length, 'the page asked the API').toBeGreaterThan(0);
    expect(answers.every((c) => c === 404), `the API answered ${answers}`).toBe(true);
    expect(await page.content()).not.toContain('B guide');
  });
});

test("a record is still B's, and unchanged, after all of it", async () => {
  const s = readState();
  const adminB = s.tokens.adminB;
  const prog = (await call('GET', `/programs/${B.programId}`)).body;
  expect(prog.status).not.toBe('closed');
  const apps = (await call('GET', `/programs/${B.programId}/applications`, undefined, adminB)).body as { id: string; status: string }[];
  expect(apps.find((a) => a.id === B.applicationId)?.status).toBe('submitted'); // not reviewed
  const staff = (await call('GET', '/tenant/staff', undefined, adminB)).body as { id: string; permissions: string[] }[];
  expect(staff.find((u) => u.id === B.staffId)!.permissions).not.toContain('users.approve');
  const pending = (await call('GET', '/admin/users', undefined, adminB)).body;
  const rows = (Array.isArray(pending) ? pending : pending.users) as { id: string; status: string }[];
  expect(rows.find((u) => u.id === B.pendingId)?.status).toBe('pending');
  const invites = (await call('GET', '/tenant/invites', undefined, adminB)).body as { id: string }[];
  expect(invites.map((u) => u.id)).toContain(B.invitedId);
  const guide = (await call('GET', `/guides/${B.guideId}`, undefined, adminB)).body;
  expect(guide.title).toContain('B guide');
  expect(guide.status).toBe('draft');
  const list = await fetch(`${API}/api/programs/${B.listProgramId}/list`, { headers: { Authorization: `Bearer ${adminB}` } });
  expect(await list.text()).toContain('%PDF-1.4');
  const farmView = await call('GET', `/lgu/farms/${B.farmId}`, undefined, adminB);
  expect(farmView.body).toMatchObject({ status: 'submitted', version: 1 }); // not decided by A's attempts
  const price = ((await call('GET', `/market-prices?cropName=Isocrop`)).body as { id: string; price: number }[]).find((p) => p.id === B.priceId);
  expect(price?.price).toBe(40);
});

test.afterAll(() => {
  console.log('\n' + looks.join('\n'));
});
