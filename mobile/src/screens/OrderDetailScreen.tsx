import React, { useEffect, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { api } from '../api';
import { useAuth } from '../contexts/AuthContext';
import { useOffline } from '../contexts/OfflineContext';
import { Spinner } from '../components/Spinner';
import { MessageButton } from '../components/MessageButton';
import { OrderPayment } from '../components/OrderPayment';
import { ConfirmSheet } from '../components/ConfirmSheet';
import { Sheet } from '../components/Sheet';
import { StatusPill } from '../components/StatusPill';
import { actionsFor, fromProduce, fromSupply, statusLabel, statusTone, type Action, type OrderView } from '../utils/orders';

/** One order: what was bought, where it stands, and the moves this person may make (the server checks each one again). */
export const OrderDetailScreen: React.FC = () => {
  const { kind = '', id = '' } = useParams();
  const { user } = useAuth();
  const { isOnline } = useOffline();
  const navigate = useNavigate();
  const [order, setOrder] = useState<OrderView | null>(null);
  const [state, setState] = useState<'loading' | 'ok' | 'missing'>('loading');
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [quoting, setQuoting] = useState(false);
  const [fee, setFee] = useState('');
  const [confirming, setConfirming] = useState<Action | null>(null);

  const load = async () => {
    try {
      setOrder(kind === 'supply' ? fromSupply(await api.getSupplyOrder(id)) : fromProduce(await api.getProduceTransaction(id)));
      setState('ok');
    } catch { setState('missing'); } // another person's order is a 404 too
  };
  useEffect(() => { if (kind === 'produce' || kind === 'supply') load(); else setState('missing'); }, [kind, id]);

  const run = async (fn: () => Promise<unknown>, done: string) => {
    setBusy(true); setMsg(null);
    try { await fn(); await load(); setMsg({ ok: true, text: done }); setQuoting(false); }
    catch (e: any) { setMsg({ ok: false, text: e.response?.data?.error || 'That did not work. Try again.' }); }
    finally { setBusy(false); setConfirming(null); }
  };

  const act = (a: Action) => {
    if (!order) return;
    if (a.kind === 'quote') { setFee(order.shippingFee ? String(order.shippingFee) : ''); setQuoting(true); return; }
    if (a.kind === 'decision') return run(() => (order.kind === 'supply' ? api.quoteSupply(order.id, a.decision) : api.quoteProduce(order.id, a.decision)), 'Done.');
    return run(() => (order.kind === 'supply' ? api.updateSupplyOrderStatus(order.id, a.status) : api.updateProduceTransactionStatus(order.id, a.status)), 'Order updated.');
  };

  const sendQuote = (e: React.FormEvent) => {
    e.preventDefault();
    const n = Number(fee);
    if (!order || fee.trim() === '' || !(n >= 0)) { setMsg({ ok: false, text: 'Enter the delivery fee in pesos (0 for free).' }); return; }
    // A produce quote is a "confirmed" with a fee: the server turns it into "quoted" for delivery orders.
    run(() => (order.kind === 'supply' ? api.updateSupplyOrderStatus(order.id, 'quoted', n) : api.updateProduceTransactionStatus(order.id, 'confirmed', n)), 'Delivery fee sent to the buyer.');
  };

  const back = () => navigate(kind === 'supply' ? '/supply/orders' : '/produce/orders');
  const actions = order && user ? actionsFor(order, user.id) : [];

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={back}><span aria-hidden="true">←</span> Orders</button>
        <div className="top-bar-title">Order</div>
        <span style={{ width: 40 }} />
      </div>
      <div className="scroll-content">
        {state === 'loading' && <Spinner />}
        {state === 'missing' && <div className="empty-card"><div className="empty-title">Order not found</div></div>}
        {state === 'ok' && order && (
          <>
            <StatusPill text={statusLabel(order.status)} tone={statusTone(order.status)} />
            <div className="quick-title" style={{ marginTop: 6 }}>{order.title}</div>
            {order.lines.map((l, i) => <div key={i} className="empty-desc">{l}</div>)}
            <div className="empty-desc">Seller: <Link to={`/seller/${order.sellerId}`}>{order.sellerName}</Link></div>
            <div className="empty-desc">Buyer: {order.buyerName}</div>
            <div className="empty-desc">{order.deliveryMethod === 'delivery' ? `Delivery to ${order.deliveryAddress || 'the address given'}` : 'Pickup'}</div>
            {order.paymentMethod && <div className="empty-desc">Payment: {order.paymentMethod.replace('_', ' ')}{order.paymentStatus ? `, ${order.paymentStatus.replace(/_/g, ' ')}` : ''}</div>}
            {order.note && <div className="empty-desc">Note: {order.note}</div>}
            <div className="total-row"><span className="total-label">Items:</span><span className="total-value">₱{order.subtotal.toLocaleString()}</span></div>
            {order.shippingFee > 0 && <div className="total-row"><span className="total-label">Delivery fee:</span><span className="total-value">₱{order.shippingFee.toLocaleString()}</span></div>}
            <div className="total-row"><span className="total-label">Total:</span><span className="total-value">₱{order.total.toLocaleString()}</span></div>
            {user && <MessageButton recipientId={user.id === order.sellerId ? order.buyerId : order.sellerId} label={user.id === order.sellerId ? 'Message the buyer' : 'Message the seller'} context={{ type: order.kind === 'supply' ? 'supply_order' : 'produce_order', referenceId: order.id, title: order.title }} />}
            {user && <OrderPayment order={order} userId={user.id} online={isOnline} onChanged={load} />}
            <div role="status" aria-live="polite">{msg && <div className={msg.ok ? 'success-box' : 'error-box'}>{msg.text}</div>}</div>
            {actions.map((a) => (
              <button key={a.id} type="button" className={a.kind !== 'quote' && a.danger ? 'btn btn-secondary' : 'btn btn-primary'} disabled={busy || !isOnline} onClick={() => (a.kind !== 'quote' && a.danger ? setConfirming(a) : act(a))}>{a.label}</button>
            ))}
            {!isOnline && actions.length > 0 && <div className="empty-desc">Orders change only when you are online.</div>}
          </>
        )}
      </div>
      {confirming && (
        <ConfirmSheet
          title={`${confirming.label}?`}
          text={confirming.label === 'Decline' ? 'You will decline this offer and the order will be cancelled. This cannot be undone.' : 'This order will be cancelled. This cannot be undone.'}
          confirmLabel={confirming.label === 'Decline' ? 'Yes, decline' : 'Yes, cancel it'}
          busy={busy}
          onConfirm={() => act(confirming)}
          onClose={() => setConfirming(null)}
        />
      )}
      {quoting && (
        <Sheet title="Delivery fee" onClose={() => setQuoting(false)}>
          <form onSubmit={sendQuote} style={{ padding: '0 16px 16px' }}>
            <div className="field">
              <label className="label" htmlFor="quote-fee">Delivery fee (₱)</label>
              <input id="quote-fee" className="input" type="number" min="0" step="0.01" inputMode="decimal" value={fee} onChange={(e) => setFee(e.target.value)} />
            </div>
            <div role="status" aria-live="polite">{msg && !msg.ok && <div className="error-box">{msg.text}</div>}</div>
            <button className="btn btn-primary" type="submit" disabled={busy}>{busy ? <Spinner size={20} /> : 'Send to buyer'}</button>
          </form>
        </Sheet>
      )}
    </div>
  );
};
