import React, { useState, useEffect } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '../contexts/AuthContext';
import { api } from '../api';
import { communityApi } from '../api/community';
import { aiApi } from '../api/ai';
import type { Role } from '../types/auth';
import { Spinner } from '../components/Spinner';
import { NotificationBell } from '../components/NotificationBell';
import { Icon } from '../components/Icon';
import { db } from '../db/db';

export const DashboardScreen: React.FC = () => {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const [prices, setPrices] = useState<{ id?: string; commodity: string; price: number; unit: string; region: string }[]>([]);
  const [posts, setPosts] = useState<{ id: string; category: string; title: string; authorName: string; upvotes: number }[]>([]);
  const [loadingData, setLoadingData] = useState(true);
  const [pricesFailed, setPricesFailed] = useState(false);
  const [sentBack, setSentBack] = useState(0); // from the copy the My Farms screen saved: no extra call
  const [hasAssistant, setHasAssistant] = useState(false); // only where the municipality switched AgriBot on for this role

  useEffect(() => {
    const load = async () => {
      try {
        setPricesFailed(false);
        const [pData, cData] = await Promise.all([
          api.listPrices(user?.region, user?.regionCode).catch(() => { setPricesFailed(true); return []; }),
          communityApi.listPosts('all').catch(() => []),
        ]);
        setPrices((pData as typeof prices).slice(0, 3));
        setPosts((cData as typeof posts).slice(0, 2));
      } catch { /* silent */ } finally {
        setLoadingData(false);
      }
    };
    load();
  }, [user?.id]);

  useEffect(() => {
    if (user && ['farmer', 'buyer', 'supplier'].includes(user.role)) aiApi.status().then((s) => setHasAssistant(Boolean(s.available && s.member))).catch(() => setHasAssistant(false));
  }, [user?.id]);

  useEffect(() => {
    if (user?.role !== 'farmer') return;
    db.apiCache.get('farms:list').then((row) => { try { setSentBack(row ? (JSON.parse(row.json) as { status: string }[]).filter((f) => f.status === 'rejected').length : 0); } catch { setSentBack(0); } }).catch(() => setSentBack(0));
  }, [user?.id, user?.role]);

  if (!user) return null;

  const initials = `${user.firstName?.[0] ?? ''}${user.lastName?.[0] ?? ''}`.toUpperCase();

  const roleLabelMap: Record<Role, string> = {
    farmer: 'Farmer Producer',
    buyer: 'Wholesale Buyer',
    supplier: 'Agri Supplier',
    lgu_staff: 'LGU Agriculture Officer',
    tenant_admin: 'Municipal / City Admin',
    super_admin: 'Platform Admin',
  };

  return (
    <div>
      {/* ── Hero Header ─────────────────────────────────────── */}
      <div className="dash-hero">
        <div className="dash-brand-row">
          <div className="dash-brand">
            <div className="dash-logo-badge"><Icon name="crop" /></div>
            <span className="dash-app-name">AgriConnect</span>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <NotificationBell />
            <button className="dash-avatar-btn" onClick={() => navigate('/profile')}>
              {initials}
            </button>
          </div>
        </div>

        <div className="role-chip">
          <div className="role-dot" />
          <span className="role-chip-text">{roleLabelMap[user.role] ?? user.role}</span>
        </div>
        <div className="greeting-title">Welcome back, {user.firstName} </div>
        <div className="greeting-sub">
          {user.region ? `Regional Hub: ${user.region}` : 'Philippine Agricultural Ecosystem'}
        </div>
      </div>

      {/* ── Quick Actions ───────────────────────────────────── */}
      <div className="section">
        <div className="section-title" style={{ marginBottom: 12 }}>Quick Actions</div>
        <div className="quick-grid">
          <button className="quick-card" onClick={() => navigate('/marketplace')}>
            <div className="quick-icon-wrap" style={{ background: '#d4ead9' }}><Icon name="store" /></div>
            <div className="quick-title">Marketplace</div>
            <div className="quick-sub">Crops & Produce</div>
          </button>
          <button className="quick-card" onClick={() => navigate('/community')}>
            <div className="quick-icon-wrap" style={{ background: '#f3e8ff' }}><Icon name="message" /></div>
            <div className="quick-title">Forum</div>
            <div className="quick-sub">Community Q&A</div>
          </button>
          {hasAssistant && (
            <button className="quick-card" onClick={() => navigate('/assistant')}>
              <div className="quick-icon-wrap" style={{ background: '#e0f2fe' }}><Icon name="sparkles" /></div>
              <div className="quick-title">AgriBot</div>
              <div className="quick-sub">Ask a question</div>
            </button>
          )}
          <button className="quick-card" onClick={() => navigate('/supply')}>
            <div className="quick-icon-wrap" style={{ background: '#f2ede3' }}><Icon name="tractor" /></div>
            <div className="quick-title">Supplies</div>
            <div className="quick-sub">Seeds & Tools</div>
          </button>
          <button className="quick-card" onClick={() => navigate('/prices')}>
            <div className="quick-icon-wrap" style={{ background: '#fef3c7' }}><Icon name="trend" /></div>
            <div className="quick-title">Prices</div>
            <div className="quick-sub">Rates & Alerts</div>
          </button>
          {user.role === 'farmer' && (
            <button className="quick-card" onClick={() => navigate('/programs')}>
              <div className="quick-icon-wrap" style={{ background: '#e0e7ff' }}><Icon name="government" /></div>
              <div className="quick-title">Programs</div>
              <div className="quick-sub">Apply for help</div>
            </button>
          )}
          {user.role === 'farmer' && (
            <button className="quick-card" onClick={() => navigate('/farms')}>
              <div className="quick-icon-wrap" style={{ background: '#dcfce7' }}><Icon name="map" /></div>
              <div className="quick-title">My Farms{sentBack > 0 && <span className="badge" style={{ marginLeft: 6 }}>{sentBack} sent back</span>}</div>
              <div className="quick-sub">Mark and verify</div>
            </button>
          )}
          {user.role === 'farmer' && (
            <button className="quick-card" onClick={() => navigate('/financial')}>
              <div className="quick-icon-wrap" style={{ background: '#dbeafe' }}><Icon name="ledger" /></div>
              <div className="quick-title">Finances</div>
              <div className="quick-sub">Income & Expense</div>
            </button>
          )}
        </div>
      </div>

      {/* ── Market Prices ───────────────────────────────────── */}
      <div className="section">
        <div className="section-header">
          <div className="section-title">Latest prices</div>
          <button className="see-all" onClick={() => navigate('/prices')}>View All ›</button>
        </div>

        {loadingData ? (
          <Spinner />
        ) : prices.length === 0 ? (
          <div className="preview-card">
            <div className="preview-title">{pricesFailed ? 'Could not load prices.' : 'No prices recorded for your region yet.'}</div>
            <div className="preview-sub">{pricesFailed ? 'Check your connection and open this page again.' : 'Open Prices to see other regions.'}</div>
          </div>
        ) : (
          prices.map((p, i) => (
            <div key={p.id ?? i} className="preview-card">
              <div className="preview-price-meta">
                <div className="preview-title">{p.commodity}</div>
                <div className="price-tag">₱{p.price} / {p.unit}</div>
              </div>
              <div className="preview-sub"><Icon name="location" /> {p.region}</div>
            </div>
          ))
        )}
      </div>

      {/* ── Community Highlights ────────────────────────────── */}
      {posts.length > 0 && (
        <div className="section">
          <div className="section-header">
            <div className="section-title">Community Discussions</div>
            <button className="see-all" onClick={() => navigate('/community')}>View Forum ›</button>
          </div>
          {posts.map((post) => (
            <div
              key={post.id}
              className="post-preview-card"
              onClick={() => navigate('/community')}
            >
              <div className="post-preview-cat">{post.category?.replace('_', ' ')}</div>
              <div className="post-preview-title">{post.title}</div>
              <div className="post-preview-author">by {post.authorName} · {post.upvotes} Upvotes</div>
            </div>
          ))}
        </div>
      )}

      {/* ── Logout ──────────────────────────────────────────── */}
      <button className="logout-btn" onClick={logout}>Sign out of AgriConnect</button>
    </div>
  );
};
