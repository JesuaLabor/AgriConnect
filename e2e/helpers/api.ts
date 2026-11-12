import { createHash, createHmac } from 'node:crypto';
import { authenticator } from 'otplib';

export const API = process.env.E2E_API_URL ?? 'http://localhost:8091';
/** One API copy even when E2E_COPIES=2 puts a round-robin proxy on API: for specs about per-copy state (metrics, the per-copy stream limit). */
export const ONE_COPY = (process.env.E2E_COPY_URLS ?? '').split(',').filter(Boolean)[0] ?? API;
export const WEB = process.env.E2E_WEB_URL ?? 'http://localhost:4181';
export const MOBILE = process.env.E2E_MOBILE_URL ?? 'http://localhost:4182';
export const PASSWORD = 'Sunrise-Harvest-2026';
/** The Platform Admin's own password: the seeded one (from the environment) must be replaced at first sign-in. */
export const ADMIN_PASSWORD = 'Orchid-Sunrise-4471';

export interface Reply<T = any> {
  status: number;
  body: T;
}

function consenting(path: string, body: unknown): unknown {
  if ((path === '/auth/register' || path === '/auth/accept-invite') && body && typeof body === 'object' && !('acceptPrivacy' in body)) return { ...body, acceptPrivacy: true };
  return body;
}

/** Headers the scheduler sends to /internal/jobs/run: a timestamp and an HMAC over it, the method, the path and the body (see handler/jobs_handler.go). */
export function jobsHeaders(secret: string, at = Date.now()): Record<string, string> {
  const ts = String(Math.floor(at / 1000));
  const body = createHash('sha256').update('').digest('hex');
  const sig = createHmac('sha256', secret).update(`v1\n${ts}\nPOST\n/api/internal/jobs/run\n${body}`).digest('hex');
  return { 'X-Jobs-Timestamp': ts, 'X-Jobs-Signature': sig };
}

export async function call<T = any>(method: string, path: string, body?: unknown, token?: string): Promise<Reply<T>> {
  // Invitations are limited to 30 a minute, and many specs run side by side: when the limit answers, wait out the window and ask again
  // (any other route keeps its first answer, so the specs that test a refusal still see it).
  for (let attempt = 0; ; attempt++) {
    const r = await callOnce<T>(method, path, body, token);
    if (r.status !== 429 || method !== 'POST' || path !== '/tenant/invites' || attempt >= 2) return r;
    await new Promise((resolve) => setTimeout(resolve, 20_000));
  }
}

async function callOnce<T = any>(method: string, path: string, body?: unknown, token?: string): Promise<Reply<T>> {
  const res = await fetch(`${API}/api${path}`, {
    method,
    headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    // sign-up and accepting an invitation need the privacy notice accepted (a test that checks the refusal sends acceptPrivacy: false)
    body: body === undefined ? undefined : JSON.stringify(consenting(path, body)),
  });
  let parsed: any = null;
  try {
    parsed = await res.json();
  } catch {
    /* empty body */
  }
  return { status: res.status, body: parsed };
}

/** What global setup created; tests read it with readState(). */
export interface State {
  run: string;
  tokens: Record<Role, string>;
  emails: Record<Role, string>;
  /** Authenticator secrets of the accounts that must use two-step sign-in (the Platform Admin, the municipal admins). */
  secrets: Partial<Record<Role, string>>;
  tenants: { A: TenantInfo; B: TenantInfo };
}

/** A municipality created by global setup: its official name and the PSGC codes of its place (and of one barangay in it). */
export interface TenantInfo { id: string; name: string; municipality: string; code: string; barangayCode: string }

export type Role = 'super' | 'adminA' | 'staffA' | 'viewerA' | 'farmerA' | 'supplierA' | 'adminB' | 'staffB';

/** The API key the fake AI provider (fake-ai.mjs) accepts. */
export const FAKE_KEY = 'e2e-ai-key-1234567890';

