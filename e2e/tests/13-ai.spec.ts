import { expect, test } from '../helpers/fixtures';
import { API, call, FAKE_KEY, finishSignIn, PASSWORD } from '../helpers/api';
import { readState, replaceSession, storage } from '../helpers/state';

// The AI assistant against a fake provider (e2e/fake-ai.mjs, started by run-stack.mjs): the connection, who may use it, the
// streamed answer, tenant-scoped lookups, the Platform Admin's switch and the privacy of conversations.

const FAKE = `http://127.0.0.1:${process.env.E2E_AI_PORT ?? 8099}`;
test.describe.configure({ mode: 'serial' });

interface Ev { event: string; data: any; at: number }

/** Sends one chat message and reads the stream with the time each event arrived. */
async function chat(token: string, message: string, conversationId?: string): Promise<{ status: number; events: Ev[]; text: string; body?: any }> {
  const res = await fetch(`${API}/api/ai/chat`, { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }, body: JSON.stringify({ message, conversationId }) });
  if (!res.ok) return { status: res.status, events: [], text: '', body: await res.json().catch(() => null) };
  const events: Ev[] = [];
  const reader = res.body!.getReader();
  const decoder = new TextDecoder();
  let buf = '';
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += decoder.decode(value, { stream: true });
    let cut: number;
    while ((cut = buf.indexOf('\n\n')) >= 0) {
      const block = buf.slice(0, cut);
      buf = buf.slice(cut + 2);
      const event = /^event: (.*)$/m.exec(block)?.[1] ?? '';
      const data = /^data: (.*)$/m.exec(block)?.[1];
      if (event && data) events.push({ event, data: JSON.parse(data), at: Date.now() });
    }
  }
  return { status: res.status, events, text: events.filter((e) => e.event === 'delta').map((e) => e.data.text).join('') };
}

const last = async () => (await (await fetch(`${FAKE}/__last`)).json()) as { system: string; tools: string[]; userText: string };

async function connect(token: string) {
  const saved = await call('PUT', '/tenant/ai/settings', { preset: 'custom', baseUrl: `${FAKE}/v1`, model: 'fake-model', apiKey: FAKE_KEY }, token);
  expect(saved.status).toBe(200);
  const tested = await call('POST', '/tenant/ai/test', undefined, token);
  expect(tested.body).toMatchObject({ ok: true, supportsTools: true });
  expect((await call('PUT', '/tenant/ai/settings', { enabled: true }, token)).status).toBe(200);
}

test('the assistant is not part of the plans until the Platform Admin includes it', async () => {
  const s = readState();
  // municipalities A and B were put on the City plan by the billing tests; a new or seeded plan leaves the assistant out
  const plans = (await call('GET', '/platform/plans', undefined, s.tokens.super)).body as { code: string; disabledFeatures: string[] }[];
  expect(plans.every((p) => p.disabledFeatures.includes('ai_assistant'))).toBe(true);
  const blocked = await call('GET', '/tenant/ai/settings', undefined, s.tokens.adminA);
  expect(blocked.body.available).toBe(false);
  expect(blocked.body.unavailableReason).toMatch(/plan/);
  expect((await call('PUT', '/tenant/ai/settings', { preset: 'custom', baseUrl: `${FAKE}/v1`, model: 'fake-model', apiKey: FAKE_KEY }, s.tokens.adminA)).status).toBe(400);
  // the Platform Admin includes it in the City plan
  expect((await call('PUT', '/platform/plans/city', { aiAssistant: true }, s.tokens.super)).status).toBe(200);
  expect((await call('GET', '/tenant/ai/settings', undefined, s.tokens.adminA)).body.available).toBe(true);
});

