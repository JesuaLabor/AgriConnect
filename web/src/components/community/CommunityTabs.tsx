import React, { useEffect, useRef, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useAuth } from '../../contexts/AuthContext';
import { Icon } from '../Icon';
import { FindPeopleModal } from './FindPeopleModal';

/** `other` is a profile page of someone else: none of the three tabs is highlighted. */
export type CommunityTab = 'community' | 'guides' | 'profile' | 'other';

const tabStyle = (active: boolean): React.CSSProperties => ({
  display: 'flex',
  alignItems: 'center',
  gap: '8px',
  padding: '10px 22px',
  borderRadius: '12px',
  border: 'none',
  fontWeight: 800,
  fontSize: '15px',
  cursor: 'pointer',
  transition: 'all 0.2s ease',
  textDecoration: 'none',
  background: active ? '#FFFFFF' : 'transparent',
  color: active ? '#0E4A27' : '#525450',
  boxShadow: active ? '0 2px 8px rgba(0,0,0,0.08)' : 'none',
});

/**
 * The tab bar of the Community Hub, shown on the feed, the guides and every profile page. It stays at the top while you scroll, and ends with
 * "Find people". On the hub itself the feed and guides tabs switch in place (`onSelect`); anywhere else they navigate there. "My Profile" is a
 * link, highlighted on your own profile. Its height is published as --community-tabs-h so the profile's own sticky bar can sit below it.
 */
export const CommunityTabs: React.FC<{ active: CommunityTab; onSelect?: (tab: 'community' | 'guides') => void }> = ({ active, onSelect }) => {
  const { user } = useAuth();
  const navigate = useNavigate();
  const [finding, setFinding] = useState(false);
  const bar = useRef<HTMLElement>(null);
  const select = (tab: 'community' | 'guides') => {
    if (onSelect) onSelect(tab);
    else navigate(tab === 'guides' ? '/community#guides' : '/community');
  };

  useEffect(() => {
    const el = bar.current;
    if (!el) return undefined;
    const publish = () => document.documentElement.style.setProperty('--community-tabs-h', `${Math.round(el.getBoundingClientRect().height)}px`);
    publish();
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(publish) : null;
    ro?.observe(el);
    return () => {
      ro?.disconnect();
      document.documentElement.style.removeProperty('--community-tabs-h');
    };
  }, []);

  return (
    <nav ref={bar} aria-label="Community Hub" className="community-sticky-tabs">
      <div className="community-tabs-row">
        <div className="community-tabs-bar segmented-tabs-bar" style={{ display: 'inline-flex', background: '#EAECE9', padding: '5px', borderRadius: '16px', gap: '4px' }}>
          <button type="button" onClick={() => select('community')} className={`segmented-tab-btn ${active === 'community' ? 'active' : ''}`} style={tabStyle(active === 'community')} aria-current={active === 'community' ? 'page' : undefined}>
            <span><Icon name="community" /></span>
            <span>
              <span className="community-tab-text-full">Community Feed</span>
              <span className="community-tab-text-short">Community</span>
            </span>
          </button>

          <button type="button" onClick={() => select('guides')} className={`segmented-tab-btn ${active === 'guides' ? 'active' : ''}`} style={tabStyle(active === 'guides')} aria-current={active === 'guides' ? 'page' : undefined}>
            <span><Icon name="book" /></span>
            <span>
              <span className="community-tab-text-full">Learn & Field Guides</span>
              <span className="community-tab-text-short">Guides</span>
            </span>
          </button>

          {user && (
            <Link to="/community/profile" className={`segmented-tab-btn ${active === 'profile' ? 'active' : ''}`} style={tabStyle(active === 'profile')} aria-current={active === 'profile' ? 'page' : undefined}>
              <span><Icon name="user" /></span>
              <span>My Profile</span>
            </Link>
          )}
        </div>

        {user && (
          <button type="button" className="community-find-btn" aria-label="Find people" onClick={() => setFinding(true)}>
            <Icon name="search" />
            <span className="community-find-text">Find people</span>
          </button>
        )}
      </div>
      {finding && <FindPeopleModal onClose={() => setFinding(false)} />}
    </nav>
  );
};
