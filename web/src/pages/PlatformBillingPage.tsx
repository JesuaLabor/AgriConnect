import React, { useCallback, useEffect, useState } from 'react';
import { Link, Navigate } from 'react-router-dom';
import { billingApi } from '../api/billing';
import { overviewApi } from '../api/overview';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import { BillingStyles, InvoiceChip, PilotBadge } from '../components/billing/BillingUi';
import { FormField, Modal } from '../components/tenant/TenantUi';
import type { BillingSettings, Invoice, InvoiceStatus, Plan, PlanPayload } from '../types/billing';
import type { PlatformOverview } from '../types/overview';
import { formatDate } from '../utils/formatDate';
import { peso, pesoInput, toCentavos } from '../utils/money';

type Tab = 'plans' | 'invoices' | 'revenue';

const apiError = (e: any, fallback: string): string => e?.response?.data?.error || fallback;
const srOnly: React.CSSProperties = { position: 'absolute', width: 1, height: 1, overflow: 'hidden', clip: 'rect(0, 0, 0, 0)', whiteSpace: 'nowrap' };
const th: React.CSSProperties = { textAlign: 'left', fontSize: 11, fontWeight: 700, textTransform: 'uppercase', letterSpacing: 0.4, color: 'var(--color-text-secondary, #64748B)', padding: '10px 12px', borderBottom: '1.5px solid var(--color-border, #E2E8F0)' };
const td: React.CSSProperties = { padding: '10px 12px', borderBottom: '1px solid var(--color-border, #F1F5F9)', fontSize: 13, verticalAlign: 'middle' };
const card: React.CSSProperties = { background: 'var(--color-surface, #FFFFFF)', border: '1.5px solid var(--color-border, #E2E8F0)', borderRadius: 16, overflowX: 'auto' };
const grid: React.CSSProperties = { display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(180px, 1fr))', gap: 12 };

interface PlanForm {
  code: string; name: string; description: string; appliesTo: Plan['appliesTo'];
  monthly: string; annual: string; seats: string; extra: string; months: string; active: boolean; sort: string; pilot: boolean; ai: boolean;
}

const formOf = (p?: Plan): PlanForm => ({
  code: p?.code ?? '', name: p?.name ?? '', description: p?.description ?? '', appliesTo: p?.appliesTo ?? 'any',
  monthly: pesoInput(p?.monthlyCentavos ?? 0), annual: pesoInput(p?.annualCentavos ?? 0), seats: String(p?.seatsIncluded ?? 5),
  extra: pesoInput(p?.extraSeatMonthlyCentavos ?? 0), months: String(p?.annualMonths ?? 10), active: p?.active ?? true, sort: String(p?.sort ?? 10), pilot: p?.pilot ?? false, ai: p ? !(p.disabledFeatures ?? []).includes('ai_assistant') : false, // a new plan leaves the assistant out
});

