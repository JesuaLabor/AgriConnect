import React from 'react';
import { Navigate, useLocation } from 'react-router-dom';
import { useAuth } from '../contexts/AuthContext';
import { AppShellSkeleton } from './PageSkeletons';
import { ForcePasswordChangePage } from '../pages/ForcePasswordChangePage';

export const ProtectedRoute: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const { token, user, loading } = useAuth();
  const location = useLocation();

  if (loading) {
    return <AppShellSkeleton />;
  }

  if (!token) {
    return <Navigate to="/login" state={{ from: location }} replace />;
  }

  // An account that must choose its own password sees only that screen: the server refuses everything else until it has.
  if (user?.mustChangePassword) return <ForcePasswordChangePage />;

  return <>{children}</>;
};
