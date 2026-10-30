import { mkdirSync, writeFileSync } from 'node:fs';
import { API, call, MOBILE, PASSWORD, place, WEB } from './helpers/api';
import type { Role, State } from './helpers/api';
import { AUTH_DIR, statePath } from './helpers/state';

// Creates two municipalities with an admin and staff each, plus a farmer, through the API, and saves a signed-in
// browser state per role. Sign-in goes through the API once per role (the auth routes are rate limited), so only the
// login tests use the login form.

async function acceptInvite(inviteLink: string): Promise<string> {
  const token = new URL(inviteLink).searchParams.get('token')!;
  const res = await call('POST', '/auth/accept-invite', { token, password: PASSWORD });
  if (res.status !== 200) throw new Error(`accept invite failed: ${res.status} ${JSON.stringify(res.body)}`);
  return res.body.token as string;
}

export default async function globalSetup() {
  mkdirSync(AUTH_DIR, { recursive: true });
  const health = await fetch(`${API}/api/health`).catch(() => null);
  if (!health?.ok) throw new Error(`The API is not running at ${API}. Start the stack with "npm test" in e2e/.`);

  const run = Date.now().toString(36);
  const email = (name: string) => `${name}.${run}@e2e.test`;
  const login = await call('POST', '/auth/login', {
    email: process.env.E2E_ADMIN_EMAIL ?? 'e2e-admin@agriconnect.local',
    password: process.env.E2E_ADMIN_PASSWORD ?? 'E2e-Admin-Pass-1',
  });
  if (login.status !== 200) throw new Error(`Platform Admin sign-in failed (${login.status}). Is SEED_ADMIN_EMAIL/SEED_ADMIN_PASSWORD set on the API?`);
  const tokens: Partial<Record<Role, string>> = { super: login.body.token };
  const emails: Partial<Record<Role, string>> = { super: process.env.E2E_ADMIN_EMAIL ?? 'e2e-admin@agriconnect.local' };

  const tenant = async (label: 'A' | 'B', municipality: string, adminRole: Role) => {
    const adminEmail = email(`admin${label}`);
    const where = await place(municipality); // a real city of the official list: places are chosen by PSGC code
    const created = await call('POST', '/platform/tenants', {
      name: `${municipality} LGU`, type: 'city', locationCode: where.code, seatLimit: 10, status: 'active',
      admin: { email: adminEmail, firstName: `Admin${label}`, lastName: 'E2E' },
    }, tokens.super);
    if (created.status !== 201) throw new Error(`create tenant ${label}: ${created.status} ${JSON.stringify(created.body)}`);
    tokens[adminRole] = await acceptInvite(created.body.admin.inviteLink);
    emails[adminRole] = adminEmail;
    return { id: created.body.tenant.id as string, name: created.body.tenant.name as string, municipality: created.body.tenant.municipality as string, code: where.code, barangayCode: where.barangayCode };
  };
  const staff = async (adminRole: Role, role: Role, preset: string) => {
    const e = email(role);
    const made = await call('POST', '/tenant/staff', { email: e, firstName: role, lastName: 'E2E', preset }, tokens[adminRole]);
    if (made.status !== 201 && made.status !== 200) throw new Error(`create staff ${role}: ${made.status} ${JSON.stringify(made.body)}`);
    tokens[role] = await acceptInvite(made.body.inviteLink);
    emails[role] = e;
  };

  const A = await tenant('A', 'City of Valencia', 'adminA');
  const B = await tenant('B', 'City of Malaybalay', 'adminB');
  await staff('adminA', 'staffA', 'price_encoder');
  await staff('adminA', 'viewerA', 'viewer');
  await staff('adminB', 'staffB', 'price_encoder');
  const farmerInvite = await call('POST', '/tenant/invites', { email: email('farmerA'), firstName: 'Farmer', lastName: 'E2E', role: 'farmer' }, tokens.adminA);
  if (farmerInvite.status !== 201 && farmerInvite.status !== 200) throw new Error(`invite farmer: ${farmerInvite.status} ${JSON.stringify(farmerInvite.body)}`);
  tokens.farmerA = await acceptInvite(farmerInvite.body.inviteLink);
  emails.farmerA = email('farmerA');

  // The same token signs a person in to the web app and to the mobile PWA (both keep it under the same key).
  const origins = [WEB, MOBILE].map((u) => new URL(u).origin);
  for (const [role, token] of Object.entries(tokens)) {
    writeFileSync(statePath(role), JSON.stringify({
      cookies: [],
      origins: origins.map((origin) => ({ origin, localStorage: [{ name: 'agriconnect_token', value: token }] })),
    }));
  }
  const state: State = { run, tokens: tokens as State['tokens'], emails: emails as State['emails'], tenants: { A, B } };
  writeFileSync(statePath('state'), JSON.stringify(state));
}
