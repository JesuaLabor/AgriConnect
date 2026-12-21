import React, { useEffect, useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router-dom';
import { api } from '../api';
import { loadCached } from '../db/apiCache';
import { CacheNote } from '../components/CacheNote';
import { useAuth } from '../contexts/AuthContext';
import { Spinner } from '../components/Spinner';
import { Icon } from '../components/Icon';
import { StatusPill } from '../components/StatusPill';
import { fromProduce, fromSupply, inTab, statusLabel, statusTone, type OrderKind, type OrderView, type Tab } from '../utils/orders';

const TABS: { id: Tab; label: string }[] = [
  { id: 'all', label: 'All' }, { id: 'quoted', label: 'Quoted' }, { id: 'topay', label: 'To pay' },
  { id: 'progress', label: 'In progress' }, { id: 'completed', label: 'Completed' }, { id: 'cancelled', label: 'Cancelled' },
];

/** Crop orders (/produce/orders) or supply orders (/supply/orders): tabs by stage, and buying or selling when you do both. */
export const OrdersScreen: React.FC = () => {
  const { user } = useAuth();
  const navigate = useNavigate();
  const kind: OrderKind = useLocation().pathname.startsWith('/supply') ? 'supply' : 'produce';
  const [orders, setOrders] = useState<OrderView[]>([]);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const [savedAt, setSavedAt] = useState<number | null>(null);
  const [tab, setTab] = useState<Tab>('all');
  const [side, setSide] = useState<'buying' | 'selling'>('buying');

  useEffect(() => {
    setLoading(true); setFailed(false);
    loadCached(`orders:${kind}`, () => (kind === 'produce' ? api.listProduceTransactions().then((d: any[]) => (d || []).map(fromProduce)) : api.listSupplyOrders().then((d) => (d || []).map(fromSupply))))
      .then((r) => { setOrders(r.data); setSavedAt(r.savedAt); }).catch(() => setFailed(true)).finally(() => setLoading(false));
    api.markAllNotifsAsRead(`/${kind}/orders`).catch(() => undefined); // seen: clears the Orders tab badge (the server publishes "read")
  }, [kind]);

  const mine = orders.filter((o) => o.buyerId === user?.id || o.sellerId === user?.id);
  const buying = mine.filter((o) => o.buyerId === user?.id);
  const selling = mine.filter((o) => o.sellerId === user?.id);
  const both = buying.length > 0 && selling.length > 0;
  const base = both ? (side === 'buying' ? buying : selling) : mine;
  const shown = base.filter((o) => inTab(o, tab));

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate(kind === 'produce' ? '/marketplace' : '/supply')}><span aria-hidden="true">←</span> {kind === 'produce' ? 'Marketplace' : 'Supplies'}</button>
        <div className="top-bar-title">{kind === 'produce' ? 'Crop orders' : 'Supply orders'}</div>
        <span style={{ width: 40 }} />
      </div>
      {both && (
        <div className="chips-wrapper"><div className="chips-scroll" role="group" aria-label="Orders I am">
          {(['buying', 'selling'] as const).map((s) => <button key={s} type="button" className={`chip ${side === s ? 'active' : ''}`} aria-pressed={side === s} onClick={() => setSide(s)}>{s === 'buying' ? 'Buying' : 'Selling'}</button>)}
        </div></div>
      )}
      <div className="chips-wrapper"><div className="chips-scroll" role="tablist" aria-label="Order stage">
        {TABS.map((t) => <button key={t.id} type="button" role="tab" aria-selected={tab === t.id} className={`chip ${tab === t.id ? 'active' : ''}`} onClick={() => setTab(t.id)}>{t.label}</button>)}
      </div></div>
      <CacheNote savedAt={savedAt} />
      <div className="scroll-content" role="tabpanel" aria-label={TABS.find((t) => t.id === tab)?.label}>
        <div className="sr-only" role="status" aria-live="polite">{loading ? '' : `${shown.length} orders`}</div>
        {loading ? <Spinner /> : failed ? (
          <div className="error-box">Could not load your orders. Check your connection and try again.</div>
        ) : shown.length === 0 ? (
          <div className="empty-card"><div className="empty-icon"><Icon name="package" /></div><div className="empty-title">No orders here</div><div className="empty-desc">Orders in this stage will show up here.</div></div>
        ) : shown.map((o) => {
          const iSell = o.sellerId === user?.id;
          return (
            <Link key={o.id} to={`/orders/${o.kind}/${o.id}`} className="listing-card" style={{ display: 'block', textDecoration: 'none', color: 'inherit', padding: 16 }}>
              <div className="listing-card-header">
                <StatusPill text={statusLabel(o.status)} tone={statusTone(o.status)} />
                <span className="empty-desc">#{o.id.slice(-6).toUpperCase()}</span>
              </div>
              <div className="quick-title" style={{ marginTop: 6 }}>{o.title}</div>
              <div className="empty-desc">{iSell ? `Buyer: ${o.buyerName}` : `Seller: ${o.sellerName}`}</div>
              <div className="price-row"><span className="price-value" style={{ fontSize: 16 }}>₱{o.total.toLocaleString()}</span></div>
            </Link>
          );
        })}
      </div>
    </div>
  );
};