const PlanModal: React.FC<{ plan?: Plan; onClose: () => void; onSaved: () => void }> = ({ plan, onClose, onSaved }) => {
  const { success, error: toastError } = useToast();
  const [f, setF] = useState<PlanForm>(formOf(plan));
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [tried, setTried] = useState(false);
  const [codeTouched, setCodeTouched] = useState(false);
  const set = (patch: Partial<PlanForm>) => setF((x) => ({ ...x, ...patch }));

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setProblem('');
    setTried(true);
    if (!f.name.trim() || (!plan && !/^[a-z0-9][a-z0-9_-]*$/.test(f.code.trim().toLowerCase()))) return;
    const monthly = toCentavos(f.monthly), annual = toCentavos(f.annual), extra = toCentavos(f.extra);
    if (monthly === null || annual === null || extra === null) {
      setProblem('Prices must be amounts in pesos, for example 5000 or 2500.50.');
      return;
    }
    const payload: PlanPayload = {
      name: f.name.trim(), description: f.description.trim(), appliesTo: f.appliesTo, monthlyCentavos: monthly, annualCentavos: annual,
      seatsIncluded: Number(f.seats), extraSeatMonthlyCentavos: extra, annualMonths: Number(f.months), aiAssistant: f.ai, active: f.active, sort: Number(f.sort) || 0,
    };
    setBusy(true);
    try {
      if (plan) await billingApi.updatePlan(plan.code, payload);
      else await billingApi.createPlan({ ...payload, code: f.code.trim().toLowerCase() });
      success(plan ? 'Plan saved' : 'Plan added', 'Invoices already issued keep their amounts.');
      onSaved();
      onClose();
    } catch (err: any) {
      const msg = apiError(err, 'Could not save the plan.');
      setProblem(msg);
      toastError('Could not save the plan', msg);
    } finally {
      setBusy(false);
    }
  };

  const dirty = JSON.stringify(f) !== JSON.stringify(formOf(plan));
  const slug = (v: string) => v.toLowerCase().trim().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 30);
  const codeOk = /^[a-z0-9][a-z0-9_-]*$/.test(f.code.trim().toLowerCase());
  const nameError = tried && !f.name.trim() ? 'Give the plan a name.' : undefined;
  const codeError = tried && !plan && !codeOk ? 'Use lower-case letters, digits, - or _.' : undefined;
  const pesos = (id: string, value: string, key: 'monthly' | 'annual' | 'extra') => (
    <div style={{ position: 'relative' }}>
      <span aria-hidden="true" style={{ position: 'absolute', left: 12, top: '50%', transform: 'translateY(-50%)', fontWeight: 700, color: 'var(--color-text-secondary, #64748B)' }}>₱</span>
      <input id={id} className="form-input" style={{ paddingLeft: 28 }} inputMode="decimal" value={value} disabled={f.pilot} onChange={(e) => set({ [key]: e.target.value })} />
    </div>
  );
  const section: React.CSSProperties = { fontSize: 11, fontWeight: 800, textTransform: 'uppercase', letterSpacing: 0.5, color: 'var(--color-text-secondary, #64748B)', margin: '4px 0 10px' };
  const row: React.CSSProperties = { display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(190px, 1fr))', columnGap: 14, alignItems: 'start' };
  const toggle = (checked: boolean, on: (v: boolean) => void, title: string, text: string) => (
    <label style={{ display: 'flex', gap: 12, alignItems: 'flex-start', padding: '12px 14px', border: `1.5px solid ${checked ? '#22C55E' : 'var(--color-border, #E2E8F0)'}`, borderRadius: 12, cursor: 'pointer', background: checked ? 'rgba(34,197,94,0.07)' : 'transparent' }}>
      <input type="checkbox" checked={checked} onChange={(e) => on(e.target.checked)} style={{ width: 18, height: 18, marginTop: 2, accentColor: '#16A34A', flexShrink: 0 }} />
      <span><span style={{ display: 'block', fontSize: 14, fontWeight: 700 }}>{title}</span><span style={{ display: 'block', fontSize: 12.5, marginTop: 2, color: 'var(--color-text-secondary, #64748B)' }}>{text}</span></span>
    </label>
  );

  return (
    <Modal
      title={plan ? `Edit ${plan.name}` : 'New plan'}
      subtitle={plan ? 'Invoices already issued keep their amounts.' : 'Set the price and what the plan includes. You can edit it later.'}
      onClose={onClose}
      width={680}
      confirmClose={dirty && !busy}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="plan-form" className="btn btn-primary" disabled={busy}>{busy ? 'Saving…' : 'Save plan'}</button>
        </>
      )}
    >
      <form id="plan-form" onSubmit={submit} noValidate>
        <div style={section}>Plan</div>
        <div style={row}>
          <FormField label="Name" htmlFor="pl-name" required error={nameError}>
            <input id="pl-name" className="form-input" value={f.name} maxLength={60} placeholder="e.g. Standard"
              onChange={(e) => set({ name: e.target.value, ...(!plan && !codeTouched ? { code: slug(e.target.value) } : {}) })} />
          </FormField>
          {!plan && (
            <FormField label="Code" htmlFor="pl-code" required error={codeError} hint="Fixed once saved.">
              <input id="pl-code" className="form-input" value={f.code} placeholder="e.g. standard" onChange={(e) => { setCodeTouched(true); set({ code: e.target.value }); }} />
            </FormField>
          )}
          <FormField label="For" htmlFor="pl-for">
            <select id="pl-for" className="form-input" value={f.appliesTo} onChange={(e) => set({ appliesTo: e.target.value as Plan['appliesTo'] })}>
              <option value="any">Municipalities and cities</option>
              <option value="municipality">Municipalities only</option>
              <option value="city">Cities only</option>
            </select>
          </FormField>
        </div>
        <FormField label="Description" htmlFor="pl-desc" hint="Shown to the Platform Admin when choosing a plan. Optional.">
          <input id="pl-desc" className="form-input" value={f.description} maxLength={300} onChange={(e) => set({ description: e.target.value })} />
        </FormField>

        <div style={{ ...section, marginTop: 8 }}>Pricing</div>
        {f.pilot && <div style={{ margin: '0 0 12px', padding: '10px 12px', borderRadius: 10, background: '#EFF6FF', color: '#1E40AF', border: '1px solid #BFDBFE', fontSize: 13 }}>This is the free pilot plan: it has no price and no end date, so the amounts are fixed at ₱0.</div>}
        <div style={row}>
          <FormField label="Monthly price (pesos)" htmlFor="pl-monthly">{pesos('pl-monthly', f.monthly, 'monthly')}</FormField>
          <FormField label="Annual price (pesos)" htmlFor="pl-annual" hint="Base charge of an annual statement.">{pesos('pl-annual', f.annual, 'annual')}</FormField>
        </div>

        <div style={{ ...section, marginTop: 8 }}>Seats</div>
        <div style={row}>
          <FormField label="Seats included" htmlFor="pl-seats" hint="0 means unlimited.">
            <input id="pl-seats" className="form-input" type="number" min={0} value={f.seats} onChange={(e) => set({ seats: e.target.value })} />
          </FormField>
          <FormField label="Extra seat per month (pesos)" htmlFor="pl-extra" hint="Charged per seat above the included ones.">{pesos('pl-extra', f.extra, 'extra')}</FormField>
          <FormField label="Months billed for extra seats" htmlFor="pl-months" hint="On an annual statement (1 to 12).">
            <input id="pl-months" className="form-input" type="number" min={1} max={12} value={f.months} onChange={(e) => set({ months: e.target.value })} />
          </FormField>
        </div>

        <div style={{ ...section, marginTop: 8 }}>Availability</div>
        <div style={{ display: 'grid', gap: 10, marginBottom: 14 }}>
          {toggle(f.active, (v) => set({ active: v }), 'Offered to new tenants', 'Turn off to retire the plan: tenants already on it keep it.')}
          {toggle(f.ai, (v) => set({ ai: v }), 'Includes the AI assistant', 'AgriBot is available to tenants on this plan. They still connect their own AI provider.')}
        </div>
        <div style={{ maxWidth: 220 }}>
          <FormField label="Order in lists" htmlFor="pl-sort" hint="Lower numbers come first.">
            <input id="pl-sort" className="form-input" type="number" value={f.sort} onChange={(e) => set({ sort: e.target.value })} />
          </FormField>
        </div>
        {problem && <div role="alert" style={{ margin: '4px 0 0', padding: '10px 12px', borderRadius: 10, background: '#FEF2F2', color: '#991B1B', border: '1px solid #FECACA', fontSize: 13, fontWeight: 600 }}>{problem}</div>}
      </form>
    </Modal>
  );
};

