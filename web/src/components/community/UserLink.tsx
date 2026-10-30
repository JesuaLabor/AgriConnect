import React from 'react';
import { Link } from 'react-router-dom';

/** Makes a person's avatar or name open their profile. Without an id (an old record) it renders the children as they are. */
export const UserLink: React.FC<{ userId?: string; label?: string; children: React.ReactNode; style?: React.CSSProperties; className?: string }> = ({
  userId,
  label,
  children,
  style,
  className,
}) => {
  if (!userId) return <>{children}</>;
  return (
    <Link
      to={`/community/profile/${userId}`}
      aria-label={label ? `View ${label}'s profile` : undefined}
      className={className}
      onClick={(e) => e.stopPropagation()}
      style={{ color: 'inherit', textDecoration: 'none', ...style }}
    >
      {children}
    </Link>
  );
};