test('the connection belongs to the admin; nobody else can see or change it', async () => {
  const s = readState();
  const settings = await call('GET', '/tenant/ai/settings', undefined, s.tokens.adminA);
  expect(settings.status).toBe(200);
  expect(settings.body).toMatchObject({ available: true, connected: false, hasKey: false, dataMode: 'minimal' });
  const presets = settings.body.presets.map((p: { key: string }) => p.key);
  expect(presets).toEqual(['openai', 'anthropic', 'gemini', 'deepseek', 'xai', 'together', 'custom']);

  for (const role of ['staffA', 'viewerA', 'farmerA', 'super'] as const) {
    for (const [method, path] of [['GET', '/tenant/ai/settings'], ['PUT', '/tenant/ai/settings'], ['POST', '/tenant/ai/test'], ['DELETE', '/tenant/ai/settings'], ['GET', '/tenant/ai/usage']] as const) {
      expect((await call(method, path, method === 'PUT' ? { preset: 'custom' } : undefined, s.tokens[role])).status).toBe(403);
    }
  }
  // not connected, not switched on
  expect((await call('GET', '/ai/status', undefined, s.tokens.adminA)).body).toMatchObject({ available: false });
  expect((await chat(s.tokens.adminA, 'hello')).status).toBe(409);
  // staff and members have no assistant
  expect((await chat(s.tokens.staffA, 'hello')).status).toBe(403);
  expect((await chat(s.tokens.farmerA, 'hello')).status).toBe(403);
  // the Platform Admin has their own, not connected yet either
  expect((await call('GET', '/ai/status', undefined, s.tokens.super)).body).toMatchObject({ available: false, eligible: true });
  expect((await chat(s.tokens.super, 'hello')).status).toBe(409);
  // a private-network address is refused when it is not the test provider on this machine: a metadata address never is
  expect((await call('PUT', '/tenant/ai/settings', { preset: 'custom', baseUrl: 'ftp://169.254.169.254/', model: 'm', apiKey: 'sk-abcdefghij' }, s.tokens.adminA)).status).toBe(400);
});

