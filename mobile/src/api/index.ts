import { noteApiResult } from '../utils/polling';
import { REFRESH_TIMEOUT_MS, isTransientRefreshFailure, retryTransient, sessionStatus } from '../utils/sessionRefresh';
import axios from 'axios';
import type { AxiosError } from 'axios';
import { Capacitor } from '@capacitor/core';
import type { AuthResponse, MfaSetup, LoginPayload, RegisterPayload, UpdateProfilePayload, User } from '../types/auth';
import type { CatalogCrop, CreateSupplyOrderPayload, MarketPriceRecord, PriceWatch, SupplyOrder, SupplyProduct, UpdatePaymentStatusPayload, WatchDirection } from '../types/app';

// API_URL is set via VITE_API_URL env variable (written to .env by launch script).
// Falls back to the LAN IP if not configured.
const API_URL =
  import.meta.env.VITE_API_URL ||
  (typeof window !== 'undefined' ? '' : 'http://localhost:8080');
console.log('[AgriConnect PWA] API Base URL:', API_URL);

// The access token lives in memory only: not in localStorage, sessionStorage or IndexedDB (Dexie). The refresh token is an httpOnly
// cookie in the browser; in the Android app (no cookie jar) it is kept in the device's Keystore-backed secure storage.
let userToken: string | null = null;
const tokenListeners = new Set<(token: string | null) => void>();

export const getToken = () => userToken;

export function setToken(token: string | null): void {
  if (!token) sessionStatus.set('ok'); // a session that has ended is not "reconnecting"
  userToken = token;
  tokenListeners.forEach((fn) => fn(token));
}

/** Tells the app when the access token changes (a silent refresh) or is lost (the session ended). */
export function onTokenChange(fn: (token: string | null) => void): () => void {
  tokenListeners.add(fn);
  return () => { tokenListeners.delete(fn); };
}

const native = Capacitor.isNativePlatform();
const REFRESH_KEY = 'agriconnect_refresh';

async function secureStore() {
  return (await import('@aparajita/capacitor-secure-storage')).SecureStorage;
}
const saveRefresh = async (value: string) => { if (native) await (await secureStore()).set(REFRESH_KEY, value); };
const loadRefresh = async (): Promise<string> => (native ? ((await (await secureStore()).get(REFRESH_KEY)) as string | null) ?? '' : '');
const dropRefresh = async () => { if (native) await (await secureStore()).remove(REFRESH_KEY).catch(() => undefined); };

export const apiClient = axios.create({
  baseURL: API_URL,
  timeout: 15000,
  withCredentials: true, // the refresh cookie (the Android app sends this header instead and keeps the token itself)
  headers: {
    'Content-Type': 'application/json',
    ...(native ? { 'X-Client-Type': 'native' } : {}),
  },
});

apiClient.interceptors.request.use((config) => {
  if (userToken && !config.headers.Authorization) {
    config.headers.Authorization = `Bearer ${userToken}`; // an explicit header (the enrollment token) wins
  }
  return config;
});

/** Takes the session out of a sign-in answer: the access token into memory, and (Android only) the refresh token into secure storage. */
async function adopt(res: AuthResponse): Promise<AuthResponse> {
  if (res.token) {
    if (res.refreshToken) await saveRefresh(res.refreshToken);
    setToken(res.token);
  }
  return res;
}

const CSRF_HEADER = { 'X-Requested-With': 'XMLHttpRequest' }; // the refresh and sign-out routes refuse requests without it
let refreshing: Promise<AuthResponse> | null = null;

/**
 * Gets a new access token from the refresh token. One call is shared by every request that needs it, and across tabs a lock
 * serialises the calls, so a tab never presents a refresh token another tab has just replaced.
 */
