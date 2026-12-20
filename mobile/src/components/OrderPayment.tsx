import React, { useEffect, useState } from 'react';
import { api, getImageUrl } from '../api';
import { ConfirmSheet } from './ConfirmSheet';
import { Spinner } from './Spinner';
import { StatusPill } from './StatusPill';
import type { OrderView } from '../utils/orders';

const NAMES: Record<string, string> = { cod: 'Cash', gcash: 'GCash', maya: 'Maya', bank_transfer: 'Bank transfer', card: 'Card' };

/** Where and how to pay, the buyer's reference and proof, and the seller's check. Only the seller can say a payment arrived. */
export const OrderPayment: React.FC<{ order: OrderView; userId: string; online: boolean; onChanged: () => Promise<void> }> = ({ order, userId, online, onChanged }) => {
  const buyer = order.buyerId === userId;
  const seller = order.sellerId === userId;
  const method = order.paymentMethod || 'cod';
  const paid = order.paymentStatus === 'paid';
  const open = order.status !== 'cancelled';
  const [partner, setPartner] = useState<Record<string, any> | null>(null);
  const [partnerFailed, setPartnerFailed] = useState(false);
  const [ref, setRef] = useState('');
  const [file, setFile] = useState<File | null>(null);
  const [busy, setBusy] = useState(false);
  const [confirmPaid, setConfirmPaid] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const needsAccounts = buyer && method !== 'cod' && !paid && open;
  useEffect(() => {
    if (!needsAccounts || !online) return;
    api.getOrderPartner(order.sellerId).then(setPartner).catch(() => setPartnerFailed(true));
  }, [needsAccounts, online, order.sellerId]);

  const kind = order.kind;
  const guard = async (fn: () => Promise<unknown>, done: string) => {
    setBusy(true); setMsg(null);
    try { await fn(); await onChanged(); setMsg({ ok: true, text: done }); }
    catch (e: any) { setMsg({ ok: false, text: e.response?.data?.error || 'That did not work. Your details are still here: try again.' }); } // the form keeps what was typed
    finally { setBusy(false); setConfirmPaid(false); }
  };

  const report = (e: React.FormEvent) => {
    e.preventDefault();
    if (!ref.trim()) { setMsg({ ok: false, text: 'Enter the reference number from your payment.' }); return; }
    guard(async () => {
      const proof = file ? (await api.uploadPrivateImage(file, 'payment_proof')).url : undefined;
      if (kind === 'supply') await api.reportSupplyPayment(order.id, ref.trim(), proof);
      else await api.reportProducePayment(order.id, ref.trim(), proof);
      setRef(''); setFile(null);
    }, 'Payment reported. The seller will check it.');
  };

  const decide = (s: 'paid' | 'failed') => guard(
    () => (kind === 'supply' ? api.updatePaymentStatus(order.id, { paymentStatus: s }) : api.setProducePaymentStatus(order.id, s)),
    s === 'paid' ? 'Marked as paid.' : 'Marked as not received.',
  );

  const account = partner && (method === 'gcash' ? { name: partner.gcashName, number: partner.gcashNumber, qr: partner.gcashQrUrl }
    : method === 'maya' ? { name: partner.mayaName, number: partner.mayaNumber, qr: partner.mayaQrUrl }
    : method === 'bank_transfer' ? { name: partner.bankAccountName, number: `${partner.bankName || ''} ${partner.bankAccountNo || ''}`.trim(), qr: partner.bankQrUrl } : null);

  return (
    <section aria-label="Payment" style={{ marginTop: 12 }}>
      <div className="section-title">Payment: {NAMES[method] || method} {paid && <StatusPill text="Paid" tone="good" />}</div>
      {method !== 'cod' && !paid && open && <div className="pay-note">Check the account name before you pay. AgriConnect does not hold your money.</div>}
      {method === 'cod' && !paid && open && <div className="empty-desc">{buyer ? 'Pay the seller in cash when you receive or pick up the order.' : 'The buyer pays in cash.'}</div>}

      {needsAccounts && (
        <>
          {!online ? <div className="empty-desc">Connect to the internet to see where to pay.</div>
            : partnerFailed ? <div className="empty-desc">The seller's payment details are not available yet. Try again later or message the seller.</div>
            : !partner ? <Spinner size={20} />
            : account && (account.name || account.number || account.qr)
              ? (
                <div className="listing-card">
                  <div className="empty-desc">Send the exact total, ₱{order.total.toLocaleString()}, to:</div>
                  {account.name && <div><strong>{account.name}</strong></div>}
                  {account.number && <div>{account.number}</div>}
                  {account.qr && <img src={getImageUrl(account.qr)} alt={`${NAMES[method]} QR code of the seller`} style={{ width: 180, maxWidth: '100%' }} />}
                </div>
              ) : <div className="empty-desc">The seller has not added {NAMES[method]} details. Message them or choose another way.</div>}
          {order.paymentRefNo ? (
            <div className="empty-desc">You reported reference <strong>{order.paymentRefNo}</strong>. {order.paymentStatus === 'failed' ? 'The seller did not receive it: send it again below.' : 'Waiting for the seller to check.'}</div>
          ) : null}
          <form onSubmit={report}>
            <div className="field">
              <label className="label" htmlFor="pay-ref">Payment reference number</label>
              <input id="pay-ref" className="input" value={ref} onChange={(e) => setRef(e.target.value)} />
            </div>
            <div className="field">
              <label className="label" htmlFor="pay-proof">Screenshot of the payment (optional)</label>
              <input id="pay-proof" type="file" accept="image/png,image/jpeg,image/gif,image/webp" onChange={(e) => setFile(e.target.files?.[0] ?? null)} />
            </div>
            <button className="btn btn-primary" type="submit" disabled={busy || !online}>{busy ? <Spinner size={20} /> : 'I have paid'}</button>
          </form>
        </>
      )}

      {seller && !paid && open && method !== 'cod' && (
        order.paymentRefNo ? (
          <div className="listing-card">
            <div className="empty-desc">The buyer reports reference <strong>{order.paymentRefNo}</strong>.</div>
            {order.paymentProofUrl && <img src={getImageUrl(order.paymentProofUrl)} alt="Payment proof sent by the buyer" style={{ width: '100%', maxWidth: 260 }} />}
          </div>
        ) : <div className="empty-desc">Waiting for the buyer to report their payment.</div>
      )}
      {seller && !paid && open && (method === 'cod' || order.paymentRefNo) && (
        <>
          <button className="btn btn-primary" type="button" disabled={busy || !online} onClick={() => setConfirmPaid(true)}>Payment received</button>
          {method !== 'cod' && <button className="btn btn-secondary" type="button" disabled={busy || !online} onClick={() => decide('failed')}>Payment not received</button>}
        </>
      )}
      {confirmPaid && (
        <ConfirmSheet title="Payment received?" text="Only continue if the money is already in your account. This cannot be undone." confirmLabel="Yes, money received" busy={busy} onConfirm={() => decide('paid')} onClose={() => setConfirmPaid(false)} />
      )}
      <div role="status" aria-live="polite">{msg && <div className={msg.ok ? 'success-box' : 'error-box'}>{msg.text}</div>}</div>
    </section>
  );
};
