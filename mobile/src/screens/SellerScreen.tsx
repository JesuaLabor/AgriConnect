import React, { useEffect, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { api, getImageUrl } from '../api';
import { Spinner } from '../components/Spinner';
import { Icon } from '../components/Icon';
import { MessageButton } from '../components/MessageButton';
import { useAuth } from '../contexts/AuthContext';
import { isPurchaser } from '../utils/access';
import { StatusPill } from '../components/StatusPill';

type Seller = Awaited<ReturnType<typeof api.getSellerPublic>> & { role?: string };

/** A seller before any order: name, place, accepted payment methods and what they sell. Never contact or payment details. */
export const SellerScreen: React.FC = () => {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const { user } = useAuth();
  const [seller, setSeller] = useState<Seller | null>(null);
  const [crops, setCrops] = useState<any[]>([]);
  const [products, setProducts] = useState<any[]>([]);
  const [state, setState] = useState<'loading' | 'ok' | 'missing'>('loading');

  useEffect(() => {
    let live = true;
    (async () => {
      try {
        const s = await api.getSellerPublic(id);
        if (!live) return;
        setSeller(s);
        const [c, p] = await Promise.all([
          s.role === 'supplier' ? [] : api.listProduce('', 'All', { farmerId: id }),
          s.role === 'supplier' ? api.listSupply(undefined, '', id) : [],
        ]);
        if (live) { setCrops(c); setProducts(p); setState('ok'); }
      } catch { if (live) setState('missing'); }
    })();
    return () => { live = false; };
  }, [id]);

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate(-1)}><span aria-hidden="true">←</span> Back</button>
        <div className="top-bar-title">Seller</div>
        <span />
      </div>
      <div className="scroll-content">
        {state === 'loading' && <Spinner />}
        {state === 'missing' && <div className="empty-card"><div className="empty-title">Seller not found</div></div>}
        {state === 'ok' && seller && (
          <>
            <div className="quick-title">{seller.firstName} {seller.lastName}</div>
            <div className="empty-desc"><Icon name="location" /> {[seller.municipality, seller.province].filter(Boolean).join(', ') || 'Philippines'}</div>
            <div style={{ display: 'flex', gap: 6, margin: '8px 0', flexWrap: 'wrap' }}>
              {seller.hasGcash && <StatusPill text="Accepts GCash" tone="good" />}
              {seller.hasMaya && <StatusPill text="Accepts Maya" tone="good" />}
              {seller.hasBank && <StatusPill text="Accepts bank transfer" tone="good" />}
            </div>
            <Link to={`/people/${id}`} className="btn btn-secondary" style={{ display: "inline-block", width: "auto" }}>Community profile</Link>
            {isPurchaser(user?.role) && user?.id !== id && <MessageButton recipientId={id} label="Message seller" />}
            <div className="section-title" style={{ marginTop: 16 }}>{seller.role === 'supplier' ? 'Products' : 'Crops for sale'}</div>
            {crops.length + products.length === 0 && <div className="empty-desc">Nothing listed right now.</div>}
            {crops.map((c) => (
              <Link key={c.id} to={`/market/${c.id}`} className="listing-card" style={{ display: 'block', textDecoration: 'none', color: 'inherit' }}>
                <div className="quick-title">{c.cropName}</div>
                <div className="empty-desc">₱{c.pricePerUnit.toLocaleString()} / {c.unit} · {c.quantity} {c.unit} available</div>
              </Link>
            ))}
            {products.map((p) => (
              <Link key={p.id} to={`/store/${p.id}`} className="listing-card" style={{ display: 'block', textDecoration: 'none', color: 'inherit' }}>
                {(p.images?.[0] || p.imageUrl) && <img src={getImageUrl(p.images?.[0] || p.imageUrl)} alt="" style={{ width: '100%', height: 100, objectFit: 'cover', borderRadius: 10 }} />}
                <div className="quick-title">{p.name}</div>
                <div className="empty-desc">₱{p.price.toLocaleString()} / {p.unit}</div>
              </Link>
            ))}
          </>
        )}
      </div>
    </div>
  );
};
