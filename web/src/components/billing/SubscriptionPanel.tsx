import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { billingApi } from '../../api/billing';
import { useToast } from '../../contexts/ToastContext';
import type { BillingCycle, Breakdown, Invoice, Plan } from '../../types/billing';
import type { TenantSummary } from '../../types/tenant';
import { formatDate } from '../../utils/formatDate';
import { peso, pesoInput, toCentavos } from '../../utils/money';
import { FormField } from '../tenant/TenantUi';
import { InvoiceChip, PilotBadge, QuoteTable } from './BillingUi';

const apiError = (e: any, fallback: string): string => e?.response?.data?.error || fallback;

/** Plans a tenant may be put on: active, and for its type. The plan it already has stays listed even if it was retired. */
const plansFor = (plans: Plan[], tenant: TenantSummary): Plan[] =>
  plans.filter((p) => (p.active && (p.appliesTo === 'any' || p.appliesTo === tenant.type)) || p.code === tenant.subscription?.planCode);

const h3: React.CSSProperties = { fontSize: '14px', fontWeight: 800, margin: '0 0 8px 0' };
// Fields only: a button is never a grid cell (it used to line up with its neighbour's label instead of its input). Actions go in `.sp-actions`.
const grid: React.CSSProperties = { display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: '12px', alignItems: 'start' };
// Every block of this panel: a thin divider, then its heading, its fields and, last, its own row of buttons.
const block: React.CSSProperties = { borderTop: '1px solid var(--color-border, #E2E8F0)', paddingTop: 16, marginTop: 20 };
const note: React.CSSProperties = { margin: '0 0 10px', fontSize: 13, color: 'var(--color-text-secondary, #64748B)' };

