import React, { useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { api } from '../api';
import { useAuth } from '../contexts/AuthContext';
import { useOffline } from '../contexts/OfflineContext';
import { ConfirmSheet } from '../components/ConfirmSheet';
import { Spinner } from '../components/Spinner';
import { CheckoutFields, checkoutProblem, orderMessage, type CheckoutValues } from '../components/CheckoutFields';
import { isPurchaser } from '../utils/access';
import { loadProduceCart, saveProduceCart, type ProduceCartItem } from '../utils/produceCart';

/** The produce cart: one order is sent for each crop (so each farmer quotes and confirms their own), online only. */
export const ProduceCartScreen: React.FC = () => {
  const { user } = useAuth();
  const { isOnline } = useOffline();
  const navigate = useNavigate();
  const [cart, setCart] = useState<ProduceCartItem[]>(loadProduceCart);
  const [v, setV] = useState<CheckoutValues>({ deliveryMethod: 'delivery', address: user?.address || '', phone: user?.phone || '', payment: 'cod' });
  const [busy, setBusy] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const update = (next: ProduceCartItem[]) => { setCart(next); saveProduceCart(next); };
  const total = cart.reduce((n, i) => n + i.quantity * i.pricePerUnit, 0);
  const farmers = new Set(cart.map((i) => i.farmerId || i.farmerName)).size;

  const place = async () => {
    const problem = checkoutProblem(v);
    setConfirming(false);
    if (problem) { setMsg({ ok: false, text: problem }); return; }
    setBusy(true); setMsg(null);
    const left: ProduceCartItem[] = []; const errors: string[] = [];
    for (const item of cart) {
      try {
        await api.initiatePurchase({
          listingId: item.id, quantity: item.quantity, contactMessage: orderMessage(v, ''),
          deliveryMethod: v.deliveryMethod, deliveryAddress: v.deliveryMethod === 'delivery' ? v.address : undefined, paymentMethod: v.payment,
        });
      } catch (e: any) { left.push(item); errors.push(`${item.cropName}: ${e.response?.data?.error || 'could not be ordered'}`); }
    }
    update(left); setBusy(false);
    if (!left.length) navigate('/produce/orders');
    else setMsg({ ok: false, text: errors.join(' · ') });
  };

  if (!isPurchaser(user?.role)) return <div className="scroll-content"><div className="rbac-box">Only farmers and buyers can shop.</div></div>;

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate('/marketplace')}><span aria-hidden="true">←</span> Back</button>
        <div className="top-bar-title">Crop cart</div>
        <span />
      </div>
      <div className="scroll-content">
        {cart.length === 0 ? (
          <div className="empty-card"><div className="empty-title">Your cart is empty</div><Link to="/marketplace">Browse crops</Link></div>
        ) : (
          <>
            {cart.map((i) => (
              <div key={i.id} className="listing-card">
                <div className="quick-title">{i.cropName}</div>
                <div className="empty-desc">{i.farmerName} · ₱{i.pricePerUnit.toLocaleString()} / {i.unit}</div>
                <div style={{ display: 'flex', gap: 8, alignItems: 'center', marginTop: 6 }}>
                  <label htmlFor={`q-${i.id}`} className="label">Quantity ({i.unit})</label>
                  <input id={`q-${i.id}`} className="input" style={{ width: 90 }} type="number" min={1} max={i.maxQuantity} value={i.quantity}
                    onChange={(e) => update(cart.map((c) => (c.id === i.id ? { ...c, quantity: Math.max(1, Math.min(i.maxQuantity, Number(e.target.value) || 1)) } : c)))} />
                  <button type="button" className="btn btn-secondary" style={{ width: 'auto' }} onClick={() => update(cart.filter((c) => c.id !== i.id))}>Remove {i.cropName}</button>
                </div>
              </div>
            ))}
            {farmers > 1 && <div className="empty-desc">You are buying from {farmers} farmers: each gets their own order.</div>}
            <CheckoutFields value={v} onChange={setV} />
            <div className="total-row"><span className="total-label">Crops total:</span><span className="total-value">₱{total.toLocaleString()}</span></div>
            <div role="status" aria-live="polite">{msg && <div className={msg.ok ? 'success-box' : 'error-box'}>{msg.text}</div>}</div>
            <button className="btn btn-primary" type="button" disabled={busy || !isOnline} onClick={() => { const p = checkoutProblem(v); if (p) setMsg({ ok: false, text: p }); else setConfirming(true); }}>
              {busy ? <Spinner size={20} /> : !isOnline ? 'Requires internet' : 'Place orders'}
            </button>
          </>
        )}
      </div>
      {confirming && (
        <ConfirmSheet title="Send your orders?" text={`${cart.length} order${cart.length > 1 ? 's' : ''}, crops total ₱${total.toLocaleString()}. Each farmer gets their own order. ${v.payment === 'cod' ? '' : 'Check the account name before you pay. AgriConnect does not hold your money.'}`} confirmLabel="Send orders" busy={busy} onConfirm={place} onClose={() => setConfirming(false)} />
      )}
    </div>
  );
};
