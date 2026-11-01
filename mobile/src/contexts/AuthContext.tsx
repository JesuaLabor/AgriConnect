import React, { createContext, useContext, useState, useEffect } from 'react';
import type { User, LoginPayload, RegisterPayload, AuthResponse } from '../types/auth';
import { api, setToken } from '../api';
import { prefetchOwnArea } from '../api/location';

const TOKEN_KEY = 'agriconnect_token';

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
}

const AuthContext = createContext<AuthContextType | undefined>(undefined);

export const AuthProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [user, setUser] = useState<User | null>(null);
  const [token, setTokenState] = useState<string | null>(null);
  const [loading, setLoading] = useState<boolean>(true); // true until we check localStorage

  // On mount, restore token from localStorage and re-fetch profile
  useEffect(() => {
    const stored = localStorage.getItem(TOKEN_KEY);
    if (stored) {
      setToken(stored);
      setTokenState(stored);
      api.getProfile()
        .then((profile) => setUser(profile))
        .catch(() => {
          // Token expired or invalid — clear it
          localStorage.removeItem(TOKEN_KEY);
          setToken(null);
          setTokenState(null);
        })
        .finally(() => setLoading(false));
    } else {
      setLoading(false);
    }
  }, []);

  // Keep the lists of the person's own area on the device, so the profile and registration pickers work offline.
  useEffect(() => {
    if (user) prefetchOwnArea(user);
  }, [user?.id, user?.municipalityCode]); // eslint-disable-line react-hooks/exhaustive-deps

  const persistToken = (t: string) => {
    localStorage.setItem(TOKEN_KEY, t);
    setToken(t);
    setTokenState(t);
  };

  const fetchProfile = async () => {
    try {
      const profile = await api.getProfile();
      setUser(profile);
    } catch {
      logout();
    }
  };

  const handleLogin = async (payload: LoginPayload) => {
    const res = await api.login(payload);
    if (res.token) {
      persistToken(res.token);
      setUser(res.user);
    }
    return res;
  };

  const handleRegister = async (payload: RegisterPayload) => {
    const res = await api.register(payload);
    if (res.token) {
      persistToken(res.token);
      setUser(res.user);
    }
    return res;
  };

  const logout = () => {
    localStorage.removeItem(TOKEN_KEY);
    setToken(null);
    setTokenState(null);
    setUser(null);
  };

  return (
    <AuthContext.Provider
      value={{
        user,
        token,
        loading,
        login: handleLogin,
        register: handleRegister,
        startSession: (res: AuthResponse) => {
          persistToken(res.token);
          setUser(res.user);
        },
        logout,
        refreshProfile: fetchProfile,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
};

export const useAuth = () => {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error('useAuth must be used within an AuthProvider');
  return ctx;
};