/** The Platform Admin's view of one tenant's plan: assign it, adjust the price, preview what they pay, convert a pilot, and bill. */
export const SubscriptionPanel: React.FC<{ tenant: TenantSummary; onTenant: (t: TenantSummary) => void }> = ({ tenant, onTenant }) => {
  const { success, error: toastError } = useToast();
  const sub = tenant.subscription ?? {};
  const [plans, setPlans] = useState<Plan[]>([]);
  const [invoices, setInvoices] = useState<Invoice[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [planCode, setPlanCode] = useState(sub.planCode ?? '');
  const [cycle, setCycle] = useState<BillingCycle>(sub.billingCycle ?? 'monthly');
  const [email, setEmail] = useState(sub.billingEmail ?? '');
  const [terms, setTerms] = useState(String(sub.paymentTermsDays ?? 30));
  const [discount, setDiscount] = useState(String(sub.discountPercent ?? 0));
  const [discountNote, setDiscountNote] = useState(sub.discountNote ?? '');
  const [override, setOverride] = useState(sub.priceOverrideCentavos != null ? pesoInput(sub.priceOverrideCentavos) : '');
  const [intended, setIntended] = useState(sub.intendedPlanCode ?? '');
  const [quote, setQuote] = useState<Breakdown | null>(null);
  const [quoteSeats, setQuoteSeats] = useState('');
  const [convertTo, setConvertTo] = useState('');
  const [convertCycle, setConvertCycle] = useState<BillingCycle>('monthly');

  const current = plans.find((p) => p.code === sub.planCode);
  const pilot = sub.planCode === 'pilot';
  const options = useMemo(() => plansFor(plans, tenant), [plans, tenant]);
  const paid = useMemo(() => options.filter((p) => !p.pilot && p.active), [options]);

  const loadInvoices = useCallback(async () => {
    try {
      setInvoices(await billingApi.listInvoices({ tenantId: tenant.id }));
    } catch {
      setInvoices([]);
    }
  }, [tenant.id]);

  useEffect(() => {
    billingApi.listPlans().then(setPlans).catch(() => setPlans([]));
    loadInvoices();
  }, [loadInvoices]);

  const adopt = (t: TenantSummary) => {
    const s = t.subscription ?? {};
    setPlanCode(s.planCode ?? '');
    setCycle(s.billingCycle ?? 'monthly');
    setEmail(s.billingEmail ?? '');
    setTerms(String(s.paymentTermsDays ?? 30));
    setDiscount(String(s.discountPercent ?? 0));
    setDiscountNote(s.discountNote ?? '');
    setOverride(s.priceOverrideCentavos != null ? pesoInput(s.priceOverrideCentavos) : '');
    setIntended(s.intendedPlanCode ?? '');
    setQuote(null);
    onTenant(t);
  };

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    const payload: Parameters<typeof billingApi.updateSubscription>[1] = {};
    if (planCode && planCode !== (sub.planCode ?? '')) payload.planCode = planCode;
    if (cycle !== (sub.billingCycle ?? 'monthly')) payload.billingCycle = cycle;
    if (email.trim() !== (sub.billingEmail ?? '')) payload.billingEmail = email.trim();
    if (Number(terms) !== (sub.paymentTermsDays ?? 30)) payload.paymentTermsDays = Number(terms);
    const pct = Number(discount) || 0;
    if (pct !== (sub.discountPercent ?? 0)) payload.discountPercent = pct;
    if (discountNote.trim() !== (sub.discountNote ?? '') && pct > 0) payload.discountNote = discountNote.trim();
    if (pct > 0 && !discountNote.trim()) {
      toastError('A note is needed', 'Say why the discount is given.');
      return;
    }
    if (override.trim()) {
      const c = toCentavos(override);
      if (c === null) {
        toastError('Check the price', 'Enter the negotiated price in pesos, for example 4500.');
        return;
      }
      if (c !== sub.priceOverrideCentavos) payload.priceOverrideCentavos = c;
    } else if (sub.priceOverrideCentavos != null) {
      payload.clearPriceOverride = true;
    }
    if (intended !== (sub.intendedPlanCode ?? '')) payload.intendedPlanCode = intended;
    if (Object.keys(payload).length === 0) {
      toastError('Nothing to save', 'Change a field first.');
      return;
    }
    setBusy(true);
    try {
      adopt(await billingApi.updateSubscription(tenant.id, payload));
      success('Subscription saved', 'The plan and billing details were updated.');
    } catch (err: any) {
      toastError('Could not save', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  const preview = async () => {
    setBusy(true);
    try {
      const seats = quoteSeats.trim() === '' ? undefined : Number(quoteSeats);
      setQuote(await billingApi.quote(tenant.id, { plan: (pilot ? intended : planCode) || undefined, cycle, seats }));
    } catch (err: any) {
      setQuote(null);
      toastError('No quote', apiError(err, 'Choose a plan first.'));
    } finally {
      setBusy(false);
    }
  };

  const convert = async () => {
    if (!convertTo) {
      toastError('Choose a plan', 'Pick the paid plan the pilot moves to.');
      return;
    }
    setBusy(true);
    try {
      const res = await billingApi.convertPilot(tenant.id, convertTo, convertCycle);
      adopt(res.tenant);
      await loadInvoices();
      success('Pilot converted', `A draft billing statement of ${peso(res.invoice.totalCentavos)} was created.`);
    } catch (err: any) {
      toastError('Could not convert', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  const draft = async () => {
    setBusy(true);
    try {
      const inv = await billingApi.createInvoice(tenant.id);
      await loadInvoices();
      success('Draft created', `${peso(inv.totalCentavos)} for ${formatDate(inv.periodStart)} to ${formatDate(inv.periodEnd)}. Issue it on the Billing page.`);
    } catch (err: any) {
      toastError('Could not create the statement', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section aria-label="Subscription and billing" style={block}>
      <h3 style={h3}>Plan and billing {pilot && <PilotBadge />}</h3>
      <p style={note}>
        {pilot
          ? 'On the free pilot: no end date and no seat limit. Use Stop pilot or Cancel below to end it at any time.'
          : current
            ? `${current.name}${sub.currentPeriodEnd ? `, paid until ${formatDate(sub.currentPeriodEnd)}` : ''}.`
            : 'No plan assigned yet.'}
      </p>

      <form onSubmit={save} noValidate style={grid}>
        <FormField label="Plan" htmlFor="sp-plan">
          <select id="sp-plan" className="form-input" value={planCode} onChange={(e) => setPlanCode(e.target.value)} disabled={pilot}>
            {!sub.planCode && <option value="">Choose a plan</option>}
            {(pilot ? options.filter((p) => p.pilot) : options).map((p) => (
              <option key={p.code} value={p.code}>{p.name}</option>
            ))}
          </select>
        </FormField>
        {!pilot && (
          <>
            <FormField label="Billing cycle" htmlFor="sp-cycle">
              <select id="sp-cycle" className="form-input" value={cycle} onChange={(e) => setCycle(e.target.value as BillingCycle)}>
                <option value="monthly">Monthly</option>
                <option value="annual">Annual</option>
              </select>
            </FormField>
            <FormField label="Billing email" htmlFor="sp-email" hint="Defaults to the contact person's email.">
              <input id="sp-email" className="form-input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
            </FormField>
            <FormField label="Payment terms (days)" htmlFor="sp-terms">
              <input id="sp-terms" className="form-input" type="number" min={1} max={180} value={terms} onChange={(e) => setTerms(e.target.value)} />
            </FormField>
            <FormField label="Negotiated base price (pesos)" htmlFor="sp-override" hint="Replaces the plan's base price for this tenant. Leave empty for the plan's price.">
              <input id="sp-override" className="form-input" inputMode="decimal" value={override} onChange={(e) => setOverride(e.target.value)} />
            </FormField>
            <FormField label="Discount (%)" htmlFor="sp-discount">
              <input id="sp-discount" className="form-input" type="number" min={0} max={100} value={discount} onChange={(e) => setDiscount(e.target.value)} />
            </FormField>
            {Number(discount) > 0 && (
              <FormField label="Why the discount" htmlFor="sp-dnote">
                <input id="sp-dnote" className="form-input" value={discountNote} maxLength={200} onChange={(e) => setDiscountNote(e.target.value)} placeholder="e.g. founding municipality" />
              </FormField>
            )}
          </>
        )}
        {pilot && (
          <FormField label="Plan to show after the pilot" htmlFor="sp-intended" hint="Their admin sees what this plan would cost.">
            <select id="sp-intended" className="form-input" value={intended} onChange={(e) => setIntended(e.target.value)}>
              <option value="">None</option>
              {paid.map((p) => <option key={p.code} value={p.code}>{p.name}</option>)}
            </select>
          </FormField>
        )}
        <div className="sp-actions" style={{ gridColumn: '1 / -1' }}><button type="submit" className="btn btn-primary" disabled={busy}>Save plan</button></div>
      </form>

      <div style={block}>
        <h3 style={h3}>What they would pay</h3>
        <div style={{ ...grid, gridTemplateColumns: 'minmax(200px, 280px)' }}>
          <FormField label="Staff seats" htmlFor="sp-qseats" hint={`Empty uses their ${tenant.staffCount} current seats.`}>
            <input id="sp-qseats" className="form-input" type="number" min={0} value={quoteSeats} placeholder={String(tenant.staffCount)} onChange={(e) => setQuoteSeats(e.target.value)} />
          </FormField>
        </div>
        <div className="sp-actions"><button type="button" className="btn btn-secondary" onClick={preview} disabled={busy || (!planCode && !intended)}>Preview quote</button></div>
        {quote && <div style={{ marginTop: 12 }}><QuoteTable quote={quote} /></div>}
      </div>

      {pilot ? (
        <div style={block}>
          <h3 style={h3}>Convert the pilot to a paid plan</h3>
          <p style={note}>Creates the first billing statement as a draft. Nothing is sent until you issue it.</p>
          <div style={grid}>
            <FormField label="Paid plan" htmlFor="sp-conv-plan">
              <select id="sp-conv-plan" className="form-input" value={convertTo} onChange={(e) => setConvertTo(e.target.value)}>
                <option value="">Choose a plan</option>
                {paid.map((p) => <option key={p.code} value={p.code}>{p.name}</option>)}
              </select>
            </FormField>
            <FormField label="Billing cycle" htmlFor="sp-conv-cycle">
              <select id="sp-conv-cycle" className="form-input" value={convertCycle} onChange={(e) => setConvertCycle(e.target.value as BillingCycle)}>
                <option value="monthly">Monthly</option>
                <option value="annual">Annual</option>
              </select>
            </FormField>
          </div>
          <div className="sp-actions"><button type="button" className="btn btn-primary" onClick={convert} disabled={busy}>Convert pilot</button></div>
        </div>
      ) : (
        sub.planCode && sub.planCode !== 'legacy' && (
          <div className="sp-actions" style={{ marginTop: 16 }}><button type="button" className="btn btn-secondary" onClick={draft} disabled={busy}>Create a draft billing statement</button></div>
        )
      )}

      <div style={block}>
      <h3 style={h3}>Billing statements</h3>
      {invoices === null ? (
        <p style={{ fontSize: 13 }}>Loading…</p>
      ) : invoices.length === 0 ? (
        <p style={{ fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }}>{pilot ? 'A pilot is not billed.' : 'None yet.'}</p>
      ) : (
        <ul style={{ listStyle: 'none', padding: 0, margin: 0, display: 'grid', gap: 6 }}>
          {invoices.map((inv) => (
            <li key={inv.id} style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap', padding: '8px 10px', border: '1px solid var(--color-border, #E2E8F0)', borderRadius: 10, fontSize: 13 }}>
              <Link to={`/platform/invoices/${inv.id}`} style={{ fontWeight: 700 }}>{inv.number ?? 'Draft'}</Link>
              <span style={{ flex: 1, minWidth: 120 }}>{formatDate(inv.periodStart)} to {formatDate(inv.periodEnd)}</span>
              <strong>{peso(inv.totalCentavos)}</strong>
              <InvoiceChip invoice={inv} />
            </li>
          ))}
        </ul>
      )}
      </div>
    </section>
  );
};
