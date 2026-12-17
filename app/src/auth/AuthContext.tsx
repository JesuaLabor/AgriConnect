import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import { authApi, isTransient, onTokenChange, refreshSession, type SessionUser } from '@/api/client';

type Phase = 'loading' | 'signedOut' | 'reconnecting' | 'signedIn';
export type SignInResult = 'ok' | { mfa: string } | 'enrollment';
interface Auth { phase: Phase; user: SessionUser | null; signIn: (email: string, password: string) => Promise<SignInResult>; verifyCode: (challenge: string, code: string, recovery: boolean) => Promise<void>; signOut: () => Promise<void>; retry: () => void }
const Ctx = createContext<Auth | null>(null);
export const useAuth = () => { const c = useContext(Ctx); if (!c) throw new Error('useAuth outside AuthProvider'); return c; };

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [phase, setPhase] = useState<Phase>('loading');
  const [user, setUser] = useState<SessionUser | null>(null);

  // Opening the app: a stored refresh token signs the person back in. A temporary failure keeps the session and shows "reconnecting", never the sign-in page.
  const open = useCallback(async (): Promise<{ phase: Phase; user: SessionUser | null }> => {
    if (!(await authApi.hasStoredSession())) return { phase: 'signedOut', user: null };
    try { return { phase: 'signedIn', user: (await refreshSession()).user }; }
    catch (e) { return { phase: isTransient(e) ? 'reconnecting' : 'signedOut', user: null }; }
  }, []);
  const apply = useCallback((r: { phase: Phase; user: SessionUser | null }) => { setUser(r.user); setPhase(r.phase); }, []);
  useEffect(() => { void open().then(apply); }, [open, apply]);
  useEffect(() => onTokenChange((t) => { if (!t) { setUser(null); setPhase('signedOut'); } }), []);

  const value = useMemo<Auth>(() => ({
    phase, user,
    retry: () => { setPhase('loading'); void open().then(apply); },
    signIn: async (email, password) => {
      const r = await authApi.login(email.trim(), password);
      if (r.mfaRequired && r.challengeToken) return { mfa: r.challengeToken };
      if (r.enrollmentRequired) return 'enrollment'; // setting up two-step sign-in is done on the website for now
      setUser(r.user); setPhase('signedIn'); return 'ok';
    },
    verifyCode: async (challenge, code, recovery) => {
      const r = await authApi.mfaVerify(challenge, recovery ? { recoveryCode: code.trim() } : { code: code.trim() });
      setUser(r.user); setPhase('signedIn');
    },
    signOut: async () => { await authApi.signOut(); },
  }), [phase, user, open, apply]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}
