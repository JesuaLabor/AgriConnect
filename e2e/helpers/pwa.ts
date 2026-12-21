import type { BrowserContext, Page } from '@playwright/test';
import { expect, signIn } from './fixtures';
import { call, PASSWORD } from './api';
import { readState } from './state';

/** A new farmer of municipality A or B (their own farm cap and daily counters), signed in through the API. */
export async function freshFarmer(tag: string, town: 'A' | 'B' = 'A'): Promise<string> {
  const s = readState();
  const email = `${tag}.${Date.now().toString(36)}.${Math.floor(Math.random() * 1e6)}@e2e.test`;
  const inv = await call('POST', '/tenant/invites', { email, firstName: tag, lastName: 'Phone', role: 'farmer' }, town === 'A' ? s.tokens.adminA : s.tokens.adminB);
  expect(inv.status, JSON.stringify(inv.body)).toBeLessThan(300);
  const ok = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  expect(ok.status, JSON.stringify(ok.body)).toBeLessThan(300);
  return ok.body.token as string;
}

export async function openAs(page: Page, token: string, path: string): Promise<void> {
  await signIn(page.context(), token);
  await page.context().route('**/api.mapbox.com/**', (r) => r.abort()); // no real map pictures in a test
  await page.goto(path);
}

const D = 0.00045; // about 45 m: a square of about 0.8 ha
export const square = (lon: number, lat: number): [number, number][] => [[lon - D, lat - D], [lon + D, lat - D], [lon + D, lat + D], [lon - D, lat + D]];

/** Makes a farm through the API and (optionally) sends it. */
export async function makeFarm(token: string, name: string, lon: number, lat: number, send = false): Promise<string> {
  const made = await call('POST', '/farms', { name, ring: square(lon, lat), crops: ['rice'] }, token);
  expect(made.status, JSON.stringify(made.body)).toBe(201);
  if (send) expect((await call('POST', `/farms/${made.body.id}/submit`, { acceptShare: true }, token)).status).toBe(200);
  return made.body.id as string;
}

export async function verifyFarm(id: string): Promise<void> {
  const s = readState();
  const farm = (await call('GET', `/lgu/farms/${id}`, undefined, s.tokens.adminA)).body;
  const r = await call('POST', `/lgu/farms/${id}/verify`, { version: farm.version }, s.tokens.adminA);
  expect(r.status, JSON.stringify(r.body)).toBe(200);
}

export async function noSideScroll(page: Page): Promise<void> {
  const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(over, 'the page scrolls sideways').toBeLessThanOrEqual(0);
}

/** Every visible button and link is at least 44 px tall and no visible text is under 12 px. */
export async function targetsAndText(page: Page): Promise<void> {
  const bad = await page.evaluate(() => {
    const out: string[] = [];
    for (const el of Array.from(document.querySelectorAll<HTMLElement>('main button, .scroll-content button, .scroll-content a, .scroll-content select, .scroll-content input:not([type=checkbox]), .top-bar button, .pf-bar button'))) {
      const r = el.getBoundingClientRect();
      if (r.width === 0 || r.height === 0) continue;
      if (el.closest('.leaflet-container') || el.classList.contains('chips-scroll')) continue;
      if (r.height < 43.5) out.push(`${el.tagName} "${(el.textContent || el.getAttribute('aria-label') || '').trim().slice(0, 30)}" is ${Math.round(r.height)}px tall`);
    }
    for (const el of Array.from(document.querySelectorAll<HTMLElement>('.scroll-content *'))) {
      if (el.closest('.leaflet-container')) continue;
      if (!Array.from(el.childNodes).some((n) => n.nodeType === 3 && (n.textContent || '').trim())) continue;
      const fs = parseFloat(getComputedStyle(el).fontSize);
      if (fs < 11.95) out.push(`text "${(el.textContent || '').trim().slice(0, 30)}" is ${fs}px`);
    }
    return out;
  });
  expect(bad).toEqual([]);
}

export type Ctx = BrowserContext;

/** Answers a request with a refusal the browser may read (the app and the API are on different origins). */
export function refuse(route: import('@playwright/test').Route, status: number, error: string, headers: Record<string, string> = {}) {
  return route.fulfill({
    status, contentType: 'application/json', body: JSON.stringify({ error }),
    headers: { 'access-control-allow-origin': route.request().headers()['origin'] ?? '*', 'access-control-allow-credentials': 'true', 'access-control-expose-headers': 'Retry-After', vary: 'Origin', ...headers },
  });
}
