import React from 'react';
import { Navigate, useLocation } from 'react-router-dom';
import { useAuth } from '../contexts/AuthContext';
import { AppShellSkeleton } from './PageSkeletons';
import { ForcePasswordChangePage } from '../pages/ForcePasswordChangePage';
import { ConsentPage } from '../pages/ConsentPage';
import { ReconnectingScreen } from './ReconnectingBanner';

export const ProtectedRoute: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const { token, user, loading, reconnecting, retryRestore } = useAuth();
  const location = useLocation();

  if (loading) {
    return <AppShellSkeleton />;
  }

  // The app opened and the server could not be reached yet: the session may be fine, so do not send the person to the sign-in page
  if (!token && reconnecting) return <ReconnectingScreen onRetry={retryRestore} />;

  if (!token) {
    return <Navigate to="/login" state={{ from: location }} replace />;
  }

  // An account that must choose its own password sees only that screen: the server refuses everything else until it has.
  if (user?.mustChangePassword) return <ForcePasswordChangePage />;

  // Until the current privacy notice is accepted, only the notice is shown (the server refuses everything else too).
  if (user?.privacyRequired) return <ConsentPage />;

  return <>{children}</>;
};
