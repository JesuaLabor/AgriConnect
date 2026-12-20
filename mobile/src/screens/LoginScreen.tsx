import React, { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '../contexts/AuthContext';
import { Spinner } from '../components/Spinner';
import { Icon } from '../components/Icon';
import { Sheet } from '../components/Sheet';
import { api } from '../api';
import { TwoStepSheet } from '../components/auth/TwoStepSheet';
import { nextStep } from '../components/auth/twoStep';
import type { TwoStep } from '../components/auth/twoStep';

export const LoginScreen: React.FC = () => {
  const { login, startSession, endedReason } = useAuth();
  const navigate = useNavigate();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [showPw, setShowPw] = useState(false);
  const [forgot, setForgot] = useState(false);
  const [resetEmail, setResetEmail] = useState('');
  const [resetMsg, setResetMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [resetBusy, setResetBusy] = useState(false);

  const sendReset = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!resetEmail.includes('@')) { setResetMsg({ ok: false, text: 'Enter the e-mail address of your account.' }); return; }
    setResetBusy(true); setResetMsg(null);
    try { await api.forgotPassword(resetEmail.trim()); setResetMsg({ ok: true, text: 'If that e-mail has an account, we sent a link to reset the password. Check your inbox.' }); }
    catch (err: any) { setResetMsg({ ok: false, text: err.response?.data?.error || 'No internet, or the server is busy. Try again in a moment.' }); }
    finally { setResetBusy(false); }
  };
  const [step, setStep] = useState<TwoStep | null>(null); // the second sign-in step, when the account needs one

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!email || !password) { setError('Please fill in all fields.'); return; }
    setError('');
    setLoading(true);
    try {
      const next = nextStep(await login({ email, password }));
      if (next) setStep(next);
    } catch (err: unknown) {
      const e = err as { code?: string; message?: string; response?: { data?: { error?: string } } };
      if (e.code === 'ECONNABORTED' || e.message === 'Network Error' || !e.response) {
        setError('No internet. Check your connection and try again.');
      } else {
        setError(e.response?.data?.error || 'Login failed. Check your credentials and try again.');
      }
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="auth-root">
      <div className="auth-header">
        <div className="auth-logo-mark"><Icon name="crop" /></div>
        <div className="auth-app-name">AgriConnect</div>
        <div className="auth-tagline">
          Connecting farmers, buyers, and suppliers across the Philippines
        </div>
      </div>

      <form className="auth-card" onSubmit={handleLogin} noValidate>
        <div className="auth-card-title">Welcome back</div>
        <div className="auth-card-subtitle">Sign in to your account</div>

        {endedReason && !error && <div className="error-box" role="status">{endedReason}</div>}
        {error && <div className="error-box">{error}</div>}

        <div className="field">
          <label className="label" htmlFor="login-email">Email address</label>
          <input
            id="login-email"
            className="input"
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder="farmer@agri.com"
            autoComplete="email"
            required
          />
        </div>

        <div className="field">
          <label className="label" htmlFor="login-password">Password</label>
          <div className="pw-row">
          <input
            id="login-password"
            className="input"
            type={showPw ? 'text' : 'password'}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder="••••••••"
            autoComplete="current-password"
            required
          />
          <button type="button" className="pw-toggle" aria-pressed={showPw} aria-label={showPw ? 'Hide password' : 'Show password'} onClick={() => setShowPw((v) => !v)}>{showPw ? 'Hide' : 'Show'}</button>
          </div>
        </div>
        <div style={{ textAlign: 'right', marginBottom: 8 }}>
          <button type="button" className="text-link" onClick={() => { setResetEmail(email); setResetMsg(null); setForgot(true); }}>Forgot password?</button>
        </div>

        <button className="btn btn-primary" type="submit" disabled={loading}>
          {loading ? <Spinner size={20} /> : 'Sign in'}
        </button>

        <div className="link-row">
          New to AgriConnect?{' '}
          <span className="link-accent" onClick={() => navigate('/register')}>
            Create an account
          </span>
        </div>
      </form>

      {forgot && (
        <Sheet title="Reset your password" onClose={() => setForgot(false)}>
          <form onSubmit={sendReset} style={{ padding: '0 16px 16px' }} noValidate>
            <div className="field">
              <label className="label" htmlFor="reset-email">Email address</label>
              <input id="reset-email" className="input" type="email" autoComplete="email" value={resetEmail} onChange={(e) => setResetEmail(e.target.value)} />
            </div>
            <div role="status" aria-live="polite">{resetMsg && <div className={resetMsg.ok ? 'success-box' : 'error-box'}>{resetMsg.text}</div>}</div>
            <button className="btn btn-primary" type="submit" disabled={resetBusy}>{resetBusy ? <Spinner size={20} /> : 'Send reset link'}</button>
          </form>
        </Sheet>
      )}

      {step && <TwoStepSheet step={step} onClose={() => setStep(null)} onSession={(res) => { startSession(res); navigate('/dashboard', { replace: true }); }} />}

      <div className="auth-footer">AgriConnect · Department of Agriculture Partnership</div>
    </div>
  );
};