test.describe('Municipal Admin in the browser', () => {
  test.use({ storageState: storage('adminA') });

  test('connects a provider in Settings, tests it and switches it on; the key is never shown again', async ({ page }) => {
    await page.goto('/settings');
    await expect(page.getByRole('heading', { name: 'AI assistant' })).toBeVisible();
    await expect(page.getByText('Not connected', { exact: true })).toBeVisible();
    // until it is connected the corner button is muted and says what is missing
    await page.getByRole('button', { name: 'AgriBot is not ready' }).click();
    await expect(page.getByRole('dialog', { name: 'Why AgriBot is not ready' })).toContainText('has not connected an AI provider yet');
    await page.getByRole('button', { name: 'Close', exact: true }).click();

    await page.getByLabel('Provider', { exact: true }).selectOption('custom');
    await page.getByLabel('Address (https)').fill(`${FAKE}/v1`);
    await page.getByLabel('Model', { exact: true }).fill('fake-model');
    await page.getByLabel('API key').fill('wrong-key-0000000');
    await page.getByRole('button', { name: 'Save and test connection' }).click();
    await expect(page.getByText('the provider refused the API key', { exact: false }).first()).toBeVisible();
    await expect(page.getByText('Test failed', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Switch on' })).toBeDisabled(); // not before a good test

    await page.getByLabel('API key').fill(FAKE_KEY);
    await page.getByRole('button', { name: 'Save and test connection' }).click();
    await expect(page.getByText('The connection works and the model can look things up.').first()).toBeVisible();
    await page.getByRole('button', { name: 'Switch on' }).click();
    await expect(page.getByText('Switched on', { exact: true })).toBeVisible();
    await expect(page.getByText(`key ending ${FAKE_KEY.slice(-4)}`)).toBeVisible();

    // the key is not in the page, in the field, or in what the API returns
    await page.reload();
    await expect(page.getByLabel('API key')).toHaveValue('');
    expect(await page.content()).not.toContain(FAKE_KEY);
    const s = readState();
    const raw = JSON.stringify((await call('GET', '/tenant/ai/settings', undefined, s.tokens.adminA)).body);
    expect(raw).not.toContain(FAKE_KEY);
    expect(raw).toContain('"hasKey":true');
  });

  test('AgriBot opens from the corner button, streams its answer and shows which lookup it used', async ({ page }) => {
    await page.goto('/dashboard');
    await page.getByRole('button', { name: 'Open AgriBot' }).click();
    const drawer = page.getByRole('complementary', { name: 'AgriBot' });
    await expect(drawer).toBeVisible();
    await drawer.getByLabel('Your message').fill('hello there');
    await drawer.getByRole('button', { name: 'Send' }).click();
    await expect(drawer.getByText('Hello from the fake model.')).toBeVisible();

    await drawer.getByLabel('Your message').fill('who is waiting for approval?');
    await drawer.getByRole('button', { name: 'Send' }).click();
    await expect(drawer.getByText('Looked up pending approvals')).toBeVisible();
    await expect(drawer.getByText(/RESULT:/)).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(drawer).toHaveCount(0);
  });

  test('an answer with HTML in it is shown as text: nothing runs, no picture loads, a javascript: link is not a link', async ({ page }) => {
    const loaded: string[] = [];
    page.on('request', (r) => { if (r.url().includes('evil.example')) loaded.push(r.url()); });
    await page.goto('/dashboard');
    await page.getByRole('button', { name: 'Open AgriBot' }).click();
    const drawer = page.getByRole('complementary', { name: 'AgriBot' });
    await drawer.getByLabel('Your message').fill('please send hostile html');
    await drawer.getByRole('button', { name: 'Send' }).click();
    await expect(drawer.getByText('<script>window.__pwned=1</script>', { exact: false })).toBeVisible(); // the markup is the text
    await expect(drawer.getByText('bold words')).toBeVisible();
    expect(await page.evaluate(() => (window as unknown as { __pwned?: number }).__pwned)).toBeUndefined();
    expect(await drawer.locator('script, img[src="x"], img[src*="evil"]').count()).toBe(0);
    expect(await drawer.locator('a[href^="javascript:" i]').count()).toBe(0);
    expect(loaded, 'a request went to the picture in the answer').toEqual([]);
  });
});

test('answers stream as they are written, through the real server', async () => {
  const s = readState();
  const r = await chat(s.tokens.adminA, 'tell me something');
  expect(r.status).toBe(200);
  expect(r.events.map((e) => e.event)).toEqual(['conversation', 'delta', 'delta', 'delta', 'done']);
  expect(r.text).toBe('Hello from the fake model.');
  // the fake writes a chunk every 300 ms: the first reaches us long before the end
  const firstDelta = r.events.find((e) => e.event === 'delta')!.at;
  const done = r.events.find((e) => e.event === 'done')!.at;
  expect(done - firstDelta).toBeGreaterThan(400);
  expect(r.events.at(-1)!.data).toMatchObject({ tokens: 150 });
});

test('lookups return this municipality\'s own figures, never another\'s, and no member details', async () => {
  const s = readState();
  await connect(s.tokens.adminB);
  const register = async (label: string, barangayCode: string, n: number) => {
    for (let i = 0; i < n; i++) {
      const res = await call('POST', '/auth/register', {
        email: `ai.${label}${i}.${s.run}@e2e.test`, password: 'Sunrise-Harvest-2026', role: 'farmer', firstName: `Secretname${label}${i}`, lastName: 'Zzyzx',
        locationCode: barangayCode,
      });
      expect(res.status).toBe(201);
    }
  };
  await register('a', s.tenants.A.barangayCode, 2);
  await register('b', s.tenants.B.barangayCode, 3);

  const a = await chat(s.tokens.adminA, 'who is waiting for approval?');
  const b = await chat(s.tokens.adminB, 'who is waiting for approval?');
  expect(a.text).toContain('"pending":2');
  expect(b.text).toContain('"pending":3');
  for (const text of [a.text, b.text]) {
    expect(text).not.toMatch(/Secretname|Zzyzx|@e2e\.test|0917555/);
  }
  expect(a.events.some((e) => e.event === 'tool' && e.data.label === 'Looked up pending approvals')).toBe(true);

  // what the model was given: this municipality, the rules, the lookup tools; no member details
  await chat(s.tokens.adminA, 'hello');
  const given = await last();
  expect(given.system).toContain(s.tenants.A.name);
  expect(given.system).not.toMatch(/Secretname|Zzyzx|@e2e\.test/);
  expect(given.tools).toEqual(['my_access', 'team_overview', 'pending_approvals', 'programs', 'prices', 'price_history', 'audit_search', 'billing_summary', 'open_page', 'prepare_program', 'prepare_invite', 'start_guide', 'propose_price', 'propose_program_draft']);
});

test('staff use it only when the admin allows it, and only with the lookups their permissions allow', async () => {
  const s = readState();
  expect((await chat(s.tokens.viewerA, 'hello')).status).toBe(403);
  expect((await call('GET', '/ai/status', undefined, s.tokens.viewerA)).body).toMatchObject({ available: false });

  const staff = (await call('GET', '/tenant/staff', undefined, s.tokens.adminA)).body as { id: string; email: string }[];
  const viewer = staff.find((u) => u.email.toLowerCase() === s.emails.viewerA.toLowerCase())!;
  const granted = await call('PUT', `/tenant/staff/${viewer.id}`, { permissions: ['audit.view', 'ai.use'] }, s.tokens.adminA);
  expect(granted.status).toBe(200);

  // A change of permissions ends the person's sessions, and ai.use makes two-step sign-in mandatory: sign in again, through the real
  // flow, and keep the new session as this account's prepared one for the specs that follow.
  expect((await call('GET', '/ai/status', undefined, s.tokens.viewerA)).status).toBe(401);
  const again = await finishSignIn(await call('POST', '/auth/login', { email: s.emails.viewerA, password: PASSWORD }));
  replaceSession('viewerA', again.token, again.secret);
  s.tokens.viewerA = again.token;

  expect((await call('GET', '/ai/status', undefined, s.tokens.viewerA)).body).toMatchObject({ available: true });
  const r = await chat(s.tokens.viewerA, 'hello');
  expect(r.status).toBe(200);
  expect((await last()).tools).toEqual(['my_access', 'prices', 'price_history', 'audit_search', 'open_page', 'start_guide']);
  // a request for something this person may not see is answered without it
  const team = await chat(s.tokens.viewerA, 'tell me about the team');
  expect(team.text).toContain('I cannot look that up');
  // a staff member still cannot touch the connection
  expect((await call('GET', '/tenant/ai/settings', undefined, s.tokens.viewerA)).status).toBe(403);
});

test.describe('staff the admin allowed, in the browser', () => {
  test.use({ storageState: storage('viewerA') });

  test('see AgriBot in the corner and can ask it', async ({ page }) => {
    await page.goto('/dashboard');
    await page.getByRole('button', { name: 'Open AgriBot' }).click();
    const drawer = page.getByRole('complementary', { name: 'AgriBot' });
    await drawer.getByLabel('Your message').fill('hello there');
    await drawer.getByRole('button', { name: 'Send' }).click();
    await expect(drawer.getByText('Hello from the fake model.')).toBeVisible();
  });
});

test('AgriBot shows buttons that only open pages and drafts, and saves nothing', async () => {
  const s = readState();
  const programsBefore = ((await call('GET', '/programs')).body as unknown[]).length;

  const page = await chat(s.tokens.adminA, 'take me to manage_programs');
  expect(page.events.filter((e) => e.event === 'action').map((e) => e.data)).toEqual([{ type: 'open_page', label: 'Open Manage Programs', page: 'manage_programs' }]);

  // staff without the permission are not offered the page or the draft
  const viewer = await chat(s.tokens.viewerA, 'take me to manage_programs');
  expect(viewer.events.some((e) => e.event === 'action')).toBe(false);
  expect(viewer.text).toContain('not available');
  expect((await chat(s.tokens.viewerA, 'draft a program')).events.some((e) => e.event === 'action')).toBe(false);
  // an address or a made-up page never becomes a button
  const odd = await chat(s.tokens.adminA, 'take me to platform_tenants');
  expect(odd.events.some((e) => e.event === 'action')).toBe(false);

  const draft = await chat(s.tokens.adminA, 'please draft a program');
  const action = draft.events.find((e) => e.event === 'action')!.data;
  expect(action).toMatchObject({ type: 'prepare_program', label: 'Open the program form with this draft', draft: { title: 'Rice Seed Support', type: 'application', eligibility: ['Registered farmer', 'Less than 3 hectares'] } });
  expect(draft.text).toContain('Nothing was saved');

  // the buttons are kept with the conversation
  const convId = draft.events.find((e) => e.event === 'conversation')!.data.id as string;
  const msgs = (await call('GET', `/ai/conversations/${convId}`, undefined, s.tokens.adminA)).body as { role: string; actions?: unknown[] }[];
  expect(msgs.find((m) => m.role === 'assistant')?.actions).toHaveLength(1);
  // and nothing was created
  expect(((await call('GET', '/programs')).body as unknown[]).length).toBe(programsBefore);
});

test('AgriBot prepares ONE invitation at a time, sends nothing, and keeps no invitee details', async () => {
  const s = readState();
  const invitesBefore = ((await call('GET', '/tenant/invites', undefined, s.tokens.adminA)).body as unknown[]).length;

  const one = await chat(s.tokens.adminA, 'please invite anna');
  const action = one.events.find((e) => e.event === 'action')!.data;
  expect(action).toMatchObject({ type: 'prepare_invite', label: 'Open the invite form for this person', invite: { email: 'anna.cruz@example.test', firstName: 'Anna', lastName: 'Cruz', role: 'farmer', barangay: 'Poblacion' } });
  expect(one.text).toContain('Nothing was sent');

  // two at once: only the first is prepared; the model is told to go one at a time
  const two = await chat(s.tokens.adminA, 'please invite two people');
  expect(two.events.filter((e) => e.event === 'action')).toHaveLength(1);
  expect(two.text).toContain('one form at a time');

  // staff who may not invite people are not offered it
  expect((await chat(s.tokens.viewerA, 'please invite anna')).events.some((e) => e.event === 'action')).toBe(false);

  // nothing was sent, and the invitee's details are not kept with the conversation
  expect(((await call('GET', '/tenant/invites', undefined, s.tokens.adminA)).body as unknown[]).length).toBe(invitesBefore);
  const convId = one.events.find((e) => e.event === 'conversation')!.data.id as string;
  const msgs = (await call('GET', `/ai/conversations/${convId}`, undefined, s.tokens.adminA)).body as { role: string; actions?: { type: string; invite?: unknown }[] }[];
  const stored = msgs.find((m) => m.role === 'assistant')!.actions!;
  expect(stored).toHaveLength(1);
  expect(stored[0].type).toBe('prepare_invite');
  expect(stored[0].invite).toBeUndefined();
  expect(JSON.stringify(msgs)).not.toContain('anna.cruz');
});

test('conversations are private to the person who had them', async () => {
  const s = readState();
  const mine = await chat(s.tokens.adminA, 'a private question');
  const id = mine.events.find((e) => e.event === 'conversation')!.data.id as string;
  expect((await call('GET', `/ai/conversations/${id}`, undefined, s.tokens.adminA)).status).toBe(200);
  for (const role of ['viewerA', 'adminB'] as const) {
    expect((await call('GET', `/ai/conversations/${id}`, undefined, s.tokens[role])).status).toBe(404);
    expect((await call('DELETE', `/ai/conversations/${id}`, undefined, s.tokens[role])).status).toBe(404);
    expect((await chat(s.tokens[role], 'peek', id)).status).toBe(404);
  }
  // the Platform Admin has their own assistant but cannot read a municipality's conversations
  expect((await call('GET', `/ai/conversations/${id}`, undefined, s.tokens.super)).status).toBe(404);
  const list = (await call('GET', '/ai/conversations', undefined, s.tokens.viewerA)).body as { id: string }[];
  expect(list.map((c) => c.id)).not.toContain(id);
  expect((await call('DELETE', `/ai/conversations/${id}`, undefined, s.tokens.adminA)).status).toBe(204);
  expect((await call('GET', `/ai/conversations/${id}`, undefined, s.tokens.adminA)).status).toBe(404);
});

test('the Platform Admin can switch the assistant off for one municipality', async () => {
  const s = readState();
  for (const role of ['adminA', 'staffA', 'viewerA'] as const) {
    expect((await call('PUT', `/platform/tenants/${s.tenants.A.id}/ai`, { disabled: true }, s.tokens[role])).status).toBe(403);
  }
  const off = await call('PUT', `/platform/tenants/${s.tenants.A.id}/ai`, { disabled: true }, s.tokens.super);
  expect(off.body).toMatchObject({ disabledByPlatform: true, connected: true });
  expect(JSON.stringify(off.body)).not.toMatch(/key|apiKey/i);
  expect((await chat(s.tokens.adminA, 'hello')).status).toBe(409);
  expect((await chat(s.tokens.viewerA, 'hello')).status).toBe(409);
  expect((await call('GET', '/ai/status', undefined, s.tokens.adminA)).body).toMatchObject({ available: false });
  // municipality B is not affected
  expect((await chat(s.tokens.adminB, 'hello')).status).toBe(200);
  // the admin saving or removing settings cannot undo it
  expect((await call('PUT', '/tenant/ai/settings', { dailyTokenCap: 50000 }, s.tokens.adminA)).status).toBe(400);
  expect((await call('PUT', `/platform/tenants/${s.tenants.A.id}/ai`, { disabled: false }, s.tokens.super)).body).toMatchObject({ disabledByPlatform: false });
  expect((await chat(s.tokens.adminA, 'hello')).status).toBe(200);
});

test('farmers, buyers and suppliers use a smaller assistant, only for roles the admin allowed, after accepting a notice', async () => {
  const s = readState();
  // before the admin allows anyone
  expect((await call('GET', '/ai/status', undefined, s.tokens.farmerA)).body).toMatchObject({ available: false });
  expect((await chat(s.tokens.farmerA, 'hello')).status).toBe(403);
  // only the admin chooses; roles must be member roles; the limit has bounds
  expect((await call('PUT', '/tenant/ai/settings', { memberRoles: ['farmer'] }, s.tokens.staffA)).status).toBe(403);
  expect((await call('PUT', '/tenant/ai/settings', { memberRoles: ['tenant_admin'] }, s.tokens.adminA)).status).toBe(400);
  expect((await call('PUT', '/tenant/ai/settings', { memberDailyTokenCap: 10 }, s.tokens.adminA)).status).toBe(400);
  const saved = await call('PUT', '/tenant/ai/settings', { memberRoles: ['farmer'], memberDailyTokenCap: 5000 }, s.tokens.adminA);
  expect(saved.body).toMatchObject({ memberRoles: ['farmer'], enabled: true });

  const status = (await call('GET', '/ai/status', undefined, s.tokens.farmerA)).body;
  expect(status).toMatchObject({ available: true, member: true, needsConsent: true });
  expect(status.notice).toMatch(/Do not type personal details/);
  expect((await chat(s.tokens.farmerA, 'hello')).status).toBe(428); // the notice first
  expect((await call('POST', '/ai/consent', undefined, s.tokens.adminA)).status).toBe(403); // not for staff
  expect((await call('POST', '/ai/consent', undefined, s.tokens.farmerA)).status).toBe(204);

  const answer = await chat(s.tokens.farmerA, 'what programs are open now?');
  expect(answer.status).toBe(200);
  expect(answer.events.some((e) => e.event === 'tool' && e.data.label === 'Looked up open programs')).toBe(true);
  expect(answer.text).toContain('openPrograms');
  const given = await last();
  expect(given.tools).toEqual(['open_programs', 'prices', 'price_history', 'open_page', 'start_guide']); // no governance tools, and no form drafts
  expect(given.system).toContain('My Crop Listings');
  expect(given.system).not.toMatch(/Account Approvals|audit trail|Billing & Plan/);
  // a forged question for a staff lookup gets nothing
  expect((await chat(s.tokens.farmerA, 'who is waiting for approval?')).text).toContain('I cannot look that up');
  // buttons: a farmer is offered their own pages only
  const own = await chat(s.tokens.farmerA, 'take me to programs');
  expect(own.events.filter((e) => e.event === 'action').map((e) => e.data)).toEqual([{ type: 'open_page', label: 'Open government programs', page: 'programs' }]);
  const staffPage = await chat(s.tokens.farmerA, 'take me to manage_programs');
  expect(staffPage.events.some((e) => e.event === 'action')).toBe(false);
  expect(staffPage.text).toContain('not available');
  expect((await chat(s.tokens.farmerA, 'draft a program')).text).toContain('I cannot look that up'); // members get no form drafts

  // a role the admin did not allow, and staff-only routes
  expect((await call('GET', '/ai/status', undefined, s.tokens.adminB)).status).toBe(200);
  expect((await call('GET', '/tenant/ai/settings', undefined, s.tokens.farmerA)).status).toBe(403);
  // the admin cannot read the farmer's conversation; the farmer can delete theirs by withdrawing
  const conv = (await call('GET', '/ai/conversations', undefined, s.tokens.farmerA)).body as { id: string }[];
  expect(conv.length).toBeGreaterThan(0);
  expect((await call('GET', `/ai/conversations/${conv[0].id}`, undefined, s.tokens.adminA)).status).toBe(404);
  const usage = (await call('GET', '/tenant/ai/usage', undefined, s.tokens.adminA)).body.users as { name: string }[];
  expect(usage.map((u) => u.name)).toContain('Farmers');
  expect(JSON.stringify(usage)).not.toMatch(/farmerA|@e2e\.test/i);
  expect((await call('DELETE', '/ai/consent', undefined, s.tokens.farmerA)).status).toBe(204);
  expect(((await call('GET', '/ai/conversations', undefined, s.tokens.farmerA)).body as unknown[]).length).toBe(0);
  expect((await call('GET', '/ai/status', undefined, s.tokens.farmerA)).body).toMatchObject({ needsConsent: true });
});

test.describe('Municipal Admin using AgriBot buttons', () => {
  test.use({ storageState: storage('adminA') });

  test('a page button opens the page, and a draft opens the program form filled in but unsaved', async ({ page }) => {
    const s = readState();
    const programsBefore = ((await call('GET', '/programs')).body as unknown[]).length;
    await page.goto('/dashboard');
    await page.getByRole('button', { name: 'Open AgriBot' }).click();
    const drawer = page.getByRole('complementary', { name: 'AgriBot' });

    await drawer.getByLabel('Your message').fill('take me to manage_programs');
    await drawer.getByRole('button', { name: 'Send' }).click();
    await drawer.getByRole('button', { name: 'Open Manage Programs' }).click();
    await expect(page).toHaveURL(/\/programs\/manage/);

    await drawer.getByLabel('Your message').fill('please draft a program');
    await drawer.getByRole('button', { name: 'Send' }).click();
    await drawer.getByRole('button', { name: 'Open the program form with this draft' }).click();
    await expect(page.getByText('AgriBot filled this in as a draft')).toBeVisible();
    await expect(page.getByPlaceholder('e.g. Free Certified Rice Seeds 2026')).toHaveValue('Rice Seed Support');
    await expect(page.getByText('Free certified seeds for small farmers.', { exact: false }).first()).toBeVisible();
    // nothing is saved until the person presses Create
    expect(((await call('GET', '/programs')).body as unknown[]).length).toBe(programsBefore);
    void s;
  });
});

test.describe('Municipal Admin and the invitation form', () => {
  test.use({ storageState: storage('adminA') });

  test('the button opens Team & Invites with one person filled in, unsent', async ({ page }) => {
    const s = readState();
    const invitesBefore = ((await call('GET', '/tenant/invites', undefined, s.tokens.adminA)).body as unknown[]).length;
    await page.goto('/dashboard');
    await page.getByRole('button', { name: 'Open AgriBot' }).click();
    const drawer = page.getByRole('complementary', { name: 'AgriBot' });
    await drawer.getByLabel('Your message').fill('please invite anna');
    await drawer.getByRole('button', { name: 'Send' }).click();
    await drawer.getByRole('button', { name: 'Open the invite form for this person' }).click();
    await expect(page).toHaveURL(/\/team/);
    await expect(page.getByText('AgriBot filled this in for one person')).toBeVisible();
    await expect(page.getByLabel('First name')).toHaveValue('Anna');
    await expect(page.getByLabel('Last name')).toHaveValue('Cruz');
    await expect(page.getByLabel('Email')).toHaveValue('anna.cruz@example.test');
    await expect(page.getByLabel('Barangay (optional)')).toHaveValue('Poblacion');
    expect(((await call('GET', '/tenant/invites', undefined, s.tokens.adminA)).body as unknown[]).length).toBe(invitesBefore); // not sent
    // a reopened conversation keeps the button but not the details
    await drawer.getByRole('button', { name: 'History' }).click();
    await drawer.getByRole('button', { name: /please invite anna/ }).first().click();
    await expect(drawer.getByRole('button', { name: 'Invitation form (no longer available)' }).first()).toBeDisabled();
  });
});

test.describe('Municipal Admin and a step-by-step guide', () => {
  test.use({ storageState: storage('adminA') });

  test('AgriBot highlights the real items one step at a time and sends nothing', async ({ page }) => {
    const s = readState();
    const invitesBefore = ((await call('GET', '/tenant/invites', undefined, s.tokens.adminA)).body as unknown[]).length;
    await page.goto('/dashboard');
    await page.getByRole('button', { name: 'Open AgriBot' }).click();
    const drawer = page.getByRole('complementary', { name: 'AgriBot' });
    await drawer.getByLabel('Your message').fill('guide me to invite someone');
    await drawer.getByRole('button', { name: 'Send' }).click();
    await drawer.getByRole('button', { name: /Start the guide/ }).click();

    const guide = page.getByRole('dialog', { name: /Guide: / });
    await expect(guide.getByText('Step 1 of 5', { exact: false })).toBeVisible();
    await page.locator('[data-guide="nav:/team"]').click(); // clicking the highlighted item moves on by itself
    await expect(page).toHaveURL(/\/team/);
    await expect(guide.getByText('Step 2 of 5', { exact: false })).toBeVisible();
    await guide.getByRole('button', { name: 'Next' }).click();
    await guide.getByRole('button', { name: 'Next' }).click();
    await guide.getByRole('button', { name: 'Next' }).click();
    await expect(guide.getByText('Step 5 of 5', { exact: false })).toBeVisible();
    await expect(guide.getByText('AgriBot never sends it for you', { exact: false })).toBeVisible();
    await guide.getByRole('button', { name: 'Done' }).click();
    await expect(guide).toHaveCount(0);
    expect(((await call('GET', '/tenant/invites', undefined, s.tokens.adminA)).body as unknown[]).length).toBe(invitesBefore);
  });

  test('the Guides list shows only what this person can do, and Escape closes a guide', async ({ page }) => {
    await page.goto('/dashboard');
    await page.getByRole('button', { name: 'Open AgriBot' }).click();
    const drawer = page.getByRole('complementary', { name: 'AgriBot' });
    await drawer.getByRole('button', { name: 'Guides', exact: true }).click();
    await expect(drawer.getByRole('button', { name: 'Invite a farmer, buyer or supplier' })).toBeVisible();
    await expect(drawer.getByRole('button', { name: 'Apply for a government program' })).toHaveCount(0);
    await drawer.getByRole('button', { name: 'Read the audit trail' }).click();
    const guide = page.getByRole('dialog', { name: /Guide: / });
    await expect(guide).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(guide).toHaveCount(0);
  });
});

test.describe('a farmer in the browser', () => {
  test.use({ storageState: storage('farmerA') });

  test('opens the assistant, accepts the notice, asks about open programs and can withdraw', async ({ page }) => {
    await page.goto('/dashboard');
    await page.getByRole('button', { name: 'Open AgriBot' }).click();
    const drawer = page.getByRole('complementary', { name: 'AgriBot' });
    await expect(drawer.getByText('AgriBot', { exact: true })).toBeVisible();
    await expect(drawer.getByText('Before you start')).toBeVisible();
    await expect(drawer.getByLabel('Your message')).toHaveCount(0); // nothing can be asked before accepting
    await drawer.getByRole('button', { name: 'I understand, continue' }).click();
    await drawer.getByRole('button', { name: 'What programs are open now?' }).click();
    await expect(drawer.getByText('Looked up open programs')).toBeVisible();
    await drawer.getByRole('button', { name: 'Delete my conversations and withdraw my consent' }).click();
    await drawer.getByRole('button', { name: 'Yes, delete' }).click();
    await expect(drawer).toHaveCount(0);
  });
});

test.describe('Platform Admin in the browser', () => {
  test.use({ storageState: storage('super') });

  test('sees the assistant of a municipality without any key or conversation', async ({ page }) => {
    const s = readState();
    await page.goto('/platform/tenants');
    await page.getByRole('row', { name: new RegExp(s.tenants.A.name) }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByText(/In use: openai_compat, model fake-model/)).toBeVisible();
    await expect(dialog.getByRole('button', { name: 'Switch the assistant off for this municipality' })).toBeVisible();
    expect(await dialog.textContent()).not.toContain(FAKE_KEY);
  });
});

test.describe('Platform Admin and their own AgriBot', () => {
  test.use({ storageState: storage('super') });

  test('connects their own provider in Settings and asks about the municipalities', async ({ page }) => {
    const s = readState();
    // the platform connection is the Platform Admin's alone
    for (const path of ['/platform/ai/settings', '/platform/ai/usage']) expect((await call('GET', path, undefined, s.tokens.adminA)).status).toBe(403);
    expect((await call('GET', '/tenant/ai/settings', undefined, s.tokens.super)).status).toBe(403);

    await page.goto('/settings');
    await expect(page.getByRole('heading', { name: 'AgriBot (AI assistant)' })).toBeVisible();
    await expect(page.getByText('Farmers, buyers and suppliers')).toHaveCount(0); // members belong to a municipality
    await page.getByRole('button', { name: 'AgriBot is not ready' }).click();
    await expect(page.getByRole('dialog', { name: 'Why AgriBot is not ready' })).toContainText('You have not connected an AI provider yet');
    await page.getByRole('button', { name: 'Close', exact: true }).click();

    await page.getByLabel('Provider', { exact: true }).selectOption('custom');
    await page.getByLabel('Address (https)').fill(`${FAKE}/v1`);
    await page.getByLabel('Model', { exact: true }).fill('fake-model');
    await page.getByLabel('API key').fill(FAKE_KEY);
    await page.getByRole('button', { name: 'Save and test connection' }).click();
    await expect(page.getByText('The connection works and the model can look things up.').first()).toBeVisible();
    await page.getByRole('button', { name: 'Switch on' }).click();
    await expect(page.getByText('Switched on', { exact: true })).toBeVisible();
    expect(JSON.stringify((await call('GET', '/platform/ai/settings', undefined, s.tokens.super)).body)).not.toContain(FAKE_KEY);

    await page.getByRole('button', { name: 'Open AgriBot' }).click();
    const drawer = page.getByRole('complementary', { name: 'AgriBot' });
    await drawer.getByLabel('Your message').fill('which municipalities do we have?');
    await drawer.getByRole('button', { name: 'Send' }).click();
    await expect(drawer.getByText('Looked up the municipalities')).toBeVisible();
    await expect(drawer.getByText(new RegExp(s.tenants.A.name))).toBeVisible();
    expect((await last()).tools).toEqual(['platform_overview', 'platform_tenants', 'open_page', 'start_guide']);
    expect((await last()).system).toContain('Platform Admin');
    // a person's email never reaches the model
    expect(await drawer.textContent()).not.toMatch(/@e2e\.test/);
  });
});

test.describe('staff without the permission', () => {
  test.use({ storageState: storage('staffA') });

  test('see no assistant and no AI settings', async ({ page }) => {
    await page.goto('/dashboard');
    await expect(page.getByRole('button', { name: 'Open AgriBot' })).toHaveCount(0);
    await page.goto('/settings');
    await expect(page.getByRole('heading', { name: 'AI assistant' })).toHaveCount(0);
  });
});

