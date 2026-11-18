import React from 'react';
import farmer from '../assets/roles/farmer.png';
import buyer from '../assets/roles/buyer.png';
import supplier from '../assets/roles/supplier.png';

const PICTURES: Record<string, string> = { farmer, buyer, supplier };

/**
 * The picture for a farmer, buyer or supplier (round illustration). The label of the role is always written next to it, so it is
 * decorative (empty alt). Any other role (staff, admins) gets `fallback`, so callers keep their existing line icon for those.
 */
export const RoleIcon: React.FC<{ role?: string; size?: number; fallback?: React.ReactNode; style?: React.CSSProperties }> = ({ role, size = 20, fallback = null, style }) => {
  const src = role ? PICTURES[role] : undefined;
  if (!src) return <>{fallback}</>;
  return <img src={src} alt="" width={size} height={size} style={{ width: size, height: size, display: 'inline-block', borderRadius: '50%', objectFit: 'cover', verticalAlign: 'middle', flexShrink: 0, ...style }} />;
};
