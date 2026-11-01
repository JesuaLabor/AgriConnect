import React, { useEffect, useState } from 'react';
import { api } from '../../api';
import { EnrollDialog } from './TwoStepDialog';
import { FormField, Modal } from '../tenant/TenantUi';
import type { MfaStatus } from '../../types/auth';

/** Settings box: whether two-step sign-in is on, turning it on, and turning it off (not for roles that require it). */
export const TwoStepSettings: React.FC = () => {
  const [status, setStatus] = useState<MfaStatus | null>(null);
  const [enrolling, setEnrolling] = useState(false);
  const [disabling, setDisabling] = useState(false);
  const [password, setPassword] = useState('');
  const [code, setCode] = useState('');
  const [problem, setProblem] = useState('');
  const [busy, setBusy] = useState(false);

  const load = () => api.mfaStatus().then(setStatus).catch(() => setStatus(null));
  useEffect(() => { load(); }, []);

  const turnOff = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setProblem('');
    try {
      await api.mfaDisable({ password, code: code.replace(/\s+/g, '') });
      setDisabling(false);
      setPassword('');
      setCode('');
      load();
    } catch (err: any) {
      setProblem(err?.response?.data?.error || 'Could not turn it off. Please try again.');
    } finally {
      setBusy(false);
    }
  };

  if (!status) return null;
  return (
    <div className="settings-subbox" style={{ marginTop: 24, padding: 24, borderRadius: 16, backgroundColor: '#F7FAF7', border: '1.5px solid #D1E5D9' }}>
      <h3 className="settings-subbox-title" style={{ fontSize: 20, fontWeight: 800, color: '#0E4A27', margin: '0 0 8px' }}>Two-step sign-in</h3>
      <p style={{ margin: '0 0 14px', fontSize: 15 }}>
        {status.enabled
          ? `On. Your phone's code is asked after your password. ${status.recoveryCodesLeft} recovery code${status.recoveryCodesLeft === 1 ? '' : 's'} left.`
          : 'Off. Turn it on to protect your account with a code from your phone.'}
        {status.required ? ' Your role requires it.' : ''}
      </p>
      {!status.enabled && <button type="button" className="btn btn-primary" onClick={() => setEnrolling(true)}>Set up two-step sign-in</button>}
      {status.enabled && !status.required && <button type="button" className="btn btn-secondary" onClick={() => setDisabling(true)}>Turn off</button>}

      {enrolling && <EnrollDialog onClose={() => setEnrolling(false)} onDone={() => { setEnrolling(false); load(); }} />}
      {disabling && (
        <Modal
          title="Turn off two-step sign-in"
          subtitle="Enter your password and a code from your authenticator app."
          onClose={() => setDisabling(false)}
          width={440}
          footer={(requestClose) => (
            <>
              <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
              <button type="submit" form="two-step-off" className="btn btn-primary" disabled={busy}>{busy ? 'Checking…' : 'Turn off'}</button>
            </>
          )}
        >
          <form id="two-step-off" onSubmit={turnOff} noValidate>
            <FormField label="Password" htmlFor="two-step-off-password">
              <input id="two-step-off-password" className="form-input" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
            </FormField>
            <FormField label="Authentication code" htmlFor="two-step-off-code" error={problem}>
              <input id="two-step-off-code" className="form-input" value={code} onChange={(e) => setCode(e.target.value)} inputMode="numeric" autoComplete="one-time-code" maxLength={7} />
            </FormField>
          </form>
        </Modal>
      )}
    </div>
  );
};
