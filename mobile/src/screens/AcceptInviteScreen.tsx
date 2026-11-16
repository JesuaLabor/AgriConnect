import React, { useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { api } from '../api';
import { useAuth } from '../contexts/AuthContext';
import { Spinner } from '../components/Spinner';
import { PrivacyCheckbox } from '../components/PrivacyCheckbox';
import { TwoStepSheet } from '../components/auth/TwoStepSheet';
import { nextStep } from '../components/auth/twoStep';
import type { TwoStep } from '../components/auth/twoStep';

/** Where an invited farmer, buyer or supplier chooses their own password. */
export const AcceptInviteScreen: React.FC = () => {
  const [params] = useSearchParams();
  const token = params.get('token') || '';
  const navigate = useNavigate();
  const { startSession } = useAuth();
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [error, setError] = useState('');
  const [accepted, setAccepted] = useState(false);
  const [loading, setLoading] = useState(false);
  const [step, setStep] = useState<TwoStep | null>(null);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    if (password.length < 8) { setError('Your password must be at least 8 characters (staff accounts need 12).'); return; }
    if (password !== confirm) { setError('The two passwords do not match.'); return; }
    if (!accepted) { setError('Please read and accept the privacy notice to continue.'); return; }
    setLoading(true);
    try {
      const res = await api.acceptInvite(token, password, accepted);
      const next = nextStep(res);
      if (next) { setStep(next); return; }
      startSession(res);
      navigate('/dashboard', { replace: true });
    } catch (err: unknown) {
      const ex = err as { message?: string; response?: { data?: { error?: string } } };
      setError(ex.response?.data?.error || (ex.message === 'Network Error' ? 'Cannot reach server. Please try again.' : 'Something went wrong. Please try again.'));
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="auth-root">
      <div className="auth-header">
        <div className="auth-app-name">AgriConnect</div>
        <div className="auth-tagline">Your municipality created an account for you</div>
      </div>

      <form className="auth-card" onSubmit={submit} noValidate>
        <div className="auth-card-title">Set your password</div>
        <div className="auth-card-subtitle">Choose a password to finish setting up your account.</div>

        {!token && <div className="error-box">This invitation link is incomplete. Open the link from your invitation email again, or ask your municipality to resend it.</div>}
        {error && <div className="error-box">{error}</div>}

        <div className="field">
          <label className="label" htmlFor="invite-password">New password</label>
          <input id="invite-password" className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} placeholder="At least 8 characters (staff: 12)" autoComplete="new-password" />
        </div>
        <div className="field">
          <label className="label" htmlFor="invite-confirm">Confirm password</label>
          <input id="invite-confirm" className="input" type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="new-password" />
        </div>

        <PrivacyCheckbox id="invite-privacy" checked={accepted} onChange={setAccepted} />

        <button className="btn btn-primary" type="submit" disabled={loading || !token}>
          {loading ? <Spinner size={20} /> : 'Set password and sign in'}
        </button>

        <div className="link-row">
          Already set your password?{' '}
          <span className="link-accent" onClick={() => navigate('/login')}>Sign in</span>
        </div>
      </form>

      {step && <TwoStepSheet step={step} onClose={() => setStep(null)} onSession={(res) => { startSession(res); navigate('/dashboard', { replace: true }); }} />}
    </div>
  );
};
