import { noteApiResult } from '../utils/polling';
import { REFRESH_TIMEOUT_MS, isTransientRefreshFailure, retryTransient, sessionStatus } from '../utils/sessionRefresh';
import axios from 'axios';
import type { AxiosError } from 'axios';
import type { AuthResponse, MfaSetup, MfaStatus, SessionInfo, LoginPayload, RegisterPayload, UpdateProfilePayload, User, PublicUserProfile } from '../types/auth';

const API_URL =
  import.meta.env.VITE_API_URL ||
  (typeof window !== 'undefined' ? '' : 'http://localhost:8080');

export const apiClient = axios.create({
  baseURL: API_URL,
  withCredentials: true, // the refresh token travels in an httpOnly cookie
  headers: {
    'Content-Type': 'application/json',
  },
});

// The access token lives in memory only: not in localStorage, sessionStorage or IndexedDB, so a script injected into the page
// cannot read a long-lived credential. A reload gets a new one from the refresh cookie (see AuthContext).
let accessToken: string | null = null;
const tokenListeners = new Set<(token: string | null) => void>();

export const getAccessToken = (): string | null => accessToken;

export function setAccessToken(token: string | null): void {
  accessToken = token;
  if (!token) sessionStatus.set('ok'); // a session that has ended is not "reconnecting"
  tokenListeners.forEach((fn) => fn(token));
}

/** Tells the app when the access token changes (a silent refresh) or is lost (the session ended). */
export function onAccessTokenChange(fn: (token: string | null) => void): () => void {
  tokenListeners.add(fn);
  return () => { tokenListeners.delete(fn); };
}

// Attach Authorization header if token exists
apiClient.interceptors.request.use((config) => {
  if (accessToken && !config.headers.Authorization) {
    config.headers.Authorization = `Bearer ${accessToken}`; // an explicit header (the enrollment token) wins
  }
  return config;
});

const CSRF_HEADER = { 'X-Requested-With': 'XMLHttpRequest' }; // the refresh and sign-out routes refuse requests without it

let refreshing: Promise<AuthResponse> | null = null;

/**
 * Gets a new access token from the refresh cookie. One call is shared by every request that needs it, and across tabs a lock
 * serialises the calls, so a tab never presents a refresh token another tab has just replaced.
 */
export function refreshSession(): Promise<AuthResponse> {
  if (!refreshing) {
    // A temporary failure (no network yet after the phone woke up, a server that is starting, a busy moment) is tried again; only a 401 ends the session.
    const run = () => retryTransient(
      () => apiClient.post<AuthResponse>('/api/auth/refresh', undefined, { headers: CSRF_HEADER, timeout: REFRESH_TIMEOUT_MS }).then((r) => r.data),
      { onRetry: () => sessionStatus.set('reconnecting') },
    );
    const locked = typeof navigator !== 'undefined' && navigator.locks
      ? navigator.locks.request('agriconnect-refresh', run)
      : run();
    refreshing = Promise.resolve(locked)
      .then((res) => {
        sessionStatus.set('ok');
        setAccessToken(res.token);
        return res;
      }, (err) => {
        const temporary = isTransientRefreshFailure(err);
        sessionStatus.set(temporary ? 'reconnecting' : 'ok'); // "Reconnecting" stays until a renewal works
        throw err;
      })
      .finally(() => { refreshing = null; });
  }
  return refreshing;
}

/** Ends the session on the server (the refresh cookie names it) and forgets the access token. */
export async function signOut(): Promise<void> {
  try {
    await apiClient.post('/api/auth/logout', undefined, { headers: CSRF_HEADER });
  } catch {
    /* the cookie is cleared by the server when it can; the token is forgotten either way */
  }
  setAccessToken(null);
}

apiClient.interceptors.response.use((response) => {
  noteApiResult(true);
  return response;
}, undefined);

// A server fault (5xx) carries the request's id. It is added to the message every screen already shows, so a person can quote it to
// support ("something went wrong on our side (reference 3f9c...)") and the operator finds the line in the log and the trail.
// The privacy notice can change while the app is open: the server then refuses every call with 403 privacy_consent_required until it is
// accepted. The app is told (at most once every 5 s) so it reloads the account, and the account says "accept the notice" (the consent page).
const consentListeners = new Set<() => void>();
let lastConsentSignal = 0;
export function onConsentRequired(listener: () => void): () => void {
  consentListeners.add(listener);
  return () => { consentListeners.delete(listener); };
}

