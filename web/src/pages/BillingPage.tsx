import React, { useEffect, useState } from 'react';
import { Link, Navigate } from 'react-router-dom';
import { myBillingApi } from '../api/billing';
import { tenantApi } from '../api/tenant';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import { Icon } from '../components/Icon';
import { BillingStyles, InvoiceChip, PilotBadge, QuoteTable } from '../components/billing/BillingUi';
import { StatusChip } from '../components/tenant/TenantUi';
import type { TenantBilling } from '../types/billing';
import { saveBlob } from '../utils/download';
import { formatDate } from '../utils/formatDate';
import { peso } from '../utils/money';

const card: React.CSSProperties = { padding: '16px 18px', borderRadius: 16, border: '1.5px solid var(--color-border, #E2E8F0)', background: 'var(--color-surface, #FFFFFF)', marginBottom: 16 };
const th: React.CSSProperties = { textAlign: 'left', fontSize: 11, fontWeight: 700, textTransform: 'uppercase', color: 'var(--color-text-secondary, #64748B)', padding: '8px 10px', borderBottom: '1.5px solid var(--color-border, #E2E8F0)' };
const td: React.CSSProperties = { padding: '10px', borderBottom: '1px solid var(--color-border, #F1F5F9)', fontSize: 13 };

/** A Municipal/City Admin's read-only view of their subscription, what they pay, and their billing statements. */
export const BillingPage: React.FC = () => {
  const { user } = useAuth();
  const { error: toastError, success } = useToast();
  const [data, setData] = useState<TenantBilling | null>(null);
  const [failed, setFailed] = useState(false);
  const [exporting, setExporting] = useState(false);
  const allowed = user?.role === 'tenant_admin';

  useEffect(() => {
    if (allowed) myBillingApi.get().then(setData).catch(() => setFailed(true));
  }, [allowed]);

  if (!allowed) return <Navigate to="/dashboard" replace />;

  const exportData = async () => {
    setExporting(true);
    try {
      const { blob, filename } = await tenantApi.exportData();
      saveBlob(blob, filename);
      success('Export ready', `Saved ${filename}.`);
    } catch (e: any) {
      toastError('Could not export', e?.message || 'Please try again.');
    } finally {
      setExporting(false);
    }
  };

  return (
    <div className="app-container" style={{ paddingBottom: 100, maxWidth: 900 }}>
      <BillingStyles />
      <h1 style={{ fontSize: 24, fontWeight: 800, color: 'var(--color-dark-green, #0E4A27)', margin: '0 0 4px 0' }}>Billing and plan</h1>
      <p style={{ fontSize: 14, color: 'var(--color-text-secondary, #64748B)', margin: '0 0 16px 0' }}>Your subscription and billing statements. Only the Municipal / City Admin sees this page.</p>

      {failed && <div role="alert" style={{ color: '#991B1B', fontSize: 14 }}>Your billing details could not be loaded.</div>}
      {!data && !failed && <p role="status">Loading…</p>}

      {data && (
        <>
          <section style={card} aria-label="Your plan">
            <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap', marginBottom: 8 }}>
              <strong style={{ fontSize: 18 }}>{data.planName || 'No plan yet'}</strong>
              {data.pilot && <PilotBadge />}
              <StatusChip status={data.status} />
            </div>
            <div style={{ fontSize: 13, display: 'flex', gap: 18, flexWrap: 'wrap' }}>
              <span><strong>{data.seatsUsed}</strong> staff seats in use{data.seatLimit > 0 ? ` of ${data.seatLimit}` : ''}</span>
              {data.billingCycle && !data.pilot && <span>Billed {data.billingCycle}</span>}
              {data.currentPeriodEnd && <span>Paid until {formatDate(data.currentPeriodEnd)}</span>}
              {data.status === 'trial' && data.trialEndsAt && <span>Trial ends {formatDate(data.trialEndsAt)}</span>}
            </div>
            {data.pilot && (
              <p style={{ margin: '10px 0 0', fontSize: 14 }}>
                You are on a free pilot.{data.quote ? ` After the pilot, the ${data.quote.planName} plan would cost ${peso(data.quote.totalCentavos)} ${data.quote.cycle === 'annual' ? 'a year' : 'a month'} for your current team.` : ''}
              </p>
            )}
          </section>

          {data.quote && (
            <section style={card} aria-label={data.quoteIsPilotPreview ? 'What you would pay after the pilot' : 'What you pay'}>
              <h2 style={{ fontSize: 15, fontWeight: 800, margin: '0 0 10px' }}>{data.quoteIsPilotPreview ? 'What you would pay after the pilot' : 'What you pay'}</h2>
              <QuoteTable quote={data.quote} />
            </section>
          )}

          <section style={card} aria-label="Billing statements">
            <h2 style={{ fontSize: 15, fontWeight: 800, margin: '0 0 10px' }}>Billing statements</h2>
            {data.invoices.length === 0 ? (
              <p style={{ margin: 0, fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }}>{data.pilot ? 'A pilot is not billed.' : 'No billing statements yet.'}</p>
            ) : (
              <table className="bl-table">
                <thead><tr><th style={th}>Number</th><th style={th}>Period</th><th style={th}>Total</th><th style={th}>Due</th><th style={th}>Status</th></tr></thead>
                <tbody>
                  {data.invoices.map((inv) => (
                    <tr key={inv.id}>
                      <td data-label="Number" style={td}><Link to={`/billing/invoices/${inv.id}`} style={{ fontWeight: 700 }}>{inv.number}</Link></td>
                      <td data-label="Period" style={td}>{formatDate(inv.periodStart)} to {formatDate(inv.periodEnd)}</td>
                      <td data-label="Total" style={td}><strong>{peso(inv.totalCentavos)}</strong></td>
                      <td data-label="Due" style={td}>{formatDate(inv.dueAt)}</td>
                      <td data-label="Status" style={td}><InvoiceChip invoice={inv} /></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
            <p style={{ margin: '10px 0 0', fontSize: 12, color: 'var(--color-text-secondary, #64748B)' }}>A billing statement is not an official receipt.</p>
          </section>

          <section style={card} aria-label="Export your data">
            <h2 style={{ fontSize: 15, fontWeight: 800, margin: '0 0 6px' }}>Your data</h2>
            <p style={{ margin: '0 0 10px', fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }}>Download your team, programs, applications, prices, audit trail and billing statements as spreadsheet files (a zip of CSV files).</p>
            <button type="button" className="btn btn-secondary" onClick={exportData} disabled={exporting}><Icon name="download" /> {exporting ? 'Preparing…' : 'Export my data'}</button>
          </section>
        </>
      )}
    </div>
  );
};
