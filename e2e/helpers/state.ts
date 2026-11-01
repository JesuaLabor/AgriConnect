import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Role, State } from './api';

export const AUTH_DIR = join(import.meta.dirname, '..', '.auth');
export const statePath = (name: string): string => join(AUTH_DIR, `${name}.json`);

export function readState(): State {
  return JSON.parse(readFileSync(statePath('state'), 'utf8')) as State;
}

/** Playwright storage state for a role: the browser starts signed in. */
export const storage = (role: Role): string => statePath(role);

/** Replaces a role's prepared session in the shared state (a spec that had to sign the account in again, for example after changing its permissions). */
export function replaceSession(role: Role, token: string, secret?: string): void {
  const s = readState();
  s.tokens[role] = token;
  if (secret) s.secrets[role] = secret;
  writeFileSync(statePath('state'), JSON.stringify(s));
}

/** A storage file for an account a spec made itself (so specs can use it with test.use({ storageState }) and the signed-in fixture). */
export function writeSession(name: string, token: string): string {
  writeFileSync(statePath(`${name}.session`), JSON.stringify({ token }));
  writeFileSync(statePath(name), JSON.stringify({ cookies: [], origins: [] }));
  return statePath(name);
}
