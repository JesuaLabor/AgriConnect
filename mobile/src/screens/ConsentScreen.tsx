import React, { useEffect, useState } from 'react';
import { api } from '../api';
import { useAuth } from '../contexts/AuthContext';
import { PrivacyNoticeText } from '../components/PrivacyNoticeText';

/** Shown instead of the app until the person accepts the current privacy notice (older accounts, and everyone after a change). */
export const ConsentScreen: React.FC = () => {
  const { refreshProfile, logout } = useAuth();
  const [text, setText] = useState('');
  const [agreed, setAgreed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  useEffect(() => {
    document.title = 'Privacy notice · AgriConnect';
    api.getPrivacyNotice().then((n) => setText(n.text)).catch(() => setProblem('The notice could not be loaded. Please try again.'));
  }, []);

  const accept = async () => {
    setBusy(true);
    setProblem('');
    try {
      await api.acceptPrivacy();
      await refreshProfile();
    } catch (err: unknown) {
      setProblem((err as { response?: { data?: { error?: string } } }).response?.data?.error || 'Could not save your answer. Please try again.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <main style={{ padding: '24px 16px' }}>
      <h1 style={{ fontSize: 22, fontWeight: 800 }}>Please read our privacy notice</h1>
      <p style={{ fontSize: 14 }}>You need to accept it to keep using AgriConnect.</p>
      <div tabIndex={0} role="region" aria-label="Privacy notice" style={{ maxHeight: '45dvh', overflow: 'auto', padding: '4px 12px', border: '1px solid #CBD5E1', borderRadius: 12 }}>
        <PrivacyNoticeText text={text} />
      </div>
      <label style={{ display: 'flex', gap: 10, alignItems: 'flex-start', margin: '16px 0', fontSize: 14 }}>
        <input type="checkbox" checked={agreed} onChange={(e) => setAgreed(e.target.checked)} style={{ marginTop: 3, width: 20, height: 20 }} />
        <span>I have read the privacy notice and I accept it.</span>
      </label>
      {problem && <div role="alert" className="error-box">{problem}</div>}
      <button type="button" className="btn btn-primary" disabled={!agreed || busy} onClick={accept}>{busy ? 'Saving…' : 'Accept and continue'}</button>
      <button type="button" className="btn btn-secondary" style={{ marginTop: 10 }} onClick={logout}>Sign out</button>
    </main>
  );
};