apiClient.interceptors.response.use(undefined, (error: AxiosError) => {
  const res = error.response;
  noteApiResult(!!res && res.status < 500 && res.status !== 429); // no answer, too many requests or a server fault: the pollers slow down
  const data = res?.data as { error?: unknown; requestId?: unknown } | undefined;
  if (res?.status === 403 && data && typeof data === 'object' && data.error === 'privacy_consent_required' && Date.now() - lastConsentSignal > 5000) {
    lastConsentSignal = Date.now();
    consentListeners.forEach((l) => l());
  }
  if (res && res.status >= 500 && data && typeof data === 'object' && typeof data.error === 'string' && typeof data.requestId === 'string' && !data.error.includes(data.requestId)) {
    data.error = `${data.error} (reference ${data.requestId})`;
  }
  return Promise.reject(error);
});

// An expired access token (the server marks it with WWW-Authenticate: Bearer error="invalid_token") is replaced silently and the
// request is repeated once. Other 401s (a wrong password, a wrong code) are real answers and are never retried.
apiClient.interceptors.response.use(undefined, async (error: AxiosError) => {
  const original = error.config as (typeof error.config & { _retried?: boolean }) | undefined;
  const marked = String(error.response?.headers?.['www-authenticate'] ?? '').includes('invalid_token');
  if (error.response?.status !== 401 || !marked || !original || original._retried || original.url?.includes('/api/auth/')) {
    return Promise.reject(error);
  }
  original._retried = true;
  try {
    const session = await refreshSession();
    original.headers.Authorization = `Bearer ${session.token}`;
    return apiClient(original);
  } catch (renewal) {
    // Only a real refusal ends the session. A temporary failure leaves the person signed in: this request fails, the next one tries again.
    if (!isTransientRefreshFailure(renewal)) setAccessToken(null); // AuthContext signs the person out
    return Promise.reject(error);
  }
});

/** Renews the session in the background (the app came back into view, or the token is about to stop working): a real refusal signs out, anything else waits. */
export async function renewSession(): Promise<void> {
  try {
    await refreshSession();
  } catch (err) {
    if (!isTransientRefreshFailure(err)) setAccessToken(null);
  }
}

import { withCache, clientCache } from '../utils/cache';

