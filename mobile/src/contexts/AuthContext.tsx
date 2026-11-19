import React, { createContext, useContext, useState, useEffect, useRef } from 'react';
import type { User, LoginPayload, RegisterPayload, AuthResponse } from '../types/auth';
import { api, getToken, onConsentRequired, onTokenChange, renewSession, signOut } from '../api';
import { isTransientRefreshFailure, startKeepAlive } from '../utils/sessionRefresh';
import { prefetchOwnArea } from '../api/location';
import { adoptUser, clearUserData } from '../db/userData';
import { forgetThisDevice } from '../api/push';

/** Sent when a person has signed in, so the offline queue they left behind is sent now. */
export const SIGNED_IN_EVENT = 'agriconnect:signed-in';

interface AuthContextType {
  user: User | null;
  token: string | null;
  loading: boolean;
  /** True when the app could not reach the server to restore a session on opening: the person is shown "Reconnecting", not the sign-in screen. */
  reconnecting: boolean;
  /** Tries again to restore the session now. */
  retryRestore: () => void;
  /** Returns the answer: a session is started when it has a token; otherwise it names the next step (a code, or set-up) for the caller to show. */
  login: (payload: LoginPayload) => Promise<AuthResponse>;
  register: (payload: RegisterPayload) => Promise<{ token: string; user: User }>;
  /** Signs in with a response that already carries a token (after accepting an invitation). */
  startSession: (res: AuthResponse) => void;
  logout: () => void;
  refreshProfile: () => Promise<void>;
  /** Set when the session ended on its own, so the sign-in screen can say why. */
  endedReason: string | null;
}

const AuthContext = createContext<AuthContextType | undefined>(undefined);

export const AuthProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [user, setUser] = useState<User | null>(null);
  const [token, setTokenState] = useState<string | null>(null);
  const [loading, setLoading] = useState<boolean>(true); // true until the refresh cookie has been tried
  const [endedReason, setEndedReason] = useState<string | null>(null);
  const hadSession = useRef(false);

  const begin = (res: AuthResponse) => {
    hadSession.current = true;
    setEndedReason(null);
    setUser(res.user);
    void adoptUser(res.user.id).then(() => window.dispatchEvent(new Event(SIGNED_IN_EVENT)));
  };

  const alive = useRef(true);
  const restoring = useRef(false);
  const [reconnecting, setReconnecting] = useState(false);

  // The access token is only in memory. When the app opens, the refresh token (cookie, or secure storage in the Android app) buys one.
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
      .then((res) => { if (alive.current) { setReconnecting(false); begin(res); } })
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
    return startKeepAlive({ getToken, renew: renewSession });
  }, [user?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  // Follow the token: a silent refresh updates it; losing it (the refresh failed) signs the person out but keeps their queued offline work.
  useEffect(() => onTokenChange((t) => {
    setTokenState(t);
    if (!t && hadSession.current) {
      hadSession.current = false;
      setUser(null);
      setEndedReason('Your session ended. Please sign in again.');
    }
  }), []);

  // Keep the lists of the person's own area on the device, so the profile and registration pickers work offline.
  useEffect(() => {
    if (user) prefetchOwnArea(user);
  }, [user?.id, user?.municipalityCode]); // eslint-disable-line react-hooks/exhaustive-deps

  const fetchProfile = async () => {
    try {
      setUser(await api.getProfile());
    } catch {
      /* a refresh failure already signed the person out */
    }
  };

  // A changed privacy notice makes the server refuse calls: reload the account so the consent page shows.
  useEffect(() => onConsentRequired(() => void fetchProfile()), []); // eslint-disable-line react-hooks/exhaustive-deps

  const handleLogin = async (payload: LoginPayload) => {
    const res = await api.login(payload);
    if (res.token) begin(res);
    return res;
  };

  const handleRegister = async (payload: RegisterPayload) => {
    const res = await api.register(payload);
    if (res.token) begin(res);
    return res;
  };

  // Signing out is deliberate: this phone stops notifying the person, the session ends on the server, and everything this person left on the
  // phone is erased. The sign-in screen appears when that is done (it takes milliseconds; each step is bounded, so a bad connection never holds
  // the person back for long), and at once when the phone is offline (the steps then finish in the background).
  const logout = () => {
    hadSession.current = false;
    const resetScreen = () => { setUser(null); setTokenState(null); setEndedReason(null); };
    const finish = async () => {
      await forgetThisDevice();
      await Promise.race([signOut(), new Promise<void>((r) => setTimeout(r, 4000))]);
      await clearUserData();
    };
    if (!navigator.onLine) { resetScreen(); void finish(); return; }
    void finish().finally(resetScreen);
  };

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
        startSession: begin,
        logout,
        refreshProfile: fetchProfile,
        endedReason,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
};

// eslint-disable-next-line react-refresh/only-export-components
export const useAuth = () => {
  const context = useContext(AuthContext);
  if (!context) throw new Error('useAuth must be used within an AuthProvider');
  return context;
};
