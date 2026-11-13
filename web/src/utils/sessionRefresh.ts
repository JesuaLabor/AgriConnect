import axios from 'axios';

/**
 * Renewing the session quietly (a new access token from the refresh cookie) can fail for two very different reasons:
 *  - the server said NO (401: the cookie is missing, expired or revoked; 403: the request is not allowed): the session is really over;
 *  - the answer did not come (no network yet after an iPhone resumes, a timeout, a server that is starting or busy: 5xx, 408, 425, 429):
 *    the session is fine and the call should be tried again.
 * Treating the second kind as the first signed people out for a bad moment of network. This file tells them apart and retries the second.
 */
export function isTransientRefreshFailure(err: unknown): boolean {
  if (!axios.isAxiosError(err)) return false; // for example "no session" in the Android app: final
  const status = err.response?.status;
  return status === undefined || status === 408 || status === 425 || status === 429 || status >= 500;
}

/** The wait the server asked for (Retry-After, seconds), at most 8 s (a 429 was not processed, so waiting a little longer is safe, and a person is waiting). */
export function retryAfterMs(err: unknown): number {
  if (!axios.isAxiosError(err)) return 0;
  const seconds = Number(err.response?.headers?.['retry-after']);
  return Number.isFinite(seconds) && seconds > 0 ? Math.min(seconds * 1000, 8000) : 0;
}

/**
 * Each call is limited to REFRESH_TIMEOUT_MS and the waits before the second and third try are RETRY_DELAYS_MS: the worst case is about
 * 6 + 1.5 + 6 + 4 + 6 = 23.5 s, inside the 30 s the server allows for a repeated refresh token (a call whose answer was lost may already have
 * replaced it). Past that, only the next, later try risks the server treating the old token as a replay.
 */
export const REFRESH_TIMEOUT_MS = 6000;
export const RETRY_DELAYS_MS = [1500, 4000];

export interface RetryOptions {
  delays?: number[];
  sleep?: (ms: number) => Promise<void>;
  /** Called before each wait, so the screen can say "Reconnecting". */
  onRetry?: () => void;
}

/** Runs `run`; a temporary failure is tried again after each delay, any other failure is thrown at once. */
export async function retryTransient<T>(run: () => Promise<T>, opts: RetryOptions = {}): Promise<T> {
  const delays = opts.delays ?? RETRY_DELAYS_MS;
  const sleep = opts.sleep ?? ((ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms)));
  for (let attempt = 0; ; attempt++) {
    try {
      return await run();
    } catch (err) {
      if (!isTransientRefreshFailure(err) || attempt >= delays.length) throw err;
      opts.onRetry?.();
      await sleep(Math.max(delays[attempt], retryAfterMs(err)));
    }
  }
}

/** When an access token stops working (its `exp`, in ms), read from the token itself. It is not a secret and nothing is trusted from it: null if unreadable. */
export function tokenExpiresAt(token: string | null): number | null {
  if (!token) return null;
  try {
    const payload = token.split('.')[1];
    const json = atob(payload.replace(/-/g, '+').replace(/_/g, '/'));
    const exp = Number(JSON.parse(json).exp);
    return Number.isFinite(exp) ? exp * 1000 : null;
  } catch {
    return null;
  }
}

/** True when there is no token, or it stops working within `marginMs`. */
export function needsRenewal(token: string | null, now = Date.now(), marginMs = 60_000): boolean {
  if (!token) return true;
  const exp = tokenExpiresAt(token);
  return exp !== null && exp - now < marginMs;
}

// What the screen shows: "reconnecting" while the session is being renewed after a temporary failure, or until it works again.
type Status = 'ok' | 'reconnecting';
let status: Status = 'ok';
const listeners = new Set<() => void>();
export const sessionStatus = {
  get: (): Status => status,
  set: (next: Status): void => {
    if (next === status) return;
    status = next;
    listeners.forEach((fn) => fn());
  },
  subscribe: (fn: () => void): (() => void) => {
    listeners.add(fn);
    return () => { listeners.delete(fn); };
  },
};

/**
 * Keeps a signed-in session fresh while the app is in view: a minute before the token stops working, when a hidden app is shown again
 * (an iPhone clears the app's memory in the background), and when the network comes back. `renew` must handle its own failures.
 */
export function startKeepAlive(opts: { getToken: () => string | null; renew: () => Promise<void> }): () => void {
  const check = () => {
    if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return;
    // also while "Reconnecting": a renewal that failed temporarily is tried again until it works
    if (needsRenewal(opts.getToken()) || status === 'reconnecting') void opts.renew();
  };
  const timer = setInterval(check, 30_000);
  document.addEventListener('visibilitychange', check);
  window.addEventListener('pageshow', check);
  window.addEventListener('online', check);
  return () => {
    clearInterval(timer);
    document.removeEventListener('visibilitychange', check);
    window.removeEventListener('pageshow', check);
    window.removeEventListener('online', check);
  };
}