// API helper methods
export const api = {
  // Auth
  register: async (payload: RegisterPayload): Promise<AuthResponse> => {
    const res = await apiClient.post<AuthResponse>('/api/auth/register', payload);
    return res.data;
  },
  login: async (payload: LoginPayload): Promise<AuthResponse> => {
    const res = await apiClient.post<AuthResponse>('/api/auth/login', payload);
    return res.data;
  },
  verifyEmail: async (token: string): Promise<void> => {
    await apiClient.post('/api/auth/verify-email', { token });
  },
  exportMyData: async (): Promise<Blob> => (await apiClient.get('/api/me/export', { responseType: 'blob' })).data,
  requestDeletion: async (password: string): Promise<void> => {
    await apiClient.post('/api/me/delete-request', { password });
  },
  cancelDeletion: async (token: string): Promise<void> => {
    await apiClient.post('/api/auth/cancel-deletion', { token });
  },
  getPrivacyNotice: async (): Promise<{ version: number; text: string }> => (await apiClient.get('/api/privacy')).data,
  acceptPrivacy: async (): Promise<void> => {
    await apiClient.post('/api/privacy/accept');
  },
  acceptInvite: async (token: string, password: string, acceptPrivacy: boolean): Promise<AuthResponse> => {
    const res = await apiClient.post<AuthResponse>('/api/auth/accept-invite', { token, password, acceptPrivacy });
    return res.data;
  },
  // Two-step sign-in. The enrollment token is passed explicitly: before the first session there is no stored token.
  mfaVerify: async (challengeToken: string, code: { code?: string; recoveryCode?: string }): Promise<AuthResponse> => {
    const res = await apiClient.post<AuthResponse>('/api/auth/mfa/verify', { challengeToken, ...code });
    return res.data;
  },
  mfaSetup: async (enrollmentToken?: string): Promise<MfaSetup> => {
    const res = await apiClient.post<MfaSetup>('/api/auth/mfa/setup', undefined, enrollmentToken ? { headers: { Authorization: `Bearer ${enrollmentToken}` } } : undefined);
    return res.data;
  },
  mfaEnable: async (code: string, enrollmentToken?: string): Promise<{ recoveryCodes: string[]; session?: AuthResponse }> => {
    const res = await apiClient.post('/api/auth/mfa/enable', { code }, enrollmentToken ? { headers: { Authorization: `Bearer ${enrollmentToken}` } } : undefined);
    return res.data;
  },
  mfaStatus: async (): Promise<MfaStatus> => {
    const res = await apiClient.get<MfaStatus>('/api/auth/mfa/status');
    return res.data;
  },
  mfaDisable: async (body: { password: string; code?: string; recoveryCode?: string }): Promise<void> => {
    await apiClient.post('/api/auth/mfa/disable', body);
  },
  /** Called once when the app opens: a valid refresh cookie signs the person back in, otherwise this rejects. */
  refresh: refreshSession,
  forgotPassword: async (email: string): Promise<{ message: string }> => {
    const res = await apiClient.post<{ message: string }>('/api/auth/forgot-password', { email });
    return res.data;
  },
  resetPassword: async (token: string, newPassword: string): Promise<{ message: string }> => {
    const res = await apiClient.post<{ message: string }>('/api/auth/reset-password', { token, newPassword });
    return res.data;
  },

  // Profile
  getProfile: async (): Promise<User> => {
    const res = await apiClient.get<User>('/api/users/me');
    return res.data;
  },
  getUserPublicProfile: async (id: string, bypassCache = false): Promise<PublicUserProfile> => {
    if (bypassCache) {
      clientCache.invalidate(`user_public_${id}`);
    }
    return withCache(`user_public_${id}`, async () => {
      const res = await apiClient.get<PublicUserProfile>(`/api/users/${id}/public`);
      return res.data;
    }, 60_000);
  },
  updateProfile: async (payload: UpdateProfilePayload): Promise<User> => {
    const res = await apiClient.put<User>('/api/users/me', payload);
    clientCache.invalidate('user_public');
    return res.data;
  },
  uploadPhoto: async (file: File): Promise<User> => {
    const formData = new FormData();
    formData.append('photo', file);
    const res = await apiClient.put<User>('/api/users/me/photo', formData, {
      headers: { 'Content-Type': 'multipart/form-data' },
    });
    clientCache.invalidate('user_public');
    return res.data;
  },
  uploadImage: async (file: File): Promise<{ url: string; filename: string }> => {
    const formData = new FormData();
    formData.append('image', file);
    const res = await apiClient.post<{ url: string; filename: string }>('/api/upload', formData, {
      headers: { 'Content-Type': 'multipart/form-data' },
    });
    return res.data;
  },
  /** Payment proofs and QR codes are private pictures: the answer's url is a signed link that works for ten minutes; saving it back stores the plain address. */
  uploadPrivateImage: async (file: File, kind: 'payment_proof' | 'payment_qr'): Promise<{ url: string }> => {
    const formData = new FormData();
    formData.append('file', file);
    formData.append('kind', kind);
    const res = await apiClient.post<{ url: string }>('/api/files', formData, { headers: { 'Content-Type': 'multipart/form-data' } });
    return res.data;
  },
  /** A photo or PDF about a farm: stored privately, the answer's url is a signed link; saving the farm with it keeps the file. */
  uploadFarmEvidence: async (file: File): Promise<{ url: string }> => {
    const formData = new FormData();
    formData.append('file', file);
    formData.append('kind', 'farm_evidence');
    return (await apiClient.post<{ url: string }>('/api/files', formData, { headers: { 'Content-Type': 'multipart/form-data' } })).data;
  },
  changePassword: async (currentPassword: string, newPassword: string): Promise<{ message: string }> => {
    const res = await apiClient.put<{ message: string; session?: AuthResponse }>('/api/users/me/password', {
      currentPassword,
      newPassword,
    });
    // Changing the password ended every session, this one included; the answer carries the one that replaces it (its cookie is set).
    if (res.data.session?.token) setAccessToken(res.data.session.token);
    return res.data;
  },
  // Where I am signed in
  listSessions: async (): Promise<SessionInfo[]> => {
    const res = await apiClient.get<SessionInfo[]>('/api/auth/sessions');
    return res.data;
  },
  revokeSession: async (id: string): Promise<void> => {
    await apiClient.delete(`/api/auth/sessions/${id}`);
  },
  revokeOtherSessions: async (): Promise<void> => {
    await apiClient.post('/api/auth/sessions/revoke-others');
  },
  getSupportContacts: async (role?: string): Promise<User[]> => {
    const res = await apiClient.get<User[]>('/api/users/support-contacts', { params: { role } });
    return res.data;
  },
};

export const getImageUrl = (path?: string, fallback: string = ''): string => {
  if (!path) return fallback;
  if (/^https?:\/\//i.test(path) || /^data:image\/(png|jpe?g|webp|gif|svg\+xml)[;,]/i.test(path)) return path;
  // Anything else that names a scheme ("javascript:", "data:text/html"), or a host without one ("//evil.example"), is not a picture address.
  if (path.startsWith('//') || /^[a-z][a-z0-9+.-]*:/i.test(path)) return fallback;
  return `${API_URL}${path.startsWith('/') ? '' : '/'}${path}`;
};