export const BUKIDNON = '1001300000'; // PSGC code of the province of Bukidnon

export interface Place { name: string; code: string; barangayCode: string }

/** A real city or municipality of Bukidnon from the official list (by its PSGC name), with its first barangay. */
export async function place(name: string): Promise<Place> {
  const kids = (await call('GET', `/locations?parent=${BUKIDNON}`)).body as { name: string; code: string }[];
  const found = kids.find((k) => k.name === name);
  if (!found) throw new Error(`${name} is not a place of Bukidnon in the PSGC`);
  const brgys = (await call('GET', `/locations?parent=${found.code}`)).body as { code: string }[];
  return { name, code: found.code, barangayCode: brgys[0].code };
}


/** The code an authenticator app shows for `secret` right now, or for the next 30-second step (`ahead`). */
export function totpCode(secret: string, ahead = 0): string {
  const a = authenticator.clone({ epoch: Date.now() + ahead * 30_000 });
  return a.generate(secret);
}

/**
 * Answers a sign-in or invitation response that needs a second step: an account that must use two-step sign-in is enrolled through
 * the real API (setup, then confirm with a generated code), one that already has it is verified with a code. A code works once,
 * so when the current step was already used the next step's code is sent. Returns the session token and the authenticator secret.
 */
export async function finishSignIn(res: Reply, secret?: string): Promise<{ token: string; secret?: string; recoveryCodes?: string[] }> {
  const b = res.body;
  if (b.token) return { token: b.token as string };
  if (b.enrollmentRequired) {
    const setup = await call('POST', '/auth/mfa/setup', undefined, b.enrollmentToken);
    if (setup.status !== 200) throw new Error(`mfa setup: ${setup.status} ${JSON.stringify(setup.body)}`);
    let enable = await call('POST', '/auth/mfa/enable', { code: totpCode(setup.body.secret) }, b.enrollmentToken);
    if (enable.status === 401) enable = await call('POST', '/auth/mfa/enable', { code: totpCode(setup.body.secret, 1) }, b.enrollmentToken);
    if (enable.status !== 200) throw new Error(`mfa enable: ${enable.status} ${JSON.stringify(enable.body)}`);
    return { token: enable.body.session.token as string, secret: setup.body.secret as string, recoveryCodes: enable.body.recoveryCodes as string[] };
  }
  if (b.mfaRequired) {
    if (!secret) throw new Error('this account needs a second step and no authenticator secret was given');
    for (const ahead of [0, 1, -1]) {
      const v = await call('POST', '/auth/mfa/verify', { challengeToken: b.challengeToken, code: totpCode(secret, ahead) });
      if (v.status === 200) return { token: v.body.token as string, secret };
      if (v.status !== 401) throw new Error(`mfa verify: ${v.status} ${JSON.stringify(v.body)}`);
    }
    throw new Error('mfa verify: no code was accepted');
  }
  throw new Error(`sign-in did not return a session: ${res.status} ${JSON.stringify(b)}`);
}

/** Accepts an invitation link with the standard test password and returns the session (enrolling two-step sign-in when the role needs it). */
export async function acceptInviteLink(link: string): Promise<{ token: string; secret?: string; recoveryCodes?: string[] }> {
  const res = await call('POST', '/auth/accept-invite', { token: new URL(link).searchParams.get('token'), password: PASSWORD });
  if (res.status !== 200) throw new Error(`accept invite failed: ${res.status} ${JSON.stringify(res.body)}`);
  return finishSignIn(res);
}

/** A code that the server has not seen yet: for the later of the next step after `lastStep` and the current step (a code works once, and only within one step of now). */
export function freshCode(secret: string, lastStep: number): { code: string; step: number } {
  const now = Math.floor(Date.now() / 30_000);
  const step = Math.max(lastStep + 1, now);
  return { code: totpCode(secret, step - now), step };
}