const PlansTab: React.FC<{ confirmed: boolean }> = ({ confirmed }) => {
  const { error: toastError } = useToast();
  const [plans, setPlans] = useState<Plan[] | null>(null);
  const [editing, setEditing] = useState<Plan | 'new' | null>(null);

  const load = useCallback(async () => {
    try {
      setPlans(await billingApi.listPlans());
    } catch (e: any) {
      toastError('Could not load the plans', apiError(e, 'Please try again.'));
      setPlans([]);
    }
  }, [toastError]);
  useEffect(() => {
    load();
  }, [load]);

  return (
    <div>
      <div style={{ display: 'flex', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap', marginBottom: 12 }}>
        <p style={{ margin: 0, fontSize: 13, color: 'var(--color-text-secondary, #64748B)', maxWidth: 640 }}>
          {confirmed ? 'These are the prices municipalities are billed.' : 'These prices are placeholders. Change them to your real prices; invoices already issued are never affected by an edit.'}
        </p>
        <button type="button" className="btn btn-primary" onClick={() => setEditing('new')}>New plan</button>
      </div>
      {plans === null ? <p role="status">Loading…</p> : (
        <div style={card}>
          <table className="bl-table">
            <thead><tr><th style={th}>Plan</th><th style={th}>For</th><th style={th}>Monthly</th><th style={th}>Annual</th><th style={th}>Seats included</th><th style={th}>Extra seat / month</th><th style={th}>Offered</th><th style={th}><span style={srOnly}>Edit</span></th></tr></thead>
            <tbody>
              {plans.map((p) => (
                <tr key={p.code}>
                  <td data-label="Plan" style={td}><span><strong>{p.name}</strong> {p.pilot && <PilotBadge />}<br /><span style={{ color: 'var(--color-text-secondary, #64748B)', fontSize: 12 }}>{p.code}</span></span></td>
                  <td data-label="For" style={td}>{p.appliesTo === 'any' ? 'All' : p.appliesTo === 'city' ? 'Cities' : 'Municipalities'}</td>
                  <td data-label="Monthly" style={td}>{p.pilot ? 'Free' : peso(p.monthlyCentavos)}</td>
                  <td data-label="Annual" style={td}>{p.pilot ? 'Free' : peso(p.annualCentavos)}</td>
                  <td data-label="Seats included" style={td}>{p.seatsIncluded === 0 ? 'Unlimited' : p.seatsIncluded}</td>
                  <td data-label="Extra seat / month" style={td}>{p.pilot ? '—' : peso(p.extraSeatMonthlyCentavos)}</td>
                  <td data-label="Offered" style={td}>{p.active ? 'Yes' : 'No'}</td>
                  <td data-label="" style={td}><button type="button" className="btn btn-secondary" style={{ padding: '4px 12px', fontSize: 12 }} onClick={() => setEditing(p)} aria-label={`Edit ${p.name}`}>Edit</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {editing && <PlanModal plan={editing === 'new' ? undefined : editing} onClose={() => setEditing(null)} onSaved={load} />}
    </div>
  );
};

const PayModal: React.FC<{ invoice: Invoice; onClose: () => void; onDone: () => void }> = ({ invoice, onClose, onDone }) => {
  const { success, error: toastError } = useToast();
  const [method, setMethod] = useState('Bank transfer');
  const [reference, setReference] = useState('');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      await billingApi.payInvoice(invoice.id, { method: method.trim(), reference: reference.trim(), note: note.trim() });
      success('Payment recorded', `${invoice.number} is paid and the subscription was extended.`);
      onDone();
      onClose();
    } catch (err: any) {
      toastError('Could not record the payment', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal title={`Mark ${invoice.number} as paid`} subtitle={`${invoice.tenantName}, ${peso(invoice.totalCentavos)}`} onClose={onClose}>
      <form onSubmit={submit} noValidate>
        <FormField label="How was it paid?" htmlFor="pay-method"><input id="pay-method" className="form-input" value={method} maxLength={40} onChange={(e) => setMethod(e.target.value)} /></FormField>
        <FormField label="Reference number" htmlFor="pay-ref" hint="A bank reference, check number or receipt number. Add a note instead if there is none."><input id="pay-ref" className="form-input" value={reference} maxLength={100} onChange={(e) => setReference(e.target.value)} /></FormField>
        <FormField label="Note (optional)" htmlFor="pay-note"><input id="pay-note" className="form-input" value={note} maxLength={300} onChange={(e) => setNote(e.target.value)} /></FormField>
        <p style={{ fontSize: 12, color: 'var(--color-text-secondary, #64748B)' }}>A recorded payment cannot be changed here, so check the amount and the reference first.</p>
        <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
          <button type="button" className="btn btn-secondary" onClick={onClose}>Cancel</button>
          <button type="submit" className="btn btn-primary" disabled={busy}>{busy ? 'Saving…' : 'Record payment'}</button>
        </div>
      </form>
    </Modal>
  );
};

const VoidModal: React.FC<{ invoice: Invoice; onClose: () => void; onDone: () => void }> = ({ invoice, onClose, onDone }) => {
  const { success, error: toastError } = useToast();
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      await billingApi.voidInvoice(invoice.id, reason.trim());
      success('Statement voided', 'The record and its number stay in the books.');
      onDone();
      onClose();
    } catch (err: any) {
      toastError('Could not void', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal title={`Void ${invoice.number ?? 'draft statement'}`} subtitle={invoice.tenantName} onClose={onClose}>
      <form onSubmit={submit} noValidate>
        <FormField label="Why is it voided?" htmlFor="void-reason"><input id="void-reason" className="form-input" value={reason} maxLength={300} onChange={(e) => setReason(e.target.value)} /></FormField>
        <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
          <button type="button" className="btn btn-secondary" onClick={onClose}>Keep it</button>
          <button type="submit" className="btn" disabled={busy || !reason.trim()} style={{ border: '1.5px solid #FCA5A5', color: '#B91C1C', background: 'transparent' }}>Void statement</button>
        </div>
      </form>
    </Modal>
  );
};

const InvoicesTab: React.FC<{ confirmed: boolean }> = ({ confirmed }) => {
  const { success, error: toastError } = useToast();
  const [status, setStatus] = useState<InvoiceStatus | ''>('');
  const [list, setList] = useState<Invoice[] | null>(null);
  const [paying, setPaying] = useState<Invoice | null>(null);
  const [voiding, setVoiding] = useState<Invoice | null>(null);
  const [busyId, setBusyId] = useState('');

  const load = useCallback(async () => {
    try {
      setList(await billingApi.listInvoices({ status }));
    } catch (e: any) {
      toastError('Could not load the statements', apiError(e, 'Please try again.'));
      setList([]);
    }
  }, [status, toastError]);
  useEffect(() => {
    load();
  }, [load]);

  const issue = async (inv: Invoice) => {
    setBusyId(inv.id);
    try {
      const out = await billingApi.issueInvoice(inv.id);
      success('Statement issued', `${out.number} was sent to ${inv.tenantName}.`);
      await load();
    } catch (e: any) {
      toastError('Could not issue', apiError(e, 'Please try again.'));
    } finally {
      setBusyId('');
    }
  };

  return (
    <div>
      <div style={{ display: 'flex', gap: 10, marginBottom: 12, flexWrap: 'wrap', alignItems: 'center' }}>
        <select className="form-input" aria-label="Filter by status" value={status} onChange={(e) => setStatus(e.target.value as InvoiceStatus | '')} style={{ flex: '0 0 190px' }}>
          <option value="">All statements</option>
          <option value="draft">Drafts</option>
          <option value="issued">Issued</option>
          <option value="paid">Paid</option>
          <option value="void">Void</option>
        </select>
        <span style={{ fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }}>Drafts are created from a municipality's plan, on the Municipalities page.</span>
      </div>
      {list === null ? <p role="status">Loading…</p> : list.length === 0 ? (
        <div style={{ padding: '30px 16px', textAlign: 'center', border: '1.5px dashed var(--color-border, #CBD5E1)', borderRadius: 16 }}>No billing statements yet.</div>
      ) : (
        <div style={card}>
          <table className="bl-table">
            <thead><tr><th style={th}>Number</th><th style={th}>Municipality</th><th style={th}>Period</th><th style={th}>Total</th><th style={th}>Due</th><th style={th}>Status</th><th style={th}><span style={srOnly}>Actions</span></th></tr></thead>
            <tbody>
              {list.map((inv) => (
                <tr key={inv.id}>
                  <td data-label="Number" style={td}><Link to={`/platform/invoices/${inv.id}`} style={{ fontWeight: 700 }}>{inv.number ?? 'Draft'}</Link></td>
                  <td data-label="Municipality" style={td}>{inv.tenantName}</td>
                  <td data-label="Period" style={td}>{formatDate(inv.periodStart)} to {formatDate(inv.periodEnd)}</td>
                  <td data-label="Total" style={td}><strong>{peso(inv.totalCentavos)}</strong></td>
                  <td data-label="Due" style={td}>{formatDate(inv.dueAt)}</td>
                  <td data-label="Status" style={td}><InvoiceChip invoice={inv} /></td>
                  <td data-label="" style={{ ...td, whiteSpace: 'nowrap' }}>
                    {inv.status === 'draft' && <button type="button" className="btn btn-primary" style={{ padding: '4px 12px', fontSize: 12, marginRight: 6 }} disabled={busyId === inv.id || !confirmed} title={confirmed ? undefined : 'Prices are placeholders'} onClick={() => issue(inv)}>Issue</button>}
                    {inv.status === 'issued' && <button type="button" className="btn btn-primary" style={{ padding: '4px 12px', fontSize: 12, marginRight: 6 }} onClick={() => setPaying(inv)}>Mark paid</button>}
                    {(inv.status === 'draft' || inv.status === 'issued') && <button type="button" className="btn btn-secondary" style={{ padding: '4px 12px', fontSize: 12 }} onClick={() => setVoiding(inv)}>Void</button>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {paying && <PayModal invoice={paying} onClose={() => setPaying(null)} onDone={load} />}
      {voiding && <VoidModal invoice={voiding} onClose={() => setVoiding(null)} onDone={load} />}
    </div>
  );
};

const Tile: React.FC<{ label: string; value: React.ReactNode; hint?: string; warn?: boolean }> = ({ label, value, hint, warn }) => (
  <div style={{ padding: '14px 16px', borderRadius: 14, border: '1.5px solid var(--color-border, #E2E8F0)', background: 'var(--color-surface, #FFFFFF)' }}>
    <div style={{ fontSize: 11, fontWeight: 700, textTransform: 'uppercase', letterSpacing: 0.4, color: 'var(--color-text-secondary, #64748B)' }}>{label}</div>
    <div style={{ fontSize: 26, fontWeight: 800, lineHeight: 1.2, color: warn ? '#B45309' : 'inherit' }}>{value}</div>
    {hint && <div style={{ fontSize: 12, color: 'var(--color-text-secondary, #64748B)' }}>{hint}</div>}
  </div>
);

const RevenueTab: React.FC = () => {
  const [data, setData] = useState<PlatformOverview | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    overviewApi.get().then(setData).catch(() => setFailed(true));
  }, []);
  if (failed) return <div role="alert" style={{ fontSize: 13, color: '#991B1B' }}>The revenue figures could not be loaded.</div>;
  if (!data) return <p role="status">Loading…</p>;
  const b = data.billing;
  return (
    <div>
      <div style={grid}>
        <Tile label="Monthly recurring revenue" value={peso(b.mrrCentavos)} hint="active paying municipalities, before tax" />
        <Tile label="Outstanding" value={peso(b.outstandingCentavos)} hint="issued and not yet paid" />
        <Tile label="Overdue" value={peso(b.overdueCentavos)} hint={`${b.overdueCount} statement${b.overdueCount === 1 ? '' : 's'}`} warn={b.overdueCount > 0} />
        <Tile label="Paying" value={b.paying} hint="on a paid plan" />
        <Tile label="On the free pilot" value={b.pilots} />
        <Tile label="No plan yet" value={b.withoutPlan} hint="active or trial, nothing assigned" warn={b.withoutPlan > 0} />
      </div>
      <p style={{ marginTop: 14, fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }}>
        {data.jobs.lastRunAt ? `The daily reminders last ran ${new Date(data.jobs.lastRunAt).toLocaleString('en-PH', { dateStyle: 'medium', timeStyle: 'short' })}${data.jobs.lastError ? `, with an error: ${data.jobs.lastError}` : '.'}` : 'The daily reminders have not run yet. They need the scheduler to call the jobs endpoint.'}
      </p>
    </div>
  );
};

export const PlatformBillingPage: React.FC = () => {
  const { user } = useAuth();
  const [tab, setTab] = useState<Tab>('plans');
  const [settings, setSettings] = useState<BillingSettings | null>(null);
  const isPlatformAdmin = user?.role === 'super_admin';

  useEffect(() => {
    if (isPlatformAdmin) billingApi.settings().then(setSettings).catch(() => setSettings(null));
  }, [isPlatformAdmin]);

  if (!isPlatformAdmin) return <Navigate to="/dashboard" replace />;
  const confirmed = settings?.pricesConfirmed ?? false;
  const tabs: { key: Tab; label: string }[] = [{ key: 'plans', label: 'Plans' }, { key: 'invoices', label: 'Billing statements' }, { key: 'revenue', label: 'Revenue' }];

  return (
    <div className="app-container" style={{ paddingBottom: 100 }}>
      <BillingStyles />
      <h1 style={{ fontSize: 24, fontWeight: 800, color: 'var(--color-dark-green, #0E4A27)', margin: '0 0 4px 0' }}>Billing</h1>
      <p style={{ fontSize: 14, color: 'var(--color-text-secondary, #64748B)', margin: '0 0 14px 0' }}>Plans, billing statements and revenue. A billing statement is not an official receipt.</p>

      {settings && !confirmed && (
        <div role="status" style={{ marginBottom: 14, padding: '12px 14px', borderRadius: 12, background: '#FEF3C7', border: '1px solid #FDE68A', fontSize: 13, color: '#78350F' }}>
          <strong>Plan prices are placeholders.</strong> You can edit plans and create draft statements, but a statement cannot be issued until the server has <code>BILLING_PRICES_CONFIRMED=true</code>.
        </div>
      )}

      <div role="tablist" aria-label="Billing" style={{ display: 'flex', gap: 6, marginBottom: 16, flexWrap: 'wrap' }}>
        {tabs.map((t) => (
          <button key={t.key} type="button" role="tab" aria-selected={tab === t.key} className={tab === t.key ? 'btn btn-primary' : 'btn btn-secondary'} onClick={() => setTab(t.key)}>{t.label}</button>
        ))}
      </div>

      {tab === 'plans' && <PlansTab confirmed={confirmed} />}
      {tab === 'invoices' && <InvoicesTab confirmed={confirmed} />}
      {tab === 'revenue' && <RevenueTab />}
    </div>
  );
};
