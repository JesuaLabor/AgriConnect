import React from 'react';
import type { Breakdown, Invoice, InvoiceSeller, InvoiceStatus } from '../../types/billing';
import { formatDate } from '../../utils/formatDate';
import { peso } from '../../utils/money';

const INVOICE_STYLE: Record<InvoiceStatus | 'overdue', { bg: string; fg: string; label: string }> = {
  draft: { bg: '#E2E8F0', fg: '#334155', label: 'Draft' },
  issued: { bg: '#DBEAFE', fg: '#1E40AF', label: 'Issued' },
  paid: { bg: '#DCFCE7', fg: '#166534', label: 'Paid' },
  void: { bg: '#F1F5F9', fg: '#64748B', label: 'Void' },
  overdue: { bg: '#FEE2E2', fg: '#991B1B', label: 'Overdue' },
};

export const InvoiceChip: React.FC<{ invoice: Pick<Invoice, 'status' | 'overdue'> }> = ({ invoice }) => {
  const s = INVOICE_STYLE[invoice.overdue ? 'overdue' : invoice.status];
  return <span style={{ display: 'inline-block', padding: '3px 10px', borderRadius: '20px', fontSize: '12px', fontWeight: 700, background: s.bg, color: s.fg }}>{s.label}</span>;
};

export const PilotBadge: React.FC = () => (
  <span style={{ display: 'inline-block', padding: '2px 8px', borderRadius: '20px', fontSize: '11px', fontWeight: 800, background: '#EDE9FE', color: '#5B21B6', letterSpacing: 0.3 }}>PILOT</span>
);

/** Table styles shared by the billing pages: on phones a row becomes a card, with each cell labelled by its data-label. */
export const BillingStyles: React.FC = () => (
  <style>{`
    .bl-table { width: 100%; border-collapse: collapse; }
    @media (max-width: 640px) {
      .bl-table thead { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0, 0, 0, 0); }
      .bl-table, .bl-table tbody, .bl-table tr, .bl-table td { display: block; width: 100%; box-sizing: border-box; }
      .bl-table tr { border: 1px solid var(--color-border, #E2E8F0); border-radius: 12px; margin-bottom: 10px; padding: 6px 0; background: var(--color-surface, #FFFFFF); }
      .bl-table td { border: none !important; padding: 5px 14px !important; display: flex; justify-content: space-between; gap: 12px; text-align: right; }
      .bl-table td::before { content: attr(data-label); font-size: 11px; font-weight: 700; text-transform: uppercase; color: var(--color-text-secondary, #64748B); text-align: left; flex-shrink: 0; }
      .bl-table td[data-label=""]::before { content: none; }
      .bl-lines .bl-hide-sm { display: none; }
    }
  `}</style>
);

const cell: React.CSSProperties = { padding: '8px 10px', borderBottom: '1px solid var(--color-border, #E2E8F0)', fontSize: '13px' };
const num: React.CSSProperties = { ...cell, textAlign: 'right', whiteSpace: 'nowrap' };

/** The rows of a price breakdown with its total, from a quote or from an invoice. */
export const LinesTable: React.FC<{
  lines: { code: string; description: string; quantity: number; unitCentavos: number; amountCentavos: number }[];
  subtotal: number;
  taxBps: number;
  tax: number;
  total: number;
  caption?: string;
}> = ({ lines, subtotal, taxBps, tax, total, caption }) => (
  <div className="bl-lines" style={{ overflowX: 'auto' }}>
    <BillingStyles />
    <table style={{ width: '100%', borderCollapse: 'collapse' }}>
      {caption && <caption style={{ textAlign: 'left', fontSize: 12, fontWeight: 700, padding: '0 0 6px', color: 'var(--color-text-secondary, #64748B)' }}>{caption}</caption>}
      <thead>
        <tr style={{ textAlign: 'left', fontSize: 11, textTransform: 'uppercase', color: 'var(--color-text-secondary, #64748B)' }}>
          <th style={cell}>Description</th><th className="bl-hide-sm" style={{ ...cell, textAlign: 'right' }}>Qty</th><th className="bl-hide-sm" style={{ ...cell, textAlign: 'right' }}>Unit</th><th style={{ ...cell, textAlign: 'right' }}>Amount</th>
        </tr>
      </thead>
      <tbody>
        {lines.map((l, i) => (
          <tr key={`${l.code}-${i}`}>
            <td style={cell}>{l.description}</td><td className="bl-hide-sm" style={num}>{l.quantity}</td><td className="bl-hide-sm" style={num}>{peso(l.unitCentavos)}</td><td style={num}>{peso(l.amountCentavos)}</td>
          </tr>
        ))}
      </tbody>
      <tfoot>
        {taxBps > 0 && (
          <>
            <tr><td colSpan={3} style={{ ...num, fontWeight: 600 }}>Subtotal</td><td style={num}>{peso(subtotal)}</td></tr>
            <tr><td colSpan={3} style={{ ...num, fontWeight: 600 }}>Tax ({(taxBps / 100).toFixed(2).replace(/\.?0+$/, '')}%)</td><td style={num}>{peso(tax)}</td></tr>
          </>
        )}
        <tr><td colSpan={3} style={{ ...num, fontWeight: 800 }}>Total</td><td style={{ ...num, fontWeight: 800, fontSize: 15 }}>{peso(total)}</td></tr>
      </tfoot>
    </table>
  </div>
);

