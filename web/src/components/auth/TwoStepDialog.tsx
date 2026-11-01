import React, { useEffect, useState } from 'react';
import { api } from '../../api';
import { FormField, Modal } from '../tenant/TenantUi';
import type { AuthResponse, MfaSetup } from '../../types/auth';
import type { TwoStep } from './twoStep';

const errorOf = (err: any, fallback: string): string => err?.response?.data?.error || fallback;

/** The codes of an authenticator app are 6 digits; people often type a space in the middle. */
const clean = (s: string): string => s.replace(/\s+/g, '');

/** Second sign-in step: the code from the authenticator app, or one recovery code. */
const Challenge: React.FC<{ challengeToken: string; onSession: (res: AuthResponse) => void; onClose: () => void }> = ({ challengeToken, onSession, onClose }) => {
  const [recovery, setRecovery] = useState(false);
  const [value, setValue] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!value.trim()) {
      setProblem(recovery ? 'Enter one of your recovery codes.' : 'Enter the 6-digit code from your authenticator app.');
      return;
    }
    setBusy(true);
    setProblem('');
    try {
      onSession(await api.mfaVerify(challengeToken, recovery ? { recoveryCode: value.trim() } : { code: clean(value) }));
    } catch (err: any) {
      setProblem(errorOf(err, 'Could not check the code. Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title="Two-step sign-in"
      subtitle={recovery ? 'Enter one of the recovery codes you saved.' : 'Enter the 6-digit code from your authenticator app.'}
      onClose={onClose}
      width={440}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="two-step-form" className="btn btn-primary" disabled={busy}>{busy ? 'Checking…' : 'Verify and sign in'}</button>
        </>
      )}
    >
      <form id="two-step-form" onSubmit={submit} noValidate>
        <FormField label={recovery ? 'Recovery code' : 'Authentication code'} htmlFor="two-step-code" error={problem}>
          <input
            id="two-step-code"
            className="form-input"
            value={value}
            onChange={(e) => setValue(e.target.value)}
            inputMode={recovery ? 'text' : 'numeric'}
            autoComplete="one-time-code"
            maxLength={recovery ? 20 : 7}
            placeholder={recovery ? 'xxxxx-xxxxx' : '123456'}
            aria-invalid={problem ? true : undefined}
            aria-describedby={problem ? 'two-step-code-err' : undefined}
          />
        </FormField>
        <button type="button" className="btn btn-link" onClick={() => { setRecovery(!recovery); setValue(''); setProblem(''); }}>
          {recovery ? 'Use my authenticator app instead' : 'I lost my device: use a recovery code'}
        </button>
      </form>
    </Modal>
  );
};

/** Setting two-step sign-in up: scan or type the secret, confirm with a code, then save the recovery codes. */
const Enroll: React.FC<{ enrollmentToken?: string; required?: boolean; onDone: (session?: AuthResponse) => void; onClose: () => void }> = ({ enrollmentToken, required, onDone, onClose }) => {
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
    if (!clean(code)) {
      setProblem('Enter the 6-digit code your authenticator app shows.');
      return;
    }
    setBusy(true);
    setProblem('');
    try {
      const res = await api.mfaEnable(clean(code), enrollmentToken);
      setSession(res.session);
      setCodes(res.recoveryCodes);
    } catch (err: any) {
      setProblem(errorOf(err, 'Could not check the code. Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  if (codes) {
    return (
      <Modal
        title="Save your recovery codes"
        subtitle="Each code works once if you lose your phone. They are shown only now."
        onClose={() => onDone(session)}
        width={460}
        footer={<button type="button" className="btn btn-primary" onClick={() => onDone(session)}>I saved them, continue</button>}
      >
        <ul aria-label="Recovery codes" style={{ listStyle: 'none', padding: 0, margin: 0, display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8, fontFamily: 'monospace', fontSize: 16 }}>
          {codes.map((c) => <li key={c}>{c}</li>)}
        </ul>
      </Modal>
    );
  }

  return (
    <Modal
      title="Set up two-step sign-in"
      subtitle={required ? 'Your role requires it. You will need your phone each time you sign in.' : 'Adds a code from your phone to your password.'}
      onClose={onClose}
      width={480}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="two-step-enroll" className="btn btn-primary" disabled={busy || !setup}>{busy ? 'Checking…' : 'Turn on'}</button>
        </>
      )}
    >
      <ol style={{ paddingLeft: 20, margin: '0 0 12px', lineHeight: 1.6, fontSize: 14 }}>
        <li>Install an authenticator app (Google Authenticator, Microsoft Authenticator, Aegis or similar).</li>
        <li>Scan this code, or type the key into the app.</li>
        <li>Enter the 6-digit code the app shows.</li>
      </ol>
      {setup && (
        <div style={{ textAlign: 'center', marginBottom: 12 }}>
          <img src={setup.qrCode} alt="QR code to add AgriConnect to your authenticator app" width={180} height={180} />
          <div style={{ fontSize: 13, marginTop: 6 }}>Key: <code style={{ fontSize: 14, wordBreak: 'break-all' }}>{setup.secret}</code></div>
        </div>
      )}
      <form id="two-step-enroll" onSubmit={confirm} noValidate>
        <FormField label="Authentication code" htmlFor="two-step-enroll-code" error={problem}>
          <input id="two-step-enroll-code" className="form-input" value={code} onChange={(e) => setCode(e.target.value)} inputMode="numeric" autoComplete="one-time-code" maxLength={7} placeholder="123456" />
        </FormField>
      </form>
    </Modal>
  );
};

/** The dialog for a pending second step of signing in. onSession receives the finished session. */
export const TwoStepDialog: React.FC<{ step: TwoStep; onSession: (res: AuthResponse) => void; onClose: () => void }> = ({ step, onSession, onClose }) =>
  step.kind === 'challenge' ? (
    <Challenge challengeToken={step.challengeToken} onSession={onSession} onClose={onClose} />
  ) : (
    <Enroll enrollmentToken={step.enrollmentToken} required onClose={onClose} onDone={(s) => (s ? onSession(s) : onClose())} />
  );

/** Enabling two-step sign-in for the signed-in person (Settings). */
export const EnrollDialog: React.FC<{ onDone: () => void; onClose: () => void }> = ({ onDone, onClose }) => (
  <Enroll onClose={onClose} onDone={onDone} />
);
