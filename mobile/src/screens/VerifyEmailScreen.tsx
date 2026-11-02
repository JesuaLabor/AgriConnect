import React, { useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { api } from '../api';

/** Where the link in the "Confirm your e-mail address" message lands. */
export const VerifyEmailScreen: React.FC = () => {
  const [params] = useSearchParams();
  const token = params.get('token') || '';
  const [state, setState] = useState<'working' | 'done' | 'failed'>(token ? 'working' : 'failed');
  const [message, setMessage] = useState(token ? '' : 'This link is incomplete. Open the link from the e-mail again.');

  useEffect(() => {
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
    <div className="auth-root">
      <div className="auth-header"><div className="auth-app-name">AgriConnect</div></div>
      <div className="auth-card">
        <h1 className="auth-card-title">Confirm your e-mail</h1>
        <p className="auth-card-subtitle" role="status" aria-live="polite">
          {state === 'working' && 'Confirming...'}
          {state === 'done' && 'Thank you. Your e-mail address is confirmed.'}
          {state === 'failed' && message}
        </p>
        <Link className="btn btn-primary" to="/login">Go to sign in</Link>
      </div>
    </div>
  );
};
