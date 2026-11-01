import React, { useEffect, useState } from 'react';
import { api } from '../../api';
import { Spinner } from '../Spinner';
import { Sheet } from '../community/Sheet';
import type { AuthResponse, MfaSetup } from '../../types/auth';
import type { TwoStep } from './twoStep';

const errorOf = (err: unknown, fallback: string): string => (err as { response?: { data?: { error?: string } } })?.response?.data?.error || fallback;
const clean = (s: string): string => s.replace(/\s+/g, '');

const Challenge: React.FC<{ challengeToken: string; onSession: (res: AuthResponse) => void; onClose: () => void }> = ({ challengeToken, onSession, onClose }) => {
  const [recovery, setRecovery] = useState(false);
  const [value, setValue] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!value.trim()) { setProblem(recovery ? 'Enter one of your recovery codes.' : 'Enter the 6-digit code from your authenticator app.'); return; }
    setBusy(true);
    setProblem('');
    try {
      onSession(await api.mfaVerify(challengeToken, recovery ? { recoveryCode: value.trim() } : { code: clean(value) }));
    } catch (err) {
      setProblem(errorOf(err, 'Could not check the code. Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Sheet title="Two-step sign-in" onClose={onClose}>
      <form onSubmit={submit} noValidate>
        <div className="auth-card-subtitle">{recovery ? 'Enter one of the recovery codes you saved.' : 'Enter the 6-digit code from your authenticator app.'}</div>
        {problem && <div className="error-box" role="alert">{problem}</div>}
        <div className="field">
          <label className="label" htmlFor="two-step-code">{recovery ? 'Recovery code' : 'Authentication code'}</label>
          <input id="two-step-code" className="input" value={value} onChange={(e) => setValue(e.target.value)} inputMode={recovery ? 'text' : 'numeric'} autoComplete="one-time-code" maxLength={recovery ? 20 : 7} placeholder={recovery ? 'xxxxx-xxxxx' : '123456'} autoFocus />
        </div>
        <button className="btn btn-primary" type="submit" disabled={busy}>{busy ? <Spinner size={20} /> : 'Verify and sign in'}</button>
        <button className="btn btn-secondary" type="button" onClick={() => { setRecovery(!recovery); setValue(''); setProblem(''); }}>
          {recovery ? 'Use my authenticator app instead' : 'I lost my device: use a recovery code'}
        </button>
      </form>
    </Sheet>
  );
};

const Enroll: React.FC<{ enrollmentToken: string; onSession: (res: AuthResponse) => void; onClose: () => void }> = ({ enrollmentToken, onSession, onClose }) => {
  const [setup, setSetup] = useState<MfaSetup | null>(null);
  const [code, setCode] = useState('');
  const [codes, setCodes] = useState<string[] | null>(null);
  const [session, setSession] = useState<AuthResponse | undefined>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  useEffect(() => {
    let cancelled = false;
    api.mfaSetup(enrollmentToken).then((s) => { if (!cancelled) setSetup(s); }).catch((err) => { if (!cancelled) setProblem(errorOf(err, 'Could not start the set-up. Please try again.')); });
    return () => { cancelled = true; };
  }, [enrollmentToken]);

  const confirm = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!clean(code)) { setProblem('Enter the 6-digit code your authenticator app shows.'); return; }
    setBusy(true);
    setProblem('');
    try {
      const res = await api.mfaEnable(clean(code), enrollmentToken);
      setSession(res.session);
      setCodes(res.recoveryCodes);
    } catch (err) {
      setProblem(errorOf(err, 'Could not check the code. Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  if (codes) {
    return (
      <Sheet title="Save your recovery codes" onClose={() => (session ? onSession(session) : onClose())}>
        <div className="auth-card-subtitle">Each code works once if you lose your phone. They are shown only now.</div>
        <ul aria-label="Recovery codes" style={{ listStyle: 'none', padding: 0, margin: '0 0 16px', display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8, fontFamily: 'monospace', fontSize: 16 }}>
          {codes.map((c) => <li key={c}>{c}</li>)}
        </ul>
        <button className="btn btn-primary" type="button" onClick={() => (session ? onSession(session) : onClose())}>I saved them, continue</button>
      </Sheet>
    );
  }

  return (
    <Sheet title="Set up two-step sign-in" onClose={onClose}>
      <form onSubmit={confirm} noValidate>
        <div className="auth-card-subtitle">Your role requires it. Install an authenticator app, scan this code or type the key, then enter the 6-digit code.</div>
        {setup ? (
          <div style={{ textAlign: 'center', marginBottom: 12 }}>
            <img src={setup.qrCode} alt="QR code to add AgriConnect to your authenticator app" width={180} height={180} />
            <div style={{ fontSize: 13, marginTop: 6 }}>Key: <code style={{ wordBreak: 'break-all' }}>{setup.secret}</code></div>
          </div>
        ) : !problem && <Spinner size={24} />}
        {problem && <div className="error-box" role="alert">{problem}</div>}
        <div className="field">
          <label className="label" htmlFor="two-step-enroll-code">Authentication code</label>
          <input id="two-step-enroll-code" className="input" value={code} onChange={(e) => setCode(e.target.value)} inputMode="numeric" autoComplete="one-time-code" maxLength={7} placeholder="123456" />
        </div>
        <button className="btn btn-primary" type="submit" disabled={busy || !setup}>{busy ? <Spinner size={20} /> : 'Turn on'}</button>
      </form>
    </Sheet>
  );
};

/** The sheet for a pending second step of signing in. onSession receives the finished session. */
export const TwoStepSheet: React.FC<{ step: TwoStep; onSession: (res: AuthResponse) => void; onClose: () => void }> = ({ step, onSession, onClose }) =>
  step.kind === 'challenge'
    ? <Challenge challengeToken={step.challengeToken} onSession={onSession} onClose={onClose} />
    : <Enroll enrollmentToken={step.enrollmentToken} onSession={onSession} onClose={onClose} />;
