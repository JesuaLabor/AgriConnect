import { create, isAxiosError, type AxiosError } from 'axios';
import * as SecureStore from 'expo-secure-store';
import type { Farm, FarmPayload } from '@agri/shared/types/farm';

// The server address comes from the build (EXPO_PUBLIC_API_URL). A release build refuses plain http (see app.json: cleartext off).
export const API_URL = process.env.EXPO_PUBLIC_API_URL ?? 'http://localhost:8080';

// Same session rules as the phone PWA (CLAUDE.md, "Sessions and tokens"): the access token lives in memory only; the refresh token is in
// the Keystore-backed secure store; a renewal that fails TEMPORARILY never signs anyone out.
let accessToken: string | null = null;
const listeners = new Set<(t: string | null) => void>();
export const onTokenChange = (fn: (t: string | null) => void) => { listeners.add(fn); return () => { listeners.delete(fn); }; };
export function setToken(t: string | null) { accessToken = t; listeners.forEach((fn) => fn(t)); }

const REFRESH_KEY = 'agriconnect_refresh';
const saveRefresh = (v: string) => SecureStore.setItemAsync(REFRESH_KEY, v);
const loadRefresh = async () => (await SecureStore.getItemAsync(REFRESH_KEY)) ?? '';
const dropRefresh = () => SecureStore.deleteItemAsync(REFRESH_KEY).catch(() => undefined);

export const http = create({ baseURL: API_URL, timeout: 15000, headers: { 'Content-Type': 'application/json', 'X-Client-Type': 'native' } });
http.interceptors.request.use((c) => { if (accessToken && !c.headers.Authorization) c.headers.Authorization = `Bearer ${accessToken}`; return c; });

export interface SessionUser { id: string; name: string; role: string; privacyRequired?: boolean; mustChangePassword?: boolean }
export interface AuthResponse { token: string; user: SessionUser; refreshToken?: string; mfaRequired?: boolean; challengeToken?: string; enrollmentRequired?: boolean }

async function adopt(r: AuthResponse): Promise<AuthResponse> {
  if (r.token) { if (r.refreshToken) await saveRefresh(r.refreshToken); setToken(r.token); }
  return r;
}

/** Only an answer of "no" ends a session; no answer, a timeout, 5xx, 408, 425 and 429 are temporary. */
export const isTransient = (e: unknown) => {
  if (!isAxiosError(e)) return false;
  const s = e.response?.status;
  return s === undefined || s === 408 || s === 425 || s === 429 || s >= 500;
};

const DELAYS = [1500, 4000];
let refreshing: Promise<AuthResponse> | null = null;
export function refreshSession(): Promise<AuthResponse> {
  refreshing ??= (async () => {
    const refreshToken = await loadRefresh();
    if (!refreshToken) throw new Error('no session');
    for (let i = 0; ; i++) {
      try {
        const r = await http.post<AuthResponse>('/api/auth/refresh', { refreshToken }, { headers: { 'X-Requested-With': 'XMLHttpRequest' }, timeout: 6000 });
        return await adopt(r.data);
      } catch (e) {
        if (!isTransient(e) || i >= DELAYS.length) throw e;
        await new Promise((res) => setTimeout(res, DELAYS[i]));
      }
    }
  })().finally(() => { refreshing = null; });
  return refreshing;
}

// An expired access token is renewed once and the call repeated; other 401s (wrong password, wrong code) are real answers.
http.interceptors.response.use(undefined, async (error: AxiosError) => {
  const original = error.config as (typeof error.config & { _retried?: boolean }) | undefined;
  const marked = String(error.response?.headers?.['www-authenticate'] ?? '').includes('invalid_token');
  if (error.response?.status !== 401 || !marked || !original || original._retried || original.url?.includes('/api/auth/')) return Promise.reject(error);
  original._retried = true;
  try {
    const s = await refreshSession();
    original.headers.Authorization = `Bearer ${s.token}`;
    return http(original);
  } catch (renewal) {
    if (!isTransient(renewal)) setToken(null);
    return Promise.reject(error);
  }
});

/** The server's own words for a failure (its `error` text, with the request reference on a 5xx), or a plain fallback. */
export function errorText(e: unknown, fallback = 'Something went wrong. Please try again.'): string {
  if (isAxiosError(e)) {
    if (!e.response) return 'No connection. Check your internet and try again.';
    const d = e.response.data as { error?: unknown; requestId?: unknown } | undefined;
    if (d?.error === 'privacy_consent_required') return 'Please open the AgriConnect website and accept the updated privacy notice, then try again.';
    if (typeof d?.error === 'string') return e.response.status >= 500 && typeof d.requestId === 'string' ? `${d.error} (reference ${d.requestId})` : d.error;
    if (e.response.status === 429) return 'Too many tries. Please wait a moment and try again.';
  }
  return fallback;
}

export const authApi = {
  login: async (email: string, password: string) => adopt((await http.post<AuthResponse>('/api/auth/login', { email, password })).data),
  mfaVerify: async (challengeToken: string, code: { code?: string; recoveryCode?: string }) => adopt((await http.post<AuthResponse>('/api/auth/mfa/verify', { challengeToken, ...code })).data),
  signOut: async () => {
    try { await http.post('/api/auth/logout', { refreshToken: await loadRefresh() }, { headers: { 'X-Requested-With': 'XMLHttpRequest' } }); } catch { /* the tokens are forgotten either way */ }
    await dropRefresh();
    setToken(null);
  },
  hasStoredSession: async () => (await loadRefresh()) !== '',
};

export const farmsApi = {
  list: async (): Promise<Farm[]> => (await http.get<Farm[]>('/api/farms')).data,
  create: async (p: FarmPayload): Promise<Farm> => (await http.post<Farm>('/api/farms', p)).data,
  update: async (id: string, p: FarmPayload): Promise<Farm> => (await http.put<Farm>(`/api/farms/${id}`, p)).data,
  remove: async (id: string): Promise<void> => { await http.delete(`/api/farms/${id}`); },
  submit: async (id: string): Promise<Farm> => (await http.post<Farm>(`/api/farms/${id}/submit`, { acceptShare: true })).data,
};
