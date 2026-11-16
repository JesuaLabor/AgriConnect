import React, { useState } from 'react';
import { MEMBER_MIN_PASSWORD, STAFF_MIN_PASSWORD } from '../utils/password';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import { api } from '../api';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import agriConnectLogo from '../assets/AgriConnect.png';
import { PrivacyCheckbox } from '../components/PrivacyCheckbox';
import { TwoStepDialog } from '../components/auth/TwoStepDialog';
import { nextStep } from '../components/auth/twoStep';
import type { TwoStep } from '../components/auth/twoStep';
import { PasswordInput } from '../components/PasswordInput';
import { usePageTitle } from '../utils/usePageTitle';

/** Where an invited person chooses their own password. Staff never see or type another person's password. */
export const AcceptInvitePage: React.FC = () => {
  usePageTitle('Set your password');
  const [params] = useSearchParams();
  const token = params.get('token') || '';
  const navigate = useNavigate();
  const { startSession } = useAuth();
  const { success, error: toastError } = useToast();

  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [busy, setBusy] = useState(false);
  const [accepted, setAccepted] = useState(false);
  const [problem, setProblem] = useState('');
  const [step, setStep] = useState<TwoStep | null>(null); // admins and some staff set up two-step sign-in right after choosing a password

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setProblem('');
    if (password.length < MEMBER_MIN_PASSWORD) {
      setProblem(`Your password must be at least ${MEMBER_MIN_PASSWORD} characters (staff accounts need ${STAFF_MIN_PASSWORD}).`);
      return;
    }
    if (password !== confirm) {
      setProblem('The two passwords do not match.');
      return;
    }
    if (!accepted) {
      setProblem('Please read and accept the privacy notice to continue.');
      return;
    }
    setBusy(true);
    try {
      const res = await api.acceptInvite(token, password, accepted);
      const next = nextStep(res);
      if (next) {
        setStep(next);
        return;
      }
      startSession(res);
      success('Welcome to AgriConnect', 'Your password is set and you are signed in.');
      navigate('/dashboard', { replace: true });
    } catch (err: any) {
      const msg = err?.response?.data?.error || 'Something went wrong. Please try again.';
      setProblem(msg);
      toastError('Could not set your password', msg);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="gradient-bg" style={{ minHeight: '100dvh', padding: '40px 16px', display: 'flex', justifyContent: 'center', alignItems: 'center' }}>
      <div className="glass-panel animate-fade-in" style={{ width: '100%', maxWidth: '440px', borderRadius: 'var(--radius-xl)', padding: '36px 28px' }}>
        <div style={{ textAlign: 'center', marginBottom: '20px' }}>
          <img src={agriConnectLogo} alt="AgriConnect" style={{ height: '48px', marginBottom: '10px' }} />
          <h1 style={{ fontSize: '22px', fontWeight: 800, color: 'var(--color-text)', margin: '0 0 6px 0' }}>Set your password</h1>
          <p style={{ fontSize: '14px', color: 'var(--color-text-muted)', margin: 0, lineHeight: 1.5 }}>
            Your municipality created an AgriConnect account for you. Choose a password to finish setting it up.
          </p>
        </div>

        {!token ? (
          <div role="alert" style={{ padding: '14px', borderRadius: '12px', background: '#FEF2F2', color: '#991B1B', border: '1px solid #FECACA', fontSize: '14px', fontWeight: 600 }}>
            This invitation link is incomplete. Open the link from your invitation email again, or ask your administrator to resend it.
          </div>
        ) : (
          <form onSubmit={submit} noValidate>
            <div className="form-group" style={{ marginBottom: '14px' }}>
              <label className="form-label" htmlFor="invite-password">New password</label>
              <PasswordInput id="invite-password" className="form-input" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} placeholder="At least 8 characters (staff: 12)" />
            </div>
            <div className="form-group" style={{ marginBottom: '14px' }}>
              <label className="form-label" htmlFor="invite-confirm">Confirm password</label>
              <PasswordInput id="invite-confirm" className="form-input" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
            </div>
            <PrivacyCheckbox id="invite-privacy" checked={accepted} onChange={setAccepted} />
            {problem && (
              <div role="alert" style={{ marginBottom: '14px', padding: '10px 12px', borderRadius: '10px', background: '#FEF2F2', color: '#991B1B', border: '1px solid #FECACA', fontSize: '13px', fontWeight: 600 }}>
                {problem}
              </div>
            )}
            <button type="submit" className="btn btn-primary btn-full" disabled={busy}>
              {busy ? 'Saving…' : 'Set password and sign in'}
            </button>
          </form>
        )}

        {step && (
          <TwoStepDialog
            step={step}
            onClose={() => setStep(null)}
            onSession={(res) => {
              startSession(res);
              success('Welcome to AgriConnect', 'Your password is set and you are signed in.');
              navigate('/dashboard', { replace: true });
            }}
          />
        )}

        <p style={{ textAlign: 'center', fontSize: '13px', color: 'var(--color-text-muted)', marginTop: '18px' }}>
          Already set your password? <Link to="/login" style={{ fontWeight: 700, color: 'var(--color-dark-green, #166534)' }}>Sign in</Link>
        </p>
      </div>
    </div>
  );
};
