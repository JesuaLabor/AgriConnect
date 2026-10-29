export const API = process.env.E2E_API_URL ?? 'http://localhost:8091';
export const WEB = process.env.E2E_WEB_URL ?? 'http://localhost:4181';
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
  tenants: { A: { id: string; name: string; municipality: string }; B: { id: string; name: string; municipality: string } };
}

export type Role = 'super' | 'adminA' | 'staffA' | 'viewerA' | 'farmerA' | 'adminB' | 'staffB';

/** The API key the fake AI provider (fake-ai.mjs) accepts. */
export const FAKE_KEY = 'e2e-ai-key-1234567890';