export function refreshSession(): Promise<AuthResponse> {
  if (!refreshing) {
    // A temporary failure (no network yet after the phone woke up, a server that is starting, a busy moment) is tried again; only a 401 ends the session.
    const once = async () => {
      const body = native ? { refreshToken: await loadRefresh() } : undefined;
      if (native && !body?.refreshToken) throw new Error('no session');
      return (await apiClient.post<AuthResponse>('/api/auth/refresh', body, { headers: CSRF_HEADER, timeout: REFRESH_TIMEOUT_MS })).data;
    };
    const run = () => retryTransient(once, { onRetry: () => sessionStatus.set('reconnecting') });
    const locked = typeof navigator !== 'undefined' && navigator.locks ? navigator.locks.request('agriconnect-refresh', run) : run();
    refreshing = Promise.resolve(locked).then(adopt).then((res) => {
      sessionStatus.set('ok');
      return res;
    }, (err) => {
      const temporary = isTransientRefreshFailure(err);
      sessionStatus.set(temporary ? 'reconnecting' : 'ok'); // "Reconnecting" stays until a renewal works
      throw err;
    }).finally(() => { refreshing = null; });
  }
  return refreshing;
}

/** Ends the session on the server (the refresh token names it) and forgets the tokens. */
export async function signOut(): Promise<void> {
  try {
    const body = native ? { refreshToken: await loadRefresh() } : undefined;
    await apiClient.post('/api/auth/logout', body, { headers: CSRF_HEADER });
  } catch {
    /* offline or already ended: the tokens are forgotten either way */
  }
  await dropRefresh();
  setToken(null);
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
    if (!isTransientRefreshFailure(renewal)) setToken(null); // AuthContext signs the person out (queued offline work stays for the next sign-in)
    return Promise.reject(error);
  }
});

/** Renews the session in the background (the app came back into view, or the token is about to stop working): a real refusal signs out, anything else waits. */
export async function renewSession(): Promise<void> {
  try {
    await refreshSession();
  } catch (err) {
    if (!isTransientRefreshFailure(err)) setToken(null);
  }
}

