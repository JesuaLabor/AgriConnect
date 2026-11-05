import React, { createContext, useContext, useState, useEffect, useRef } from 'react';
import type { User, LoginPayload, RegisterPayload, AuthResponse } from '../types/auth';
import { api, onTokenChange, signOut } from '../api';
import { prefetchOwnArea } from '../api/location';
import { adoptUser, clearUserData } from '../db/userData';
import { forgetThisDevice } from '../api/push';

/** Sent when a person has signed in, so the offline queue they left behind is sent now. */
export const SIGNED_IN_EVENT = 'agriconnect:signed-in';

interface AuthContextType {
  user: User | null;
  token: string | null;
  loading: boolean;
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

  // The access token is only in memory. When the app opens, the refresh token (cookie, or secure storage in the Android app) buys one.
  useEffect(() => {
    let cancelled = false;
    api.refresh()
      .then((res) => { if (!cancelled) begin(res); })
      .catch(() => { /* no valid session: the sign-in screen. Offline work stays until somebody signs in. */ })
      .finally(() => { if (!cancelled) setLoading(false); });
    return () => { cancelled = true; };
  }, []);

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

  // Signing out is deliberate: the session ends on the server, and everything this person left on the phone is erased.
  const logout = () => {
    hadSession.current = false;
    setUser(null);
    setTokenState(null);
    setEndedReason(null);
    // This phone stops notifying the person first (a shared phone must not keep alerting the last person), then the session ends.
    void forgetThisDevice().then(signOut).then(clearUserData);
  };

  return (
    <AuthContext.Provider
      value={{
        user,
        token,
        loading,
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
