import React, { useSyncExternalStore } from 'react';
import { sessionStatus } from '../utils/sessionRefresh';
import { useAuth } from '../contexts/AuthContext';

/** A thin line at the top while the app is renewing the session after a temporary failure: the person is still signed in. */
export const ReconnectingBanner: React.FC = () => {
  const status = useSyncExternalStore(sessionStatus.subscribe, sessionStatus.get);
  const { user } = useAuth();
  if (status !== 'reconnecting' || !user) return null; // only while somebody is signed in
  return (
    <div role="status" className="reconnecting-banner">
      Reconnecting… you are still signed in.
    </div>
  );
};

/** Shown instead of the sign-in screen when the app opens and the server cannot be reached yet: the session is not lost. */
export const ReconnectingScreen: React.FC<{ onRetry: () => void }> = ({ onRetry }) => (
  <div role="status" className="reconnecting-screen">
    <h1>Reconnecting…</h1>
    <p>We could not reach AgriConnect yet. You are still signed in; this will continue as soon as the connection is back.</p>
    <button type="button" className="btn btn-primary" onClick={onRetry}>Try again now</button>
    <a href="/login" className="reconnecting-link">Sign in again instead</a>
  </div>
);