export const api = {
  /** Called once when the app opens: a valid refresh token signs the person back in, otherwise this rejects. */
  refresh: refreshSession,
  register: async (payload: RegisterPayload): Promise<AuthResponse> => {
    const res = await apiClient.post<AuthResponse>('/api/auth/register', payload);
    return adopt(res.data);
  },
  login: async (payload: LoginPayload): Promise<AuthResponse> => {
    const res = await apiClient.post<AuthResponse>('/api/auth/login', payload);
    return adopt(res.data);
  },
  forgotPassword: async (email: string): Promise<{ message: string }> => (await apiClient.post<{ message: string }>('/api/auth/forgot-password', { email })).data,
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
    return adopt(res.data);
  },
  // Two-step sign-in. The enrollment token is passed explicitly: before the first session there is no stored token.
  mfaVerify: async (challengeToken: string, code: { code?: string; recoveryCode?: string }): Promise<AuthResponse> => {
    const res = await apiClient.post<AuthResponse>('/api/auth/mfa/verify', { challengeToken, ...code });
    return adopt(res.data);
  },
  mfaSetup: async (enrollmentToken: string): Promise<MfaSetup> => {
    const res = await apiClient.post<MfaSetup>('/api/auth/mfa/setup', undefined, { headers: { Authorization: `Bearer ${enrollmentToken}` } });
    return res.data;
  },
  mfaEnable: async (code: string, enrollmentToken: string): Promise<{ recoveryCodes: string[]; session?: AuthResponse }> => {
    const res = await apiClient.post('/api/auth/mfa/enable', { code }, { headers: { Authorization: `Bearer ${enrollmentToken}` } });
    if (res.data.session) await adopt(res.data.session);
    return res.data;
  },
  getProfile: async (): Promise<User> => {
    const res = await apiClient.get<User>('/api/users/me');
    return res.data;
  },
  updateProfile: async (payload: UpdateProfilePayload): Promise<User> => {
    const res = await apiClient.put<User>('/api/users/me', payload);
    return res.data;
  },
  uploadPhoto: async (file: File): Promise<User> => {
    const formData = new FormData();
    formData.append('photo', file);
    const res = await apiClient.put<User>('/api/users/me/photo', formData, {
      headers: { 'Content-Type': 'multipart/form-data' },
    });
    return res.data;
  },
  uploadImage: async (file: File | Blob, filename?: string): Promise<{ url: string; filename: string }> => {
    const formData = new FormData();
    formData.append('image', file, filename || (file instanceof File ? file.name : 'upload.jpg'));
    const res = await apiClient.post<{ url: string; filename: string }>('/api/upload', formData, {
      headers: { 'Content-Type': 'multipart/form-data' },
    });
    return res.data;
  },
  /** A photo or a video for a post (the server checks the bytes against the file type; at most 60 MB). */
  uploadMedia: async (file: File): Promise<{ url: string; filename: string; fileType: 'image' | 'video' }> => {
    const formData = new FormData();
    formData.append('file', file);
    const res = await apiClient.post<{ url: string; filename: string; fileType: 'image' | 'video' }>('/api/upload', formData, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: 120000, // a video on a slow connection
    });
    return res.data;
  },
  listProduce: async (cropName?: string, category?: string, extra?: { location?: string; minPrice?: string; maxPrice?: string; farmerId?: string }) => {
    const params = new URLSearchParams();
    if (cropName) params.set('cropName', cropName);
    if (category && category !== 'All') params.set('category', category);
    if (extra?.location) params.set('location', extra.location);
    if (extra?.minPrice) params.set('minPrice', extra.minPrice);
    if (extra?.maxPrice) params.set('maxPrice', extra.maxPrice);
    if (extra?.farmerId) params.set('farmerId', extra.farmerId);
    const q = params.toString();
    const res = await apiClient.get(`/api/produce/listings${q ? `?${q}` : ''}`);
    return res.data;
  },
  updateProduceListing: async (id: string, payload: { cropName?: string; category?: string; quantity?: number; unit?: string; pricePerUnit?: number; location?: string; description?: string; photos?: string[] }) =>
    (await apiClient.put(`/api/produce/listings/${encodeURIComponent(id)}`, payload)).data,
  deleteProduceListing: async (id: string): Promise<void> => { await apiClient.delete(`/api/produce/listings/${encodeURIComponent(id)}`); },
  getProduceListing: async (id: string) => (await apiClient.get(`/api/produce/listings/${encodeURIComponent(id)}`)).data,
  /** A seller before any order: name, place and which payment methods they accept (never the numbers). */
  getSellerPublic: async (id: string): Promise<{ role?: string; firstName: string; lastName: string; municipality?: string; province?: string; hasGcash?: boolean; hasMaya?: boolean; hasBank?: boolean }> =>
    (await apiClient.get(`/api/users/${encodeURIComponent(id)}/public`)).data,
  createProduceListing: async (payload: { cropName: string; category: string; quantity: number; unit: string; pricePerUnit: number; location: string; description?: string; photos?: string[] }) => {
    const res = await apiClient.post('/api/produce/listings', payload);
    return res.data;
  },
  initiatePurchase: async (payload: { listingId: string; quantity: number; contactMessage: string; deliveryMethod?: string; deliveryAddress?: string; paymentMethod?: string }) => {
    const res = await apiClient.post('/api/produce/transactions', payload);
    return res.data;
  },
  listProduceTransactions: async () => {
    const res = await apiClient.get('/api/produce/transactions');
    return res.data;
  },
  getProduceTransaction: async (id: string) => (await apiClient.get(`/api/produce/transactions/${encodeURIComponent(id)}`)).data,
  quoteProduce: async (id: string, action: string) => (await apiClient.post(`/api/produce/transactions/${encodeURIComponent(id)}/quote-decision`, { action })).data,
  /** A payment proof is a private picture: the answer's url is a signed link; the plain address it contains is what the order stores. */
  uploadPrivateImage: async (file: File, kind: 'payment_proof' | 'payment_qr' | 'rsbsa_card' | 'farm_evidence'): Promise<{ url: string }> => {
    const formData = new FormData();
    formData.append('file', file);
    formData.append('kind', kind);
    return (await apiClient.post<{ url: string }>('/api/files', formData, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 60000 })).data;
  },
  /** The other side of an order, with the payment accounts they accept (the server answers only the two sides of an order). */
  getOrderPartner: async (id: string): Promise<Record<string, any>> => (await apiClient.get(`/api/users/${encodeURIComponent(id)}/public`)).data,
  reportProducePayment: async (id: string, paymentRefNo: string, paymentProofUrl?: string) =>
    (await apiClient.put(`/api/produce/transactions/${encodeURIComponent(id)}/status`, { paymentRefNo, paymentProofUrl, paymentStatus: 'pending_verification' })).data,
  setProducePaymentStatus: async (id: string, paymentStatus: 'paid' | 'failed') =>
    (await apiClient.put(`/api/produce/transactions/${encodeURIComponent(id)}/status`, { paymentStatus })).data,
  reportSupplyPayment: async (id: string, paymentRefNo: string, paymentProofUrl?: string): Promise<SupplyOrder> =>
    (await apiClient.put(`/api/supply/orders/${encodeURIComponent(id)}/payment-ref`, { paymentRefNo, paymentProofUrl })).data,
  getSupplyOrder: async (id: string): Promise<SupplyOrder> => (await apiClient.get(`/api/supply/orders/${encodeURIComponent(id)}`)).data,
  updateSupplyOrderStatus: async (id: string, status: string, shippingFee?: number): Promise<SupplyOrder> =>
    (await apiClient.put(`/api/supply/orders/${encodeURIComponent(id)}/status`, { status, shippingFee })).data,
  quoteSupply: async (id: string, action: string): Promise<SupplyOrder> => (await apiClient.post(`/api/supply/orders/${encodeURIComponent(id)}/quote-decision`, { action })).data,
  updateProduceTransactionStatus: async (txId: string, status: string, shippingFee?: number) => {
    const res = await apiClient.put(`/api/produce/transactions/${txId}/status`, { status, shippingFee });
    return res.data;
  },
  listSupply: async (category?: string, q?: string, supplierId?: string) => {
    const params = new URLSearchParams();
    if (category && category !== 'All') params.set('category', category);
    if (q) params.set('q', q);
    if (supplierId) params.set('supplierId', supplierId);
    const qs = params.toString();
    const res = await apiClient.get(`/api/supply/products${qs ? `?${qs}` : ''}`);
    return res.data;
  },
  getSupplyProduct: async (id: string) => (await apiClient.get(`/api/supply/products/${encodeURIComponent(id)}`)).data,
  createSupplyProduct: async (payload: { name: string; category: string; price: number; unit: string; stockQuantity: number; description?: string; images?: string[] }) => {
    const res = await apiClient.post('/api/supply/products', payload);
    return res.data;
  },
  /** The supplier's own products, paused ones included. */
  listMySupply: async (): Promise<SupplyProduct[]> => (await apiClient.get('/api/supply/my-products')).data || [],
  updateSupplyProduct: async (id: string, patch: Partial<Pick<SupplyProduct, 'name' | 'category' | 'price' | 'unit' | 'stockQuantity' | 'description' | 'images' | 'paused'>>): Promise<SupplyProduct> =>
    (await apiClient.put(`/api/supply/products/${encodeURIComponent(id)}`, patch)).data,
  deleteSupplyProduct: async (id: string): Promise<void> => { await apiClient.delete(`/api/supply/products/${encodeURIComponent(id)}`); },
  /** Place a supply order from the mobile PWA checkout flow. */
  createSupplyOrder: async (payload: CreateSupplyOrderPayload): Promise<SupplyOrder> => {
    const res = await apiClient.post<SupplyOrder>('/api/supply/orders', payload);
    return res.data;
  },
  /** List supply orders for the current user (farmer sees their own; supplier sees orders for their products). */
  listSupplyOrders: async (): Promise<SupplyOrder[]> => {
    const res = await apiClient.get<SupplyOrder[]>('/api/supply/orders');
    return res.data;
  },
  /**
   * Update payment status — used by suppliers to confirm COD cash receipt on delivery.
   * In the future, online payment gateway webhooks will also call this via the backend.
   */
  updatePaymentStatus: async (orderId: string, payload: UpdatePaymentStatusPayload): Promise<SupplyOrder> => {
    const res = await apiClient.put<SupplyOrder>(`/api/supply/orders/${orderId}/payment-status`, payload);
    return res.data;
  },
  listGuides: async () => {
    const res = await apiClient.get<import('../types/app').FieldGuide[]>('/api/guides');
    return res.data;
  },
  /** The latest recorded price of each crop (newest first), optionally for one region. */
  listPrices: async (region?: string, regionCode?: string) => {
    const url = regionCode ? `/api/market-prices?regionCode=${encodeURIComponent(regionCode)}`
      : region && region !== 'All Regions' ? `/api/market-prices?region=${encodeURIComponent(region)}` : '/api/market-prices';
    const res = await apiClient.get<MarketPriceRecord[]>(url);
    const newest = new Map<string, MarketPriceRecord>();
    for (const p of res.data) {
      const key = p.cropId || p.cropName;
      const seen = newest.get(key);
      if (!seen || p.recordedAt >= seen.recordedAt) newest.set(key, p);
    }
    return [...newest.values()]
      .sort((a, b) => b.recordedAt.localeCompare(a.recordedAt))
      .map((p) => ({ id: p.id, commodity: p.cropName, price: p.price, unit: p.unit, region: p.region }));
  },
  listCrops: async (): Promise<CatalogCrop[]> => (await apiClient.get<CatalogCrop[]>('/api/crops')).data,
  listMarketPrices: async (cropId: string, region?: string): Promise<MarketPriceRecord[]> => {
    const params = new URLSearchParams({ cropId });
    if (region) params.set('region', region);
    return (await apiClient.get<MarketPriceRecord[]>(`/api/market-prices?${params.toString()}`)).data;
  },
  listPriceWatches: async (): Promise<PriceWatch[]> => (await apiClient.get<PriceWatch[]>('/api/price-watches')).data,
  followCrop: async (payload: { cropId: string; unit?: string; region?: string; thresholdPct?: number; direction?: WatchDirection }): Promise<PriceWatch> =>
    (await apiClient.post<PriceWatch>('/api/price-watches', payload)).data,
  updatePriceWatch: async (id: string, patch: { thresholdPct?: number; direction?: WatchDirection }): Promise<void> => {
    await apiClient.put(`/api/price-watches/${id}`, patch);
  },
  unfollowCrop: async (id: string): Promise<void> => {
    await apiClient.delete(`/api/price-watches/${id}`);
  },
  listPrograms: async () => {
    const res = await apiClient.get('/api/programs');
    return res.data;
  },
  createProgram: async (payload: { title: string; agency: string; description: string; deadline: string; eligibilityCriteria?: string[]; requiredDocuments?: string[] }) => {
    const res = await apiClient.post('/api/programs', payload);
    return res.data;
  },
  listFinancialEntries: async () => {
    const res = await apiClient.get('/api/finances/entries');
    return res.data;
  },
  createFinancialEntry: async (payload: { type: 'income' | 'expense'; category: string; title: string; amount: number; date: string; notes?: string; relatedCrop?: string }) => {
    const res = await apiClient.post('/api/finances/entries', payload);
    return res.data;
  },
  listNotifications: async () => {
    const res = await apiClient.get('/api/notifications');
    return res.data;
  },
  /** link counts only the notifications that open that page ('/produce/orders' or '/supply/orders'). */
  getUnreadNotifCount: async (link?: string) => {
    const res = await apiClient.get<{ unreadCount: number }>('/api/notifications/unread-count', { params: link ? { link } : undefined });
    return res.data.unreadCount;
  },
  markNotifAsRead: async (id: string) => {
    const res = await apiClient.put(`/api/notifications/${id}/read`);
    return res.data;
  },
  markAllNotifsAsRead: async (link?: string) => {
    const res = await apiClient.put('/api/notifications/read-all', undefined, { params: link ? { link } : undefined });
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

