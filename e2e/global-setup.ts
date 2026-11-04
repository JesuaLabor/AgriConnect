import { mkdirSync, writeFileSync } from 'node:fs';
import { acceptInviteLink, ADMIN_PASSWORD, API, call, finishSignIn, place } from './helpers/api';
import type { Role, State } from './helpers/api';
import { AUTH_DIR, statePath } from './helpers/state';

// Creates two municipalities with an admin and staff each, plus a farmer, through the API, and saves a signed-in
// browser state per role. Sign-in goes through the API once per role (the auth routes are rate limited), so only the
// login tests use the login form.

// Accounts that must use two-step sign-in are enrolled through the real API (no bypass); their authenticator secrets are kept in the state.
const secrets: Partial<Record<Role, string>> = {};
async function acceptInvite(inviteLink: string, role?: Role): Promise<string> {
  const { token, secret } = await acceptInviteLink(inviteLink);
  if (role && secret) secrets[role] = secret;
  return token;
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
  const signedIn = await finishSignIn(login); // the seeded admin has not set up two-step sign-in yet: enrol it
  if (signedIn.secret) secrets.super = signedIn.secret;
  // ...and its password came from the environment, so it may do nothing but choose its own (the server refuses everything else).
  const blocked = await call('GET', '/platform/tenants', undefined, signedIn.token);
  if (blocked.status !== 403 || blocked.body?.error !== 'password_change_required') throw new Error(`the seeded admin was not asked to change its password: ${blocked.status} ${JSON.stringify(blocked.body)}`);
  const changed = await call('PUT', '/users/me/password', { currentPassword: process.env.E2E_ADMIN_PASSWORD ?? 'E2e-Admin-Pass-1', newPassword: ADMIN_PASSWORD }, signedIn.token);
  if (changed.status !== 200 || !changed.body.session?.token) throw new Error(`changing the admin password failed: ${changed.status} ${JSON.stringify(changed.body)}`);
  // ...and then it must accept the privacy notice, like everyone who has not yet.
  const gated = await call('GET', '/platform/tenants', undefined, changed.body.session.token);
  if (gated.status !== 403 || gated.body?.error !== 'privacy_consent_required') throw new Error(`the seeded admin was not asked to accept the privacy notice: ${gated.status} ${JSON.stringify(gated.body)}`);
  if ((await call('POST', '/privacy/accept', undefined, changed.body.session.token)).status !== 200) throw new Error('accepting the privacy notice failed');
  const tokens: Partial<Record<Role, string>> = { super: changed.body.session.token as string };
  const emails: Partial<Record<Role, string>> = { super: process.env.E2E_ADMIN_EMAIL ?? 'e2e-admin@agriconnect.local' };

  const tenant = async (label: 'A' | 'B', municipality: string, adminRole: Role) => {
    const adminEmail = email(`admin${label}`);
    const where = await place(municipality); // a real city of the official list: places are chosen by PSGC code
    const created = await call('POST', '/platform/tenants', {
      name: `${municipality} LGU`, type: 'city', locationCode: where.code, seatLimit: 10, status: 'active',
      admin: { email: adminEmail, firstName: `Admin${label}`, lastName: 'E2E' },
    }, tokens.super);
    if (created.status !== 201) throw new Error(`create tenant ${label}: ${created.status} ${JSON.stringify(created.body)}`);
    tokens[adminRole] = await acceptInvite(created.body.admin.inviteLink, adminRole);
    emails[adminRole] = adminEmail;
    return { id: created.body.tenant.id as string, name: created.body.tenant.name as string, municipality: created.body.tenant.municipality as string, code: where.code, barangayCode: where.barangayCode };
  };
  const staff = async (adminRole: Role, role: Role, preset: string) => {
    const e = email(role);
    const made = await call('POST', '/tenant/staff', { email: e, firstName: role, lastName: 'E2E', preset }, tokens[adminRole]);
    if (made.status !== 201 && made.status !== 200) throw new Error(`create staff ${role}: ${made.status} ${JSON.stringify(made.body)}`);
    tokens[role] = await acceptInvite(made.body.inviteLink, role);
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
  const supplierInvite = await call('POST', '/tenant/invites', { email: email('supplierA'), firstName: 'Supplier', lastName: 'E2E', role: 'supplier' }, tokens.adminA);
  if (supplierInvite.status !== 201 && supplierInvite.status !== 200) throw new Error(`invite supplier: ${supplierInvite.status} ${JSON.stringify(supplierInvite.body)}`);
  tokens.supplierA = await acceptInvite(supplierInvite.body.inviteLink);
  emails.supplierA = email('supplierA');

  // The apps keep no token in browser storage, so a role's storage file is empty: it only names the role. The browser gets its session
  // from the access token in the shared state (see helpers/fixtures.ts), which stubs the refresh call of the test browser.
  for (const role of Object.keys(tokens)) {
    writeFileSync(statePath(role), JSON.stringify({ cookies: [], origins: [] }));
  }
  const state: State = { run, tokens: tokens as State['tokens'], emails: emails as State['emails'], secrets, tenants: { A, B } };
  writeFileSync(statePath('state'), JSON.stringify(state));
}
