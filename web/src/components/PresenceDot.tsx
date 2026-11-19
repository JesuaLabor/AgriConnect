import React from 'react';
import { useAuth } from '../contexts/AuthContext';
import { useOnline } from '../utils/presence';

/** The green dot at the bottom-right of an avatar while that person has the app open. Put it inside a `position: relative` wrapper that is not `overflow: hidden`. */
export const PresenceDot: React.FC<{ userId?: string; size?: number; ring?: string; offset?: number }> = ({ userId, size = 10, ring = '#FFFFFF', offset = 0 }) => {
  const { user } = useAuth();
  const online = useOnline(userId && userId !== user?.id ? userId : undefined); // your own dot is not shown to you
  if (!online) return null;
  return (
    <span
      role="img"
      aria-label="Online"
      title="Online"
      style={{ position: 'absolute', bottom: offset, right: offset, width: size, height: size, borderRadius: '50%', background: '#22C55E', border: `2px solid ${ring}`, boxSizing: 'content-box' }}
    />
  );
};

/** " · Online" after a name line while the person has the app open; nothing otherwise. */
export const OnlineText: React.FC<{ userId?: string }> = ({ userId }) => (useOnline(userId) ? <> · Online</> : null);
