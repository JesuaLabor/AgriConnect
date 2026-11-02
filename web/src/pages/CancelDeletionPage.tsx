import React, { useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { api } from '../api';

/** Where the link in the "Your account will be deleted" e-mail lands: it reopens the account during the 14-day grace period. */
export const CancelDeletionPage: React.FC = () => {
  const [params] = useSearchParams();
  const token = params.get('token') || '';
  const [state, setState] = useState<'ready' | 'working' | 'done' | 'failed'>(token ? 'ready' : 'failed');
  const [message, setMessage] = useState(token ? '' : 'This link is incomplete. Open the link from the e-mail again.');
  useEffect(() => { document.title = 'Keep your account · AgriConnect'; }, []);

  const keep = async () => {
    setState('working');
    try {
      await api.cancelDeletion(token);
      setState('done');
    } catch (err: any) {
      setMessage(err?.response?.data?.error || 'This link no longer works.');
      setState('failed');
    }
  };

  return (
    <main style={{ maxWidth: 440, margin: '12vh auto', padding: '0 16px', textAlign: 'center' }}>
      <h1 style={{ fontSize: 24 }}>Keep your account</h1>
      <p role="status" aria-live="polite">
        {state === 'ready' && 'You asked us to delete your account. Press the button to keep it and sign in again.'}
        {state === 'working' && 'Reopening your account...'}
        {state === 'done' && 'Your account is open again. You can sign in.'}
        {state === 'failed' && message}
      </p>
      {state === 'ready' && <button type="button" className="btn btn-primary" onClick={keep}>Keep my account</button>}
      {(state === 'done' || state === 'failed') && <Link className="btn btn-primary" to="/login">Go to sign in</Link>}
    </main>
  );
};
