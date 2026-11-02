import React, { useState } from 'react';
import { api } from '../../api';
import { useAuth } from '../../contexts/AuthContext';
import { Sheet } from '../community/Sheet';

/** A copy of your own data, and (farmers, buyers, suppliers) asking for your account to be deleted. Online only. */
export const MyDataCard: React.FC = () => {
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
      const url = URL.createObjectURL(await api.exportMyData());
      const a = document.createElement('a');
      a.href = url;
      a.download = 'my-agriconnect-data.zip';
      a.click();
      URL.revokeObjectURL(url);
    } catch {
      setProblem('Could not prepare your data. Check your connection; you can ask for it a few times an hour.');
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
    } catch (err: unknown) {
      setProblem((err as { response?: { data?: { error?: string } } }).response?.data?.error || 'Could not close the account. Please try again.');
      setBusy(false);
    }
  };

  return (
    <div className="form-card" style={{ marginTop: 16 }}>
      <div className="form-card-title">Your data</div>
      <p style={{ fontSize: 14, margin: '0 0 12px' }}>
        Download a copy of the personal data AgriConnect keeps about you. Read the <a href="/privacy" target="_blank" rel="noopener noreferrer">privacy notice</a>.
      </p>
      {problem && !asking && <div role="alert" className="error-box">{problem}</div>}
      <button type="button" className="btn btn-secondary" disabled={busy} onClick={download}>{busy && !asking ? 'Preparing…' : 'Download my data'}</button>
      {member && (
        <>
          <p style={{ fontSize: 14, margin: '16px 0 12px' }}>Delete your account: it closes right away and your personal data is removed after 14 days. An e-mail link lets you change your mind before then.</p>
          <button type="button" className="btn btn-secondary" onClick={() => { setAsking(true); setProblem(''); }}>Delete my account…</button>
        </>
      )}
      {asking && (
        <Sheet title="Delete your account?" onClose={() => { if (!busy) { setAsking(false); setPassword(''); setSure(false); } }}>
          <p style={{ fontSize: 14, marginTop: 0 }}>
            You will be signed out everywhere. After 14 days your name, contact details, posts, messages, listings and farm records are removed. Orders keep their amounts for the other person, with your name replaced. You cannot do this while you have open orders.
          </p>
          <div className="field">
            <label className="label" htmlFor="delete-password">Your password</label>
            <input id="delete-password" className="input" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </div>
          <label style={{ display: 'flex', gap: 10, alignItems: 'flex-start', fontSize: 14, margin: '8px 0 12px' }}>
            <input type="checkbox" checked={sure} onChange={(e) => setSure(e.target.checked)} style={{ marginTop: 3, width: 20, height: 20 }} />
            <span>I understand that my personal data will be removed.</span>
          </label>
          {problem && <div role="alert" className="error-box">{problem}</div>}
          <button type="button" className="btn btn-primary" onClick={requestDeletion} disabled={busy || !sure || !password}>{busy ? 'Closing…' : 'Delete my account'}</button>
          <button type="button" className="btn btn-secondary" style={{ marginTop: 10 }} onClick={() => { if (!busy) setAsking(false); }}>Keep my account</button>
        </Sheet>
      )}
    </div>
  );
};
