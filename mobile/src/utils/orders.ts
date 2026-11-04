// Both kinds of order (crops and supplies) as one shape, and the moves each side may make. The server enforces every rule
// (supplyTransitionAllowed and the produce checks); this only decides which buttons to offer.
export type OrderKind = 'produce' | 'supply';
export type Tab = 'all' | 'quoted' | 'topay' | 'progress' | 'completed' | 'cancelled';

export interface OrderView {
  kind: OrderKind; id: string; title: string; lines: string[];
  buyerId: string; buyerName: string; sellerId: string; sellerName: string;
  status: string; total: number; subtotal: number; shippingFee: number;
  deliveryMethod?: string; deliveryAddress?: string; paymentMethod?: string; paymentStatus?: string; paymentRefNo?: string; paymentProofUrl?: string; note?: string; createdAt: string;
}

export const fromProduce = (t: any): OrderView => ({
  kind: 'produce', id: t.id, title: t.cropName, lines: [`${t.quantity} units at ₱${t.unitPrice}`],
  buyerId: t.buyerId, buyerName: t.buyerName, sellerId: t.farmerId, sellerName: t.farmerName,
  status: t.status, total: t.totalPrice, subtotal: t.subtotal || t.totalPrice, shippingFee: t.shippingFee || 0,
  deliveryMethod: t.deliveryMethod, deliveryAddress: t.deliveryAddress, paymentMethod: t.paymentMethod, paymentStatus: t.paymentStatus, paymentRefNo: t.paymentRefNo, paymentProofUrl: t.paymentProofUrl,
  note: t.contactMessage, createdAt: t.createdAt,
});

export const fromSupply = (o: any): OrderView => ({
  kind: 'supply', id: o.id, title: (o.items || []).map((i: any) => i.productName).join(', ') || 'Supply order',
  lines: (o.items || []).map((i: any) => `${i.quantity} x ${i.productName} at ₱${i.pricePerItem}`),
  buyerId: o.buyerId, buyerName: o.buyerName, sellerId: o.supplierId, sellerName: o.supplierName,
  status: o.status, total: o.totalAmount, subtotal: o.subtotal || o.totalAmount, shippingFee: o.shippingFee || 0,
  deliveryMethod: o.deliveryMethod, deliveryAddress: o.deliveryAddress, paymentMethod: o.paymentMethod, paymentStatus: o.paymentStatus, paymentRefNo: o.paymentRefNo, paymentProofUrl: o.paymentProofUrl,
  note: o.paymentNote, createdAt: o.createdAt,
});

const LABELS: Record<string, string> = {
  pending: 'Waiting for the seller', quoted: 'Delivery fee quoted', confirmed: 'Confirmed', processing: 'Being prepared',
  shipped_ready: 'On the way or ready', completed: 'Completed', cancelled: 'Cancelled',
};
export const statusLabel = (s: string): string => LABELS[s] ?? s;
export const statusTone = (s: string): 'good' | 'warn' | 'bad' | 'info' => (s === 'completed' ? 'good' : s === 'cancelled' ? 'bad' : s === 'pending' || s === 'quoted' ? 'warn' : 'info');

const owesPayment = (o: OrderView) => !!o.paymentMethod && o.paymentMethod !== 'cod' && o.paymentStatus !== 'paid' && o.status !== 'cancelled' && o.status !== 'completed';

export function inTab(o: OrderView, tab: Tab): boolean {
  switch (tab) {
    case 'all': return true;
    case 'quoted': return o.status === 'quoted';
    case 'topay': return owesPayment(o);
    case 'progress': return ['pending', 'confirmed', 'processing', 'shipped_ready'].includes(o.status);
    case 'completed': return o.status === 'completed';
    case 'cancelled': return o.status === 'cancelled';
  }
}

export type Action =
  | { id: string; label: string; kind: 'status'; status: string; danger?: boolean }
  | { id: string; label: string; kind: 'quote' } // the seller types a delivery fee
  | { id: string; label: string; kind: 'decision'; decision: 'approve' | 'switch_pickup' | 'reject'; danger?: boolean };

export function actionsFor(o: OrderView, userId: string): Action[] {
  const seller = o.sellerId === userId;
  const buyer = o.buyerId === userId;
  const delivery = o.deliveryMethod === 'delivery';
  const paid = o.paymentStatus === 'paid';
  const out: Action[] = [];
  const cancel = (label: string): Action => ({ id: 'cancel', label, kind: 'status', status: 'cancelled', danger: true });
  if (o.kind === 'produce') {
    if (seller) {
      if (o.status === 'pending') out.push(delivery ? { id: 'quote', label: 'Send delivery fee', kind: 'quote' } : { id: 'confirm', label: 'Confirm order', kind: 'status', status: 'confirmed' }, cancel('Reject order'));
      if (o.status === 'quoted') out.push({ id: 'quote', label: 'Change delivery fee', kind: 'quote' }, cancel('Cancel order'));
      if (o.status === 'confirmed') out.push({ id: 'done', label: 'Mark completed', kind: 'status', status: 'completed' });
    } else if (buyer) {
      if (o.status === 'pending') out.push(cancel('Cancel order'));
      if (o.status === 'confirmed') out.push({ id: 'received', label: 'I received it', kind: 'status', status: 'completed' });
    }
  } else if (seller) {
    if (o.status === 'pending') out.push(delivery ? { id: 'quote', label: 'Send delivery fee', kind: 'quote' } : { id: 'process', label: 'Start preparing', kind: 'status', status: 'processing' }, cancel('Reject order'));
    if (o.status === 'quoted') out.push({ id: 'quote', label: 'Change delivery fee', kind: 'quote' }, cancel('Cancel order'));
    if (o.status === 'processing') out.push({ id: 'ship', label: 'Mark shipped or ready', kind: 'status', status: 'shipped_ready' }, ...(paid ? [] : [cancel('Cancel order')]));
    if (o.status === 'shipped_ready') out.push({ id: 'done', label: 'Mark completed', kind: 'status', status: 'completed' });
  } else if (buyer) {
    if (o.status === 'pending') out.push(cancel('Cancel order'));
    if (o.status === 'shipped_ready') out.push({ id: 'received', label: 'I received it', kind: 'status', status: 'completed' });
  }
  if (buyer && o.status === 'quoted') out.push(
    { id: 'approve', label: `Accept total ₱${o.total.toLocaleString()}`, kind: 'decision', decision: 'approve' },
    { id: 'pickup', label: 'Pick it up instead', kind: 'decision', decision: 'switch_pickup' },
    { id: 'reject', label: 'Decline', kind: 'decision', decision: 'reject', danger: true },
  );
  if (buyer && o.kind === 'supply' && o.status === 'quoted') out.push(cancel('Cancel order'));
  return out;
}
