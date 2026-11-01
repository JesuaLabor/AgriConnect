import React, { createContext, useContext, useState, useEffect } from 'react';
import type { User, LoginPayload, RegisterPayload, AuthResponse } from '../types/auth';
import { api } from '../api';

interface AuthContextType {
  user: User | null;
  token: string | null;
  loading: boolean;
  /** Returns the answer: a session is started when it has a token; otherwise it names the next step (a code, or set-up) for the caller to show. */
  login: (payload: LoginPayload) => Promise<AuthResponse>;
  register: (payload: RegisterPayload) => Promise<{ token: string; user: User }>;
  /** Signs in with a response that already carries a token (for example after accepting an invitation). */
  startSession: (res: AuthResponse) => void;
  logout: () => void;
  refreshProfile: () => Promise<void>;
}

const AuthContext = createContext<AuthContextType | undefined>(undefined);

export const AuthProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [user, setUser] = useState<User | null>(null);
  const [token, setToken] = useState<string | null>(localStorage.getItem('agriconnect_token'));
  const [loading, setLoading] = useState<boolean>(true);

  const fetchProfile = async () => {
    try {
      const profile = await api.getProfile();
      setUser(profile);
    } catch (err) {
      console.error('Failed to fetch profile:', err);
      // Clear token if invalid
      localStorage.removeItem('agriconnect_token');
      setToken(null);
      setUser(null);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (token) {
      fetchProfile();
    } else {
      setLoading(false);
    }
  }, [token]);

  const handleLogin = async (payload: LoginPayload) => {
    const res = await api.login(payload);
    if (res.token) handleStartSession(res);
    return res;
  };

  const handleRegister = async (payload: RegisterPayload) => {
    const res = await api.register(payload);
    if (res.token) {
      localStorage.setItem('agriconnect_token', res.token);
      setToken(res.token);
      setUser(res.user);
    }
    return res;
  };

  const handleStartSession = (res: AuthResponse) => {
    localStorage.setItem('agriconnect_token', res.token);
    setToken(res.token);
    setUser(res.user);
  };

  const handleLogout = () => {
    localStorage.removeItem('agriconnect_token');
    setToken(null);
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
        startSession: handleStartSession,
        logout: handleLogout,
        refreshProfile: fetchProfile,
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
