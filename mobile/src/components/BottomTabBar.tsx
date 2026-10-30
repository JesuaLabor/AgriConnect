import React from 'react';
import { useNavigate, useLocation } from 'react-router-dom';
import { Icon } from './Icon';

const tabs = [
  { key: '/dashboard', label: 'Home', icon: <Icon name="home" /> },
  { key: '/marketplace', label: 'Market', icon: <Icon name="store" /> },
  { key: '/community', label: 'Community', icon: <Icon name="message" /> },
  { key: '/supply', label: 'Supplies', icon: <Icon name="tractor" /> },
  { key: '/profile', label: 'Profile', icon: <Icon name="user" /> },
] as const;

export const BottomTabBar: React.FC = () => {
  const navigate = useNavigate();
  const location = useLocation();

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
            <span className="tab-icon">{t.icon}</span>
            <span className="tab-label">{t.label}</span>
          </button>
        );
      })}
    </nav>
  );
};
