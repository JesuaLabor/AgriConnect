import { test as base } from '@playwright/test';
import type { BrowserContext } from '@playwright/test';
import { existsSync, readFileSync } from 'node:fs';
import { basename } from 'node:path';
import { API } from './api';
import { readState, statePath } from './state';

export { expect } from '@playwright/test';

// The apps keep no token in browser storage: they ask /api/auth/refresh (with the httpOnly cookie) for an access token when a page
// opens. Many specs share one prepared sign-in per role, and a refresh token rotates at every use, so these specs cannot all
// present the same cookie. Instead the browser's refresh call is answered here with the role's prepared session: this stubs the
// network of the test browser only; the server is the real one and checks the access token on every request. The specs that test
// the real cookie flow (29-sessions, mobile/m6-sessions) import from '@playwright/test' and never use this.

const users = new Map<string, unknown>();
async function userOf(token: string): Promise<unknown> {
  if (!users.has(token)) {
    const res = await fetch(`${API}/api/users/me`, { headers: { Authorization: `Bearer ${token}` } });
    if (!res.ok) throw new Error(`the prepared session is not valid (${res.status}); did a spec change this account's permissions or password?`);
    users.set(token, await res.json());
  }
  return users.get(token);
}

/**
 * Makes the browser context signed in as the owner of `token`. Call before the first page.goto().
 *
 * The apps hold one event stream open (GET /api/events) while somebody is signed in, so the page never reaches Playwright's "network
 * idle" and the specs that wait for it would time out. A signed-in test browser therefore answers the stream with 403 ("not for you":
 * the app stops asking for a minute) unless the spec asks for the real one with `{ liveEvents: true }`.
 */
export async function signIn(context: BrowserContext, token: string, opts: { liveEvents?: boolean } = {}): Promise<void> {
  const user = await userOf(token);
  if (!opts.liveEvents) {
    await context.route('**/api/events', (route) => {
      const cors = { 'access-control-allow-origin': route.request().headers()['origin'] ?? '*', vary: 'Origin' };
      if (route.request().method() === 'OPTIONS') {
        return route.fulfill({ status: 204, headers: { ...cors, 'access-control-allow-headers': 'accept, authorization', 'access-control-allow-methods': 'GET, OPTIONS' } });
      }
      return route.fulfill({ status: 403, contentType: 'application/json', headers: cors, body: '{"error":"the event stream is off in this test"}' });
    });
  }
  await context.route('**/api/auth/refresh', async (route) => {
    const cors = {
      'access-control-allow-origin': route.request().headers()['origin'] ?? '*',
      'access-control-allow-credentials': 'true',
      'access-control-allow-headers': 'x-requested-with, content-type, authorization, x-client-type',
      'access-control-allow-methods': 'POST, OPTIONS',
      vary: 'Origin',
    };
    if (route.request().method() === 'OPTIONS') return route.fulfill({ status: 204, headers: cors });
    return route.fulfill({ status: 200, contentType: 'application/json', headers: cors, body: JSON.stringify({ token, user }) });
  });
}

/** Signs a context in as one of the shared roles. */
export async function signInAs(context: BrowserContext, role: string): Promise<void> {
  await signIn(context, (readState().tokens as Record<string, string>)[role]);
}

/** The prepared session of a storage file: a role of the shared state, or a spec's own account (see writeSession). */
function tokenOfStorage(file: string): string | undefined {
  const name = basename(file, '.json');
  const own = statePath(`${name}.session`);
  if (existsSync(own)) return (JSON.parse(readFileSync(own, 'utf8')) as { token: string }).token;
  return (readState().tokens as Record<string, string>)[name];
}

export const test = base.extend<{ preparedSession: void }>({
  preparedSession: [async ({ context, storageState }, use) => {
    if (typeof storageState === 'string') {
      const token = tokenOfStorage(storageState);
      if (token) await signIn(context, token);
    }
    await use();
  }, { auto: true }],
});
