import React, { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { api } from '../api';
import { PrivacyNoticeText } from '../components/PrivacyNoticeText';

/** The privacy notice, readable by anyone (linked from sign-up and the invitation screen). */
export const PrivacyScreen: React.FC = () => {
  const [text, setText] = useState('');
  const [failed, setFailed] = useState(false);
  useEffect(() => { api.getPrivacyNotice().then((n) => setText(n.text)).catch(() => setFailed(true)); }, []);
  return (
    <main style={{ padding: '24px 16px' }}>
      <h1 style={{ fontSize: 24, fontWeight: 800 }}>Privacy notice</h1>
      {failed ? <p role="alert">The notice could not be loaded. Please try again.</p> : <PrivacyNoticeText text={text} />}
      <p style={{ marginTop: 20 }}><Link to="/login" style={{ display: 'inline-block', padding: '12px 0', minHeight: 44, boxSizing: 'border-box' }}>Back to sign in</Link></p>
    </main>
  );
};
