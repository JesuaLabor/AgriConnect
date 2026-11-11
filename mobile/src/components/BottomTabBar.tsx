import React from 'react';
import { useNavigate, useLocation } from 'react-router-dom';
import { Icon } from './Icon';
import { chatApi } from '../api/chat';
import { getToken } from '../api';
import { usePolling } from '../utils/usePolling';
import { useServerEvents } from '../utils/useServerEvents';

const tabs = [
  { key: '/dashboard', label: 'Home', icon: <Icon name="home" /> },
  { key: '/marketplace', label: 'Market', icon: <Icon name="store" /> },
  { key: '/community', label: 'Community', icon: <Icon name="message" /> },
  { key: '/messages', label: 'Chat', icon: <Icon name="comment" /> },
  { key: '/supply', label: 'Supplies', icon: <Icon name="tractor" /> },
  { key: '/profile', label: 'Profile', icon: <Icon name="user" /> },
] as const;

export const BottomTabBar: React.FC = () => {
  const navigate = useNavigate();
  const location = useLocation();
  const [unread, setUnread] = React.useState(0);
  const check = () => { if (getToken()) chatApi.unread().then(setUnread).catch(() => undefined); };
  React.useEffect(check, [location.pathname]);
  usePolling(check, 30000);
  useServerEvents(() => check()); // a message arrived, or was read in another tab

  return (
    <nav className="bottom-tab-bar" aria-label="Main">
      {tabs.map((t) => {
        // Financial tracker and prices are sub-routes off dashboard; keep 'Home' active
        const isActive =
          location.pathname === t.key ||
          (t.key === '/dashboard' && (location.pathname === '/financial' || location.pathname === '/prices'));

        return (
          <button
            key={t.key}
            className={`tab-btn ${isActive ? 'active' : ''}`}
            aria-current={isActive ? 'page' : undefined}
            onClick={() => navigate(t.key)}
          >
            {isActive && <div className="tab-active-bar" />}
            <span className="tab-icon">{t.icon}{t.key === '/messages' && unread > 0 && <span aria-hidden="true" style={{ position: 'absolute', marginLeft: 8, background: '#b91c1c', color: '#fff', borderRadius: 9, fontSize: 10, padding: '0 5px' }}>{unread > 9 ? '9+' : unread}</span>}</span>
            <span className="tab-label">{t.label}</span>{t.key === '/messages' && unread > 0 && <span className="sr-only">, {unread} unread</span>}
          </button>
        );
      })}
    </nav>
  );
};
