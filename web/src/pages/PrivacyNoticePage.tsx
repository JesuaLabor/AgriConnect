import React, { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { api } from '../api';
import { PrivacyNoticeText } from '../components/PrivacyNoticeText';

/** The privacy notice, readable by anyone (linked from sign-up and the invitation page). */
export const PrivacyNoticePage: React.FC = () => {
  const [text, setText] = useState('');
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    document.title = 'Privacy notice · AgriConnect';
    api.getPrivacyNotice().then((n) => setText(n.text)).catch(() => setFailed(true));
  }, []);
  return (
    <main style={{ maxWidth: 720, margin: '0 auto', padding: '32px 16px' }}>
      <h1 style={{ fontSize: 26, fontWeight: 800 }}>Privacy notice</h1>
      {failed ? <p role="alert">The notice could not be loaded. Please try again.</p> : <PrivacyNoticeText text={text} />}
      <p style={{ marginTop: 24 }}><Link to="/login">Back to sign in</Link></p>
    </main>
  );
};
