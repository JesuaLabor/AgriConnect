import React, { createContext, useContext, useState, useEffect, useRef } from 'react';
import type { User, LoginPayload, RegisterPayload, AuthResponse } from '../types/auth';
import { api, onAccessTokenChange, setAccessToken, signOut } from '../api';

interface AuthContextType {
  user: User | null;
  /** The in-memory access token (null when signed out). */
  token: string | null;
  loading: boolean;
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

  // The access token is only in memory. When the page opens, the refresh cookie (if any) buys one, which is also how a reload keeps you signed in.
  useEffect(() => {
    let cancelled = false;
    api.refresh()
      .then((res) => { if (!cancelled) { setUser(res.user); hadSession.current = true; } })
      .catch(() => { /* no valid session: the sign-in page */ })
      .finally(() => { if (!cancelled) setLoading(false); });
    return () => { cancelled = true; };
  }, []);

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
