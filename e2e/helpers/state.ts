import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Role, State } from './api';

export const AUTH_DIR = join(import.meta.dirname, '..', '.auth');
export const statePath = (name: string): string => join(AUTH_DIR, `${name}.json`);

export function readState(): State {
  return JSON.parse(readFileSync(statePath('state'), 'utf8')) as State;
}

/** Playwright storage state for a role: the browser starts signed in. */
export const storage = (role: Role): string => statePath(role);
