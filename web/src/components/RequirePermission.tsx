import React from 'react';
import { Navigate } from 'react-router-dom';
import { useAuth } from '../contexts/AuthContext';
import { hasPermission, isLguRole } from '../utils/roles';

interface RequirePermissionProps {
  /** The user needs at least one of these permissions. Without it, any LGU team member or the Platform Admin passes. */
  anyOf?: string[];
  children: React.ReactNode;
}

/** Sends people without the permission back to the dashboard. The server enforces the same rules; this only keeps dead ends out of the UI. */
export const RequirePermission: React.FC<RequirePermissionProps> = ({ anyOf, children }) => {
  const { user } = useAuth();
  const ok = anyOf ? anyOf.some((p) => hasPermission(user, p)) : isLguRole(user?.role) || user?.role === 'super_admin';
  return ok ? <>{children}</> : <Navigate to="/dashboard" replace />;
};
