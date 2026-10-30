export const API = process.env.E2E_API_URL ?? 'http://localhost:8091';
export const WEB = process.env.E2E_WEB_URL ?? 'http://localhost:4181';
export const MOBILE = process.env.E2E_MOBILE_URL ?? 'http://localhost:4182';
export const PASSWORD = 'e2e-Password-1';

export interface Reply<T = any> {
  status: number;
  body: T;
}

export async function call<T = any>(method: string, path: string, body?: unknown, token?: string): Promise<Reply<T>> {
  const res = await fetch(`${API}/api${path}`, {
    method,
    headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    body: body === undefined ? undefined : JSON.stringify(body),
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
  tenants: { A: TenantInfo; B: TenantInfo };
}

/** A municipality created by global setup: its official name and the PSGC codes of its place (and of one barangay in it). */
export interface TenantInfo { id: string; name: string; municipality: string; code: string; barangayCode: string }

export type Role = 'super' | 'adminA' | 'staffA' | 'viewerA' | 'farmerA' | 'adminB' | 'staffB';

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
