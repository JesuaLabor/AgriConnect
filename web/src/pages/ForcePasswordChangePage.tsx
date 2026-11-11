import React, { useState } from 'react';
import { api } from '../api';
import { useAuth } from '../contexts/AuthContext';
import agriConnectLogo from '../assets/AgriConnect.png';
import { PasswordInput } from '../components/PasswordInput';
import { usePageTitle } from '../utils/usePageTitle';

/** Shown instead of the app while an account whose password someone else knows (the first Platform Admin) has not chosen its own. */
export const ForcePasswordChangePage: React.FC = () => {
  usePageTitle('Choose a new password');
  const { refreshProfile, logout } = useAuth();
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [confirm, setConfirm] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setProblem('');
    if (next.length < 12) { setProblem('Your new password must be at least 12 characters.'); return; }
    if (next !== confirm) { setProblem('The two passwords do not match.'); return; }
    setBusy(true);
    try {
      await api.changePassword(current, next);
      await refreshProfile();
    } catch (err: any) {
      setProblem(err?.response?.data?.error || 'Could not change the password. Please try again.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <main className="gradient-bg" style={{ minHeight: '100dvh', padding: '40px 16px', display: 'flex', justifyContent: 'center', alignItems: 'center' }}>
      <div className="glass-panel" style={{ width: '100%', maxWidth: 440, borderRadius: 'var(--radius-xl)', padding: '36px 28px' }}>
        <div style={{ textAlign: 'center', marginBottom: 20 }}>
          <img src={agriConnectLogo} alt="AgriConnect" style={{ height: 48, marginBottom: 10 }} />
          <h1 style={{ fontSize: 22, fontWeight: 800, margin: '0 0 6px' }}>Choose your own password</h1>
          <p style={{ fontSize: 14, margin: 0, lineHeight: 1.5 }}>The password this account started with was set up by someone else. Choose one only you know to continue.</p>
        </div>
        <form onSubmit={submit} noValidate>
          <div className="form-group" style={{ marginBottom: 14 }}>
            <label className="form-label" htmlFor="force-current">Current password</label>
            <PasswordInput id="force-current" className="form-input" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} />
          </div>
          <div className="form-group" style={{ marginBottom: 14 }}>
            <label className="form-label" htmlFor="force-new">New password</label>
            <PasswordInput id="force-new" className="form-input" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} placeholder="At least 12 characters" />
          </div>
          <div className="form-group" style={{ marginBottom: 14 }}>
            <label className="form-label" htmlFor="force-confirm">Confirm new password</label>
            <PasswordInput id="force-confirm" className="form-input" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
          </div>
          {problem && <div role="alert" style={{ marginBottom: 14, padding: '10px 12px', borderRadius: 10, background: '#FEF2F2', color: '#991B1B', border: '1px solid #FECACA', fontSize: 13, fontWeight: 600 }}>{problem}</div>}
          <button type="submit" className="btn btn-primary btn-full" disabled={busy}>{busy ? 'Saving…' : 'Save my password'}</button>
          <button type="button" className="btn btn-secondary btn-full" style={{ marginTop: 10 }} onClick={logout}>Sign out</button>
        </form>
      </div>
    </main>
  );
};
