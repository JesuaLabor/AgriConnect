import React, { createContext, useContext, useState, useEffect, useRef } from 'react';
import type { User, LoginPayload, RegisterPayload, AuthResponse } from '../types/auth';
import { api, getAccessToken, onAccessTokenChange, onConsentRequired, renewSession, setAccessToken, signOut } from '../api';
import { isTransientRefreshFailure, startKeepAlive } from '../utils/sessionRefresh';

interface AuthContextType {
  user: User | null;
  /** The in-memory access token (null when signed out). */
  token: string | null;
  loading: boolean;
  /** True when the app could not reach the server to restore a session on opening: the person is shown "Reconnecting", not the sign-in page. */
  reconnecting: boolean;
  /** Tries again to restore the session now. */
  retryRestore: () => void;
  /** Returns the answer: a session is started when it has a token; otherwise it names the next step (a code, or set-up) for the caller to show. */
  login: (payload: LoginPayload) => Promise<AuthResponse>;
  register: (payload: RegisterPayload) => Promise<{ token: string; user: User }>;
  /** Signs in with a response that already carries a token (for example after accepting an invitation). */
  startSession: (res: AuthResponse) => void;
  logout: () => void;
  refreshProfile: () => Promise<void>;
  /** Set when the session ended on its own (idle for too long, or ended elsewhere), so the sign-in page can say why. */
  endedReason: string | null;
}

const AuthContext = createContext<AuthContextType | undefined>(undefined);

/** Deletes cached API answers an older version of the app may have left in Cache Storage (the app's own precached files stay). */
async function forgetCachedAnswers(): Promise<void> {
  try {
    if ('caches' in window) await Promise.all((await caches.keys()).filter((k) => !k.startsWith('workbox-precache')).map((k) => caches.delete(k)));
  } catch { /* no Cache Storage */ }
}

/** The people who run a municipality (and the Platform Admin) are signed out after this long without touching the page. */
const IDLE_LIMIT_MS = 30 * 60 * 1000;
const isTeam = (u: User | null) => u?.role === 'super_admin' || u?.role === 'tenant_admin' || u?.role === 'lgu_staff';

export const AuthProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [user, setUser] = useState<User | null>(null);
  const [token, setToken] = useState<string | null>(null);
  const [loading, setLoading] = useState<boolean>(true);
  const [endedReason, setEndedReason] = useState<string | null>(null);
  const hadSession = useRef(false);

  const alive = useRef(true);
  const restoring = useRef(false);
  const [reconnecting, setReconnecting] = useState(false);

  // The access token is only in memory. When the app opens, the refresh token (cookie) buys one.
  // A temporary failure (no network yet, a server that is starting) is not "no session": the person sees "Reconnecting" and it is tried again.
  // `quiet` is an automatic try while "Reconnecting" is showing: the screen stays as it is until the try has an answer.
  const restore = (quiet = false) => {
    if (restoring.current) return;
    restoring.current = true;
    if (!quiet) {
      setReconnecting(false);
      setLoading(true);
    }
    api.refresh()
      .then((res) => { if (alive.current) { setReconnecting(false); setUser(res.user); hadSession.current = true; } })
      .catch((err) => { if (alive.current && isTransientRefreshFailure(err)) setReconnecting(true); /* otherwise no valid session: the sign-in page */ })
      .finally(() => { restoring.current = false; if (alive.current) setLoading(false); });
  };
  useEffect(() => {
    alive.current = true;
    restore();
    return () => { alive.current = false; };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps -- once, when the app opens

  // While "Reconnecting", try again by itself every 15 s while the app is in view, when it is shown again and when the network returns.
  useEffect(() => {
    if (!reconnecting) return undefined;
    const again = () => { if (document.visibilityState !== 'hidden') restore(true); };
    const timer = setInterval(again, 15_000);
    document.addEventListener('visibilitychange', again);
    window.addEventListener('online', again);
    return () => { clearInterval(timer); document.removeEventListener('visibilitychange', again); window.removeEventListener('online', again); };
  }, [reconnecting]); // eslint-disable-line react-hooks/exhaustive-deps

  // Signed in: renew the token a minute before it stops working, and when the app is shown again or the network returns.
  useEffect(() => {
    if (!user) return undefined;
    return startKeepAlive({ getToken: getAccessToken, renew: renewSession });
  }, [user?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  // Follow the token: a silent refresh updates it; losing it (the refresh failed) signs the person out.
  useEffect(() => onAccessTokenChange((t) => {
    setToken(t);
    if (!t && hadSession.current) {
      hadSession.current = false;
      setUser(null);
      setEndedReason('Your session ended. Please sign in again.');
    }
  }), []);

  const fetchProfile = async () => {
    try {
      setUser(await api.getProfile());
    } catch (err) {
      console.error('Failed to fetch profile:', err);
    }
  };

  // A changed privacy notice makes the server refuse calls: reload the account so the consent page shows.
  useEffect(() => onConsentRequired(() => void fetchProfile()), []); // eslint-disable-line react-hooks/exhaustive-deps

  const handleStartSession = (res: AuthResponse) => {
    hadSession.current = true;
    setEndedReason(null);
    setAccessToken(res.token);
    setUser(res.user);
  };

  const handleLogin = async (payload: LoginPayload) => {
    const res = await api.login(payload);
    if (res.token) handleStartSession(res);
    return res;
  };

  const handleRegister = async (payload: RegisterPayload) => {
    const res = await api.register(payload);
    if (res.token) handleStartSession(res);
    return res;
  };

  const handleLogout = (reason?: string) => {
    hadSession.current = false;
    void signOut().then(forgetCachedAnswers);
    setUser(null);
    setToken(null);
    setEndedReason(reason ?? null);
  };

  // Staff and admins: 30 minutes without a click, key press or scroll ends the session.
  useEffect(() => {
    if (!isTeam(user)) return undefined;
    let timer = window.setTimeout(() => handleLogout('You were signed out after 30 minutes without activity.'), IDLE_LIMIT_MS);
    const reset = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => handleLogout('You were signed out after 30 minutes without activity.'), IDLE_LIMIT_MS);
    };
    const events = ['pointerdown', 'keydown', 'scroll', 'touchstart'] as const;
    events.forEach((e) => window.addEventListener(e, reset, { passive: true }));
    return () => {
      window.clearTimeout(timer);
      events.forEach((e) => window.removeEventListener(e, reset));
    };
  }, [user?.id, user?.role]); // eslint-disable-line react-hooks/exhaustive-deps -- handleLogout only touches state setters and a stable call

  return (
    <AuthContext.Provider
      value={{
        user,
        token,
        loading,
        reconnecting,
        retryRestore: () => restore(),
        login: handleLogin,
        register: handleRegister,
        startSession: handleStartSession,
        logout: () => handleLogout(),
        refreshProfile: fetchProfile,
        endedReason,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
};

// eslint-disable-next-line react/only-export-components -- reviewed: exported next to the component that uses it
export const useAuth = () => {
  const context = useContext(AuthContext);
  if (!context) {
    throw new Error('useAuth must be used within an AuthProvider');
  }
  return context;
};
