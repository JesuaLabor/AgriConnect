import React, { useState } from 'react';
import { api } from '../../api';
import { useAuth } from '../../contexts/AuthContext';
import { Modal } from '../tenant/TenantUi';

/** Settings box: a copy of your own data, and (for farmers, buyers and suppliers) asking for your account to be deleted. */
export const MyDataSettings: React.FC = () => {
  const { user, logout } = useAuth();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [asking, setAsking] = useState(false);
  const [password, setPassword] = useState('');
  const [sure, setSure] = useState(false);
  const member = user?.role === 'farmer' || user?.role === 'buyer' || user?.role === 'supplier';

  const download = async () => {
    setBusy(true);
    setProblem('');
    try {
      const blob = await api.exportMyData();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = 'my-agriconnect-data.zip';
      a.click();
      URL.revokeObjectURL(url);
    } catch {
      setProblem('Could not prepare your data. You can ask for it a few times an hour; please try again later.');
    } finally {
      setBusy(false);
    }
  };

  const requestDeletion = async () => {
    setBusy(true);
    setProblem('');
    try {
      await api.requestDeletion(password);
      logout();
    } catch (err: any) {
      setProblem(err?.response?.data?.error || 'Could not close the account. Please try again.');
      setBusy(false);
    }
  };

  return (
    <div className="settings-subbox" style={{ marginTop: 24, padding: 24, borderRadius: 16, backgroundColor: '#F7FAF7', border: '1.5px solid #D1E5D9' }}>
      <h3 className="settings-subbox-title" style={{ fontSize: 20, fontWeight: 800, color: '#0E4A27', margin: '0 0 8px' }}>Your data</h3>
      <p style={{ fontSize: 14, margin: '0 0 12px' }}>
        Download a copy of the personal data AgriConnect keeps about you (spreadsheets in a zip file). Read the <a href="/privacy" target="_blank" rel="noopener noreferrer">privacy notice</a>.
      </p>
      {problem && !asking && <div role="alert" style={{ color: '#DC2626', fontSize: 13, marginBottom: 8 }}>{problem}</div>}
      <button type="button" className="btn btn-secondary" disabled={busy} onClick={download}>{busy && !asking ? 'Preparing…' : 'Download my data'}</button>
      {member && (
        <>
          <hr style={{ margin: '20px 0', border: 0, borderTop: '1px solid #D1E5D9' }} />
          <p style={{ fontSize: 14, margin: '0 0 12px' }}>
            Delete your account: it is closed right away and your personal data is removed after 14 days. You can change your mind before then with the link we e-mail you.
          </p>
          <button type="button" className="btn btn-secondary" onClick={() => { setAsking(true); setProblem(''); }}>Delete my account…</button>
        </>
      )}
      {asking && (
        <Modal
          title="Delete your account?"
          onClose={() => { if (!busy) { setAsking(false); setPassword(''); setSure(false); } }}
          footer={(requestClose) => (
            <>
              <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={busy}>Keep my account</button>
              <button type="button" className="btn btn-primary" onClick={requestDeletion} disabled={busy || !sure || !password}>{busy ? 'Closing…' : 'Delete my account'}</button>
            </>
          )}
        >
          <p style={{ fontSize: 14, marginTop: 0 }}>
            You will be signed out everywhere and cannot sign in. After 14 days your name, contact details, posts, messages, listings and farm records are removed.
            Orders keep their amounts for the other person, with your name replaced. You cannot do this while you have open orders.
          </p>
          <div className="form-group">
            <label className="form-label" htmlFor="delete-password">Your password</label>
            <input id="delete-password" className="form-input" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </div>
          <label style={{ display: 'flex', gap: 10, alignItems: 'flex-start', fontSize: 14 }}>
            <input type="checkbox" checked={sure} onChange={(e) => setSure(e.target.checked)} style={{ marginTop: 3 }} />
            <span>I understand that my personal data will be removed.</span>
          </label>
          {problem && <div role="alert" style={{ color: '#DC2626', fontSize: 13, marginTop: 10 }}>{problem}</div>}
        </Modal>
      )}
    </div>
  );
};