export const QuoteTable: React.FC<{ quote: Breakdown }> = ({ quote }) => (
  <div>
    <LinesTable lines={quote.lines} subtotal={quote.subtotalCentavos} taxBps={quote.taxBps} tax={quote.taxCentavos} total={quote.totalCentavos}
      caption={`${quote.planName}, ${quote.cycle}, ${quote.pilot ? 'unlimited' : quote.seats} staff seat${quote.seats === 1 && !quote.pilot ? '' : 's'}`} />
    {quote.cycle === 'annual' && !quote.pilot && <p style={{ margin: '6px 0 0', fontSize: 12, color: 'var(--color-text-secondary, #64748B)' }}>About {peso(quote.monthlyEquivalentCentavos)} a month.</p>}
  </div>
);

const Party: React.FC<{ title: string; children: React.ReactNode }> = ({ title, children }) => (
  <div style={{ flex: '1 1 220px', minWidth: 0 }}>
    <div style={{ fontSize: 11, fontWeight: 800, textTransform: 'uppercase', letterSpacing: 0.4, color: 'var(--color-text-secondary, #64748B)', marginBottom: 4 }}>{title}</div>
    <div style={{ fontSize: 14, lineHeight: 1.5, overflowWrap: 'anywhere' }}>{children}</div>
  </div>
);

const SellerBlock: React.FC<{ seller: InvoiceSeller }> = ({ seller }) => (
  <>
    <strong>{seller.name}</strong>
    {seller.address && <><br />{seller.address}</>}
    {seller.tin && <><br />TIN {seller.tin}</>}
  </>
);

/** The printable billing statement. It is not an official receipt or a BIR invoice, and says so. */
export const InvoiceDocument: React.FC<{ invoice: Invoice }> = ({ invoice: v }) => (
  <article aria-label={`Billing statement ${v.number ?? 'draft'}`} style={{ background: '#FFFFFF', color: '#0F172A', border: '1.5px solid #E2E8F0', borderRadius: 16, padding: '28px 30px', maxWidth: 820, margin: '0 auto' }}>
    <header style={{ display: 'flex', justifyContent: 'space-between', gap: 16, flexWrap: 'wrap', marginBottom: 20 }}>
      <div>
        <h1 style={{ fontSize: 24, fontWeight: 800, margin: 0 }}>Billing statement</h1>
        <div style={{ fontSize: 14, marginTop: 4 }}>{v.number ?? 'Draft (not issued yet)'}</div>
      </div>
      <div style={{ textAlign: 'right' }}><InvoiceChip invoice={v} /></div>
    </header>

    <div style={{ display: 'flex', gap: 24, flexWrap: 'wrap', marginBottom: 20 }}>
      <Party title="From">{v.seller.name ? <SellerBlock seller={v.seller} /> : <span>Issued when the statement is issued</span>}</Party>
      <Party title="Billed to"><strong>{v.tenantName}</strong></Party>
      <Party title="Statement">
        {v.issuedAt ? <>Issued {formatDate(v.issuedAt)}<br /></> : null}
        {v.dueAt ? <>Due {formatDate(v.dueAt)}<br /></> : null}
        Period {formatDate(v.periodStart)} to {formatDate(v.periodEnd)}
        {v.poNumber && <><br />PO / reference {v.poNumber}</>}
      </Party>
    </div>

    <LinesTable lines={v.lines} subtotal={v.subtotalCentavos} taxBps={v.taxBps} tax={v.taxCentavos} total={v.totalCentavos} />

    <div style={{ marginTop: 18, fontSize: 13, lineHeight: 1.6 }}>
      <div>{v.planName} plan, billed {v.cycle}, {v.seats} staff seat{v.seats === 1 ? '' : 's'} at the time of the statement.</div>
      {v.note && <div>Note: {v.note}</div>}
      {v.status === 'paid' && v.payment && <div style={{ fontWeight: 700, color: '#166534' }}>Paid {formatDate(v.paidAt)} by {v.payment.method}{v.payment.reference ? `, reference ${v.payment.reference}` : ''}.</div>}
      {v.status === 'void' && <div style={{ fontWeight: 700, color: '#991B1B' }}>Voided{v.voidReason ? `: ${v.voidReason}` : ''}.</div>}
      {v.seller.paymentInstructions && v.status === 'issued' && <div style={{ marginTop: 10, padding: '10px 12px', borderRadius: 10, background: '#F0FDF4', border: '1px solid #BBF7D0', whiteSpace: 'pre-wrap' }}><strong>How to pay</strong><br />{v.seller.paymentInstructions}</div>}
    </div>

    <footer style={{ marginTop: 22, paddingTop: 12, borderTop: '1px solid #E2E8F0', fontSize: 12, color: '#64748B' }}>
      This is a billing statement. It is not an official receipt or a BIR invoice.
    </footer>
  </article>
);
