import React, { useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { api } from '../api';

/** Where the link in the "Confirm your e-mail address" message lands. The token is used once, from the page, never from a GET. */
export const VerifyEmailPage: React.FC = () => {
  const [params] = useSearchParams();
  const token = params.get('token') || '';
  const [state, setState] = useState<'working' | 'done' | 'failed'>(token ? 'working' : 'failed');
  const [message, setMessage] = useState(token ? '' : 'This link is incomplete. Open the link from the e-mail again.');

  useEffect(() => {
    document.title = 'Confirm your e-mail · AgriConnect';
    if (!token) return;
    let live = true;
    api.verifyEmail(token)
      .then(() => { if (live) setState('done'); })
      .catch((err: { response?: { data?: { error?: string } } }) => {
        if (!live) return;
        setMessage(err.response?.data?.error || 'This link no longer works. Ask your municipality to send you a new one.');
        setState('failed');
      });
    return () => { live = false; };
  }, [token]);

  return (
    <main style={{ maxWidth: 440, margin: '12vh auto', padding: '0 16px', textAlign: 'center' }}>
      <h1 style={{ fontSize: 24 }}>Confirm your e-mail</h1>
      <p role="status" aria-live="polite">
        {state === 'working' && 'Confirming...'}
        {state === 'done' && 'Thank you. Your e-mail address is confirmed.'}
        {state === 'failed' && message}
      </p>
      <Link className="btn btn-primary" to="/login">Go to sign in</Link>
    </main>
  );
};
