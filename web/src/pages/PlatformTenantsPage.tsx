import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { Navigate } from 'react-router-dom';
import { billingApi } from '../api/billing';
import { platformApi } from '../api/tenant';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import { Icon } from '../components/Icon';
import { LocationSelector } from '../components/LocationSelector';
import { PilotBadge } from '../components/billing/BillingUi';
import { AiPlatformPanel } from '../components/ai/AiPlatformPanel';
import { SubscriptionPanel } from '../components/billing/SubscriptionPanel';
import { FormField, InviteOutcome, Modal, StatusChip } from '../components/tenant/TenantUi';
import { saveBlob } from '../utils/download';
import { formatDate } from '../utils/formatDate';
import { MAX_POSITION_LENGTH, roleLabel, STAFF_POSITIONS } from '../utils/roles';
import type { User } from '../types/auth';
import type { Plan } from '../types/billing';
import type { CreateTenantPayload, InviteResult, TenantSummary } from '../types/tenant';

const apiError = (e: any, fallback: string): string => e?.response?.data?.error || fallback;

const seatsText = (t: TenantSummary): string => `${t.staffCount} / ${t.seatLimit > 0 ? t.seatLimit : 'unlimited'}`;

const trialText = (t: TenantSummary): string => {
  if (t.status !== 'trial' || !t.trialEndsAt) return '';
  const days = Math.ceil((new Date(t.trialEndsAt).getTime() - Date.now()) / 86_400_000);
  return days > 0 ? `${days} day${days === 1 ? '' : 's'} left` : 'trial ended';
};

interface CreateForm {
  name: string;
  type: 'municipality' | 'city';
  region: string;
  province: string;
  municipality: string;
  locationCode: string;
  plan: string;
  seatLimit: string;
  status: 'trial' | 'active';
  trialDays: string;
  contactName: string;
  contactEmail: string;
  contactPhone: string;
  adminEmail: string;
  adminFirst: string;
  adminLast: string;
  adminPosition: string;
}

const emptyForm: CreateForm = {
  name: '', type: 'municipality', region: '', province: '', municipality: '', locationCode: '', plan: '', seatLimit: '5', status: 'trial', trialDays: '30',
  contactName: '', contactEmail: '', contactPhone: '', adminEmail: '', adminFirst: '', adminLast: '', adminPosition: '',
};

// Same labelled field as the team dialogs, so every dialog reads alike.
const Field: React.FC<{ label: string; htmlFor: string; help?: string; children: React.ReactNode }> = ({ label, htmlFor, help, children }) => (
  <FormField label={label} htmlFor={htmlFor} hint={help}>
    {children}
  </FormField>
);

const CreateTenantModal: React.FC<{ onClose: () => void; onCreated: () => void }> = ({ onClose, onCreated }) => {
  const { success, error: toastError } = useToast();
  const [form, setForm] = useState<CreateForm>(emptyForm);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [done, setDone] = useState<{ name: string; admin?: InviteResult; planProblem?: string } | null>(null);
  const [plans, setPlans] = useState<Plan[]>([]);
  const set = (patch: Partial<CreateForm>) => setForm((f) => ({ ...f, ...patch }));
  useEffect(() => {
    billingApi.listPlans().then(setPlans).catch(() => setPlans([]));
  }, []);
  const offered = plans.filter((p) => p.active && p.code !== 'legacy' && (p.appliesTo === 'any' || p.appliesTo === form.type));
  const isPilot = form.plan === 'pilot';

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setProblem('');
    const name = form.name.trim() || `${form.municipality} ${form.type === 'city' ? 'City' : 'Municipality'}`.trim();
    if (!form.locationCode || !form.region || !form.municipality) {
      setProblem('Choose the region and the municipality or city.');
      return;
    }
    const adminFilled = [form.adminEmail, form.adminFirst, form.adminLast].some((v) => v.trim());
    if (adminFilled && ![form.adminEmail, form.adminFirst, form.adminLast].every((v) => v.trim())) {
      setProblem('Fill in the admin’s first name, last name and email, or leave all three empty.');
      return;
    }
    const seats = Number(form.seatLimit);
    if (!Number.isInteger(seats) || seats < 1) {
      setProblem('Seats must be a whole number of at least 1.');
      return;
    }
    const payload: CreateTenantPayload = {
      name, type: form.type, region: form.region, province: form.province, municipality: form.municipality, locationCode: form.locationCode,
      seatLimit: seats, status: form.status, trialDays: Number(form.trialDays) || 30,
      contact: { name: form.contactName.trim(), email: form.contactEmail.trim(), phone: form.contactPhone.trim() },
      ...(adminFilled ? { admin: { email: form.adminEmail.trim(), firstName: form.adminFirst.trim(), lastName: form.adminLast.trim(), position: form.adminPosition.trim() } } : {}),
    };
    setBusy(true);
    try {
      const res = await platformApi.createTenant(payload);
      let planProblem: string | undefined;
      if (form.plan) {
        // A second call: the plan decides the status (the free pilot starts active with no end date), so it is applied by the server.
        try {
          await billingApi.updateSubscription(res.tenant.id, { planCode: form.plan });
        } catch (err: any) {
          planProblem = apiError(err, 'The plan could not be assigned.');
        }
      }
      success('Municipality added', `${res.tenant.name} is set up.`);
      setDone({ name: res.tenant.name, admin: res.admin, planProblem });
      onCreated();
    } catch (err: any) {
      const msg = apiError(err, 'Could not create the tenant.');
      setProblem(msg);
      toastError('Could not add municipality', msg);
    } finally {
      setBusy(false);
    }
  };

  if (done) {
    return (
      <Modal title="Municipality added" onClose={onClose}>
        <p style={{ margin: '0 0 12px 0', fontSize: '14px' }}><strong>{done.name}</strong> is ready.</p>
        {done.planProblem && <div role="alert" style={{ margin: '0 0 12px', padding: '10px 12px', borderRadius: '10px', background: '#FEF3C7', border: '1px solid #FDE68A', fontSize: '13px' }}>The plan was not assigned: {done.planProblem} Open the municipality to assign it.</div>}
        {done.admin ? <InviteOutcome result={done.admin} /> : <p style={{ fontSize: '13px', color: 'var(--color-text-secondary)' }}>No admin was invited yet. Open the municipality to invite one.</p>}
        <div style={{ marginTop: '16px', textAlign: 'right' }}>
          <button type="button" className="btn btn-primary" onClick={onClose}>Done</button>
        </div>
      </Modal>
    );
  }

  return (
    <Modal title="Add a municipality or city" onClose={onClose} width={640}>
      <form onSubmit={submit} noValidate>
        <Field label="Place" htmlFor="tenant-place" help="The municipality or city that subscribes. Farmers who register for this place are attached to it.">
          <LocationSelector
            region={form.region}
            province={form.province}
            municipality={form.municipality}
            barangay=""
            excludeBarangay
            onCodeChange={(code) => set({ locationCode: code })}
            onChange={(r, p, m) => set({ region: r, province: p, municipality: m })}
          />
        </Field>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(200px, 1fr))', gap: '12px' }}>
          <Field label="Display name" htmlFor="tenant-name" help="Optional. Defaults to the place name.">
            <input id="tenant-name" className="form-input" value={form.name} maxLength={120} onChange={(e) => set({ name: e.target.value })} placeholder="e.g. Malaybalay City LGU" />
          </Field>
          <Field label="Type" htmlFor="tenant-type">
            <select id="tenant-type" className="form-input" value={form.type} onChange={(e) => set({ type: e.target.value as CreateForm['type'] })}>
              <option value="municipality">Municipality</option>
              <option value="city">City</option>
            </select>
          </Field>
          <Field label="Plan" htmlFor="tenant-plan" help={isPilot ? 'Free pilot: no end date and no seat limit. You can stop it at any time.' : 'Optional. You can assign or change it later.'}>
            <select id="tenant-plan" className="form-input" value={form.plan} onChange={(e) => set({ plan: e.target.value })}>
              <option value="">No plan yet</option>
              {offered.map((p) => <option key={p.code} value={p.code}>{p.name}{p.pilot ? '' : ` (${new Intl.NumberFormat('en-PH', { style: 'currency', currency: 'PHP', maximumFractionDigits: 0 }).format(p.monthlyCentavos / 100)}/month)`}</option>)}
            </select>
          </Field>
          <Field label="Staff seats" htmlFor="tenant-seats" help="Admins plus LGU staff that may sign in.">
            <input id="tenant-seats" className="form-input" type="number" min={1} value={form.seatLimit} onChange={(e) => set({ seatLimit: e.target.value })} />
          </Field>
          {!isPilot && <Field label="Starts as" htmlFor="tenant-status">
            <select id="tenant-status" className="form-input" value={form.status} onChange={(e) => set({ status: e.target.value as CreateForm['status'] })}>
              <option value="trial">Free trial</option>
              <option value="active">Active (paid)</option>
            </select>
          </Field>}
          {!isPilot && form.status === 'trial' && (
            <Field label="Trial days" htmlFor="tenant-trial">
              <input id="tenant-trial" className="form-input" type="number" min={1} max={365} value={form.trialDays} onChange={(e) => set({ trialDays: e.target.value })} />
            </Field>
          )}
        </div>

        <h3 style={{ fontSize: '14px', fontWeight: 800, margin: '14px 0 8px 0' }}>Contact person (optional)</h3>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: '12px' }}>
          <Field label="Name" htmlFor="tenant-cname"><input id="tenant-cname" className="form-input" value={form.contactName} onChange={(e) => set({ contactName: e.target.value })} /></Field>
          <Field label="Email" htmlFor="tenant-cemail"><input id="tenant-cemail" className="form-input" type="email" value={form.contactEmail} onChange={(e) => set({ contactEmail: e.target.value })} /></Field>
          <Field label="Phone" htmlFor="tenant-cphone"><input id="tenant-cphone" className="form-input" value={form.contactPhone} onChange={(e) => set({ contactPhone: e.target.value })} /></Field>
        </div>

        <h3 style={{ fontSize: '14px', fontWeight: 800, margin: '14px 0 4px 0' }}>First Municipal / City Admin</h3>
        <p style={{ fontSize: '12px', color: 'var(--color-text-secondary, #64748B)', margin: '0 0 8px 0' }}>They receive an email to choose their own password, then create the rest of the team.</p>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: '12px' }}>
          <Field label="First name" htmlFor="admin-first"><input id="admin-first" className="form-input" value={form.adminFirst} onChange={(e) => set({ adminFirst: e.target.value })} /></Field>
          <Field label="Last name" htmlFor="admin-last"><input id="admin-last" className="form-input" value={form.adminLast} onChange={(e) => set({ adminLast: e.target.value })} /></Field>
          <Field label="Email" htmlFor="admin-email"><input id="admin-email" className="form-input" type="email" value={form.adminEmail} onChange={(e) => set({ adminEmail: e.target.value })} /></Field>
          <Field label="Position (optional)" htmlFor="admin-position">
            <input id="admin-position" className="form-input" list="position-options" maxLength={MAX_POSITION_LENGTH} value={form.adminPosition} onChange={(e) => set({ adminPosition: e.target.value })} placeholder="e.g. Municipal Agriculturist" autoComplete="off" />
          </Field>
        </div>
        <datalist id="position-options">
          {STAFF_POSITIONS.map((p) => (
            <option key={p.label} value={p.label} />
          ))}
        </datalist>

        {problem && <div role="alert" style={{ margin: '8px 0', padding: '10px 12px', borderRadius: '10px', background: '#FEF2F2', color: '#991B1B', border: '1px solid #FECACA', fontSize: '13px', fontWeight: 600 }}>{problem}</div>}
        <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px', marginTop: '12px' }}>
          <button type="button" className="btn btn-secondary" onClick={onClose}>Cancel</button>
          <button type="submit" className="btn btn-primary" disabled={busy}>{busy ? 'Adding…' : 'Add municipality'}</button>
        </div>
      </form>
    </Modal>
  );
};

type StatusAction = { status: 'active' | 'suspended' | 'cancelled' | 'trial'; label: string; warn?: string };

const TenantDetailModal: React.FC<{ tenant: TenantSummary; onClose: () => void; onChanged: () => void }> = ({ tenant, onClose, onChanged }) => {
  const { success, error: toastError } = useToast();
  const [t, setT] = useState<TenantSummary>(tenant);
  const [staff, setStaff] = useState<User[] | null>(null);
  const [name, setName] = useState(tenant.name);
  const [seats, setSeats] = useState(String(tenant.seatLimit));
  const [extend, setExtend] = useState('');
  const [busy, setBusy] = useState(false);
  const [confirming, setConfirming] = useState<StatusAction['status'] | null>(null);
  const [result, setResult] = useState<InviteResult | null>(null);
  const [adm, setAdm] = useState({ first: '', last: '', email: '', position: '' });

  const loadStaff = useCallback(async () => {
    try {
      setStaff(await platformApi.listStaff(tenant.id));
    } catch (e: any) {
      toastError('Could not load staff', apiError(e, 'Please try again.'));
      setStaff([]);
    }
  }, [tenant.id, toastError]);

  useEffect(() => {
    loadStaff();
  }, [loadStaff]);

  const apply = (next: TenantSummary) => {
    setT(next);
    setName(next.name);
    setSeats(String(next.seatLimit));
    setExtend('');
    onChanged();
  };

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    const payload: Parameters<typeof platformApi.updateTenant>[1] = {};
    if (name.trim() !== t.name) payload.name = name.trim();
    if (Number(seats) !== t.seatLimit) payload.seatLimit = Number(seats);
    if (extend.trim()) payload.extendTrialDays = Number(extend);
    if (Object.keys(payload).length === 0) {
      toastError('Nothing to save', 'Change a field first.');
      return;
    }
    setBusy(true);
    try {
      apply(await platformApi.updateTenant(t.id, payload));
      success('Saved', 'The municipality was updated.');
    } catch (err: any) {
      toastError('Could not save', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  const changeStatus = async (status: StatusAction['status']) => {
    setBusy(true);
    try {
      apply(await platformApi.setStatus(t.id, status));
      setConfirming(null);
      success('Status changed', `Now ${status}.`);
    } catch (err: any) {
      toastError('Could not change status', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  const exportData = async () => {
    setBusy(true);
    try {
      const { blob, filename } = await platformApi.exportData(t.id);
      saveBlob(blob, filename);
      success('Export ready', `Saved ${filename}.`);
    } catch (err: any) {
      toastError('Could not export', err?.message || 'Please try again.');
    } finally {
      setBusy(false);
    }
  };

  const addAdmin = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!adm.first.trim() || !adm.last.trim() || !adm.email.trim()) {
      toastError('Incomplete', 'Enter first name, last name and email.');
      return;
    }
    setBusy(true);
    try {
      setResult(await platformApi.createAdmin(t.id, { email: adm.email.trim(), firstName: adm.first.trim(), lastName: adm.last.trim(), position: adm.position.trim() }));
      setAdm({ first: '', last: '', email: '', position: '' });
      await loadStaff();
      onChanged();
    } catch (err: any) {
      toastError('Could not add admin', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  const resend = async (u: User) => {
    try {
      setResult(await platformApi.resendInvite(u.id));
    } catch (err: any) {
      toastError('Could not resend', apiError(err, 'Please try again.'));
    }
  };

  const isPilot = t.subscription?.planCode === 'pilot';
  const actions: StatusAction[] = (
    [
      t.status !== 'active' && { status: 'active', label: isPilot ? 'Restart pilot' : 'Activate' },
      (t.status === 'active' || t.status === 'trial') && { status: 'suspended', label: isPilot ? 'Stop pilot' : 'Suspend', warn: 'Its admin and staff lose access within a minute. Farmers, buyers and suppliers keep the marketplace.' },
      t.status !== 'cancelled' && { status: 'cancelled', label: isPilot ? 'Cancel pilot' : 'Cancel subscription', warn: 'Its admin and staff lose access, and new registrations are no longer attached to it. You can reactivate it later.' },
      (t.status === 'suspended' || t.status === 'cancelled') && !isPilot && { status: 'trial', label: 'Restart 30-day trial' },
    ] as (StatusAction | false)[]
  ).filter((a): a is StatusAction => a !== false);
  const pendingAction = actions.find((a) => a.status === confirming);

  return (
    <Modal title={t.name} onClose={onClose} width={720}>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px', alignItems: 'center', marginBottom: '12px' }}>
        <StatusChip status={t.effectiveStatus} />
        <span style={{ fontSize: '13px', color: 'var(--color-text-secondary, #64748B)' }}>
          {[t.municipality, t.province, t.region].filter(Boolean).join(', ')} · {trialText(t) || (t.status === 'active' ? `active since ${formatDate(t.activatedAt)}` : '')}
        </span>
      </div>
      <div style={{ display: 'flex', gap: '16px', flexWrap: 'wrap', fontSize: '13px', marginBottom: '14px' }}>
        <span><strong>{t.staffCount}</strong> staff seats</span>
        <span><strong>{t.memberCount}</strong> farmers, buyers, suppliers</span>
        <span><strong>{t.pendingCount}</strong> awaiting approval</span>
      </div>

      <form onSubmit={save} noValidate style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: '12px', alignItems: 'end' }}>
        <Field label="Display name" htmlFor="td-name"><input id="td-name" className="form-input" value={name} maxLength={120} onChange={(e) => setName(e.target.value)} /></Field>
        <Field label="Staff seats (0 = unlimited)" htmlFor="td-seats"><input id="td-seats" className="form-input" type="number" min={0} value={seats} onChange={(e) => setSeats(e.target.value)} /></Field>
        <Field label="Extend trial by (days)" htmlFor="td-extend"><input id="td-extend" className="form-input" type="number" min={1} max={365} value={extend} onChange={(e) => setExtend(e.target.value)} /></Field>
        <div className="sp-actions" style={{ marginBottom: '4px' }}><button type="submit" className="btn btn-primary" disabled={busy}>Save changes</button></div>
      </form>

      <SubscriptionPanel tenant={t} onTenant={apply} />

      <h3 style={{ fontSize: '14px', fontWeight: 800, margin: '18px 0 8px 0' }}>Subscription status</h3>
      <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
        {actions.map((a) => (
          <button key={a.status} type="button" className={a.status === 'active' || a.status === 'trial' ? 'btn btn-secondary' : 'btn'} disabled={busy} onClick={() => (a.warn ? setConfirming(a.status) : changeStatus(a.status))}
            style={a.warn ? { border: '1.5px solid #FCA5A5', color: '#B91C1C', background: 'transparent' } : undefined}>
            {a.label}
          </button>
        ))}
      </div>
      {pendingAction && (
        <div role="alert" style={{ marginTop: '10px', padding: '12px', borderRadius: '10px', background: '#FEF3C7', border: '1px solid #FDE68A', fontSize: '13px' }}>
          <div style={{ fontWeight: 700, marginBottom: '4px' }}>{pendingAction.label}?</div>
          <div style={{ marginBottom: '8px' }}>{pendingAction.warn}</div>
          <button type="button" className="btn btn-primary" disabled={busy} onClick={() => changeStatus(pendingAction.status)}>Yes, {pendingAction.label.toLowerCase()}</button>{' '}
          <button type="button" className="btn btn-secondary" onClick={() => setConfirming(null)}>Keep it as is</button>
        </div>
      )}

      <AiPlatformPanel tenantId={t.id} />

      <h3 style={{ fontSize: '14px', fontWeight: 800, margin: '18px 0 8px 0' }}>Data export</h3>
      <p style={{ margin: '0 0 8px', fontSize: '13px', color: 'var(--color-text-secondary, #64748B)' }}>A zip of spreadsheet files with this municipality's team, programs, applications, prices, audit trail and billing statements. Available for 30 days after a cancellation.</p>
      <button type="button" className="btn btn-secondary" disabled={busy} onClick={exportData}><Icon name="download" /> Export data</button>

      <h3 style={{ fontSize: '14px', fontWeight: 800, margin: '18px 0 8px 0' }}>Admins and staff</h3>
      {staff === null ? (
        <p style={{ fontSize: '13px', color: 'var(--color-text-secondary)' }}>Loading…</p>
      ) : staff.length === 0 ? (
        <p style={{ fontSize: '13px', color: 'var(--color-text-secondary)' }}>No admin yet. Invite one below.</p>
      ) : (
        <ul style={{ listStyle: 'none', padding: 0, margin: 0, display: 'grid', gap: '6px' }}>
          {staff.map((u) => (
            <li key={u.id} style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '8px', padding: '8px 10px', border: '1px solid var(--color-border, #E2E8F0)', borderRadius: '10px', fontSize: '13px' }}>
              <span style={{ flex: 1, minWidth: '160px' }}><strong>{u.firstName} {u.lastName}</strong>{u.position && <><br /><span style={{ fontWeight: 600, color: 'var(--color-dark-green, #166534)', overflowWrap: 'anywhere' }}>{u.position}</span></>}<br /><span style={{ color: 'var(--color-text-secondary, #64748B)' }}>{u.email}</span></span>
              <span>{roleLabel(u.role)}</span>
              {u.mustSetPassword ? <StatusChip status="pending" label="Invite pending" /> : <StatusChip status={u.status} />}
              {u.mustSetPassword && <button type="button" className="btn btn-secondary" style={{ padding: '4px 10px', fontSize: '12px' }} onClick={() => resend(u)}>Resend invite</button>}
            </li>
          ))}
        </ul>
      )}
      {result && <div style={{ marginTop: '10px' }}><InviteOutcome result={result} /></div>}

      <form onSubmit={addAdmin} noValidate style={{ marginTop: '14px', display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))', gap: '10px', alignItems: 'end' }}>
        <Field label="Invite an admin: first name" htmlFor="na-first"><input id="na-first" className="form-input" value={adm.first} onChange={(e) => setAdm({ ...adm, first: e.target.value })} /></Field>
        <Field label="Last name" htmlFor="na-last"><input id="na-last" className="form-input" value={adm.last} onChange={(e) => setAdm({ ...adm, last: e.target.value })} /></Field>
        <Field label="Email" htmlFor="na-email"><input id="na-email" className="form-input" type="email" value={adm.email} onChange={(e) => setAdm({ ...adm, email: e.target.value })} /></Field>
        <Field label="Position (optional)" htmlFor="na-position">
          <input id="na-position" className="form-input" list="na-position-options" maxLength={MAX_POSITION_LENGTH} value={adm.position} onChange={(e) => setAdm({ ...adm, position: e.target.value })} autoComplete="off" />
          <datalist id="na-position-options">
            {STAFF_POSITIONS.map((p) => (
              <option key={p.label} value={p.label} />
            ))}
          </datalist>
        </Field>
        <div style={{ marginBottom: '12px' }}><button type="submit" className="btn btn-secondary" disabled={busy}>Send invite</button></div>
      </form>
    </Modal>
  );
};

export const PlatformTenantsPage: React.FC = () => {
  const { user } = useAuth();
  const { error: toastError } = useToast();
  const [tenants, setTenants] = useState<TenantSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const [query, setQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [creating, setCreating] = useState(false);
  const [openId, setOpenId] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setTenants(await platformApi.listTenants());
      setFailed(false);
    } catch (e: any) {
      setFailed(true);
      toastError('Could not load municipalities', apiError(e, 'Please try again.'));
    } finally {
      setLoading(false);
    }
  }, [toastError]);

  const isPlatformAdmin = user?.role === 'super_admin';
  useEffect(() => {
    if (isPlatformAdmin) load();
  }, [isPlatformAdmin, load]);

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase();
    return tenants.filter(
      (t) =>
        (statusFilter === 'all' || t.effectiveStatus === statusFilter) &&
        (!q || [t.name, t.municipality, t.province ?? '', t.region, t.adminEmail ?? ''].some((v) => v.toLowerCase().includes(q))),
    );
  }, [tenants, query, statusFilter]);

  if (!isPlatformAdmin) return <Navigate to="/dashboard" replace />;
  const open = tenants.find((t) => t.id === openId) ?? null;

  return (
    <div className="app-container" style={{ paddingBottom: '40px' }}>
      <style>{`
        .tenant-table { width: 100%; border-collapse: collapse; }
        .tenant-table th { text-align: left; font-size: 11px; font-weight: 700; color: var(--color-text-secondary, #64748B); text-transform: uppercase; letter-spacing: 0.4px; padding: 10px 14px; border-bottom: 1.5px solid var(--color-border, #E2E8F0); }
        .tenant-table td { padding: 12px 14px; border-bottom: 1px solid var(--color-border, #F1F5F9); font-size: 13px; color: var(--color-text, #0F172A); vertical-align: middle; }
        .tenant-row { cursor: pointer; }
        .tenant-row:hover, .tenant-row:focus-visible { background: rgba(100, 116, 139, 0.12); outline: none; }
        @media (max-width: 760px) {
          .tenant-table thead { display: none; }
          .tenant-table, .tenant-table tbody, .tenant-table tr, .tenant-table td { display: block; width: 100%; }
          .tenant-table tr { border: 1px solid var(--color-border, #E2E8F0); border-radius: 12px; margin-bottom: 10px; padding: 6px 0; background: var(--color-surface, #FFFFFF); }
          .tenant-table td { border: none; padding: 5px 14px; }
        }
      `}</style>

      <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: '12px', flexWrap: 'wrap', marginBottom: '18px' }}>
        <div>
          <h1 style={{ fontSize: '24px', fontWeight: 800, color: 'var(--color-dark-green, #0E4A27)', margin: '0 0 4px 0' }}>Municipalities and cities</h1>
          <p style={{ fontSize: '14px', color: 'var(--color-text-secondary, #64748B)', margin: 0 }}>
            Each subscribing municipality or city has its own admin, staff, approvals, programs and audit trail.
          </p>
        </div>
        <button type="button" className="btn btn-primary" onClick={() => setCreating(true)}>Add municipality</button>
      </div>

      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', marginBottom: '14px' }}>
        <input className="form-input" aria-label="Search municipalities" placeholder="Search by name, place or admin email" value={query} onChange={(e) => setQuery(e.target.value)} style={{ flex: '1 1 240px', minWidth: 0 }} />
        <select className="form-input" aria-label="Filter by status" value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)} style={{ flex: '0 0 180px' }}>
          <option value="all">All statuses</option>
          <option value="active">Active</option>
          <option value="trial">Trial</option>
          <option value="suspended">Suspended</option>
          <option value="cancelled">Cancelled</option>
        </select>
      </div>

      {loading ? (
        <p role="status" style={{ padding: '30px', textAlign: 'center', color: 'var(--color-text-secondary)' }}>Loading…</p>
      ) : failed ? (
        <div role="alert" style={{ padding: '24px', textAlign: 'center' }}>
          <p>Could not load the list.</p>
          <button type="button" className="btn btn-secondary" onClick={() => { setLoading(true); load(); }}>Try again</button>
        </div>
      ) : shown.length === 0 ? (
        <div style={{ padding: '36px 16px', textAlign: 'center', border: '1.5px dashed var(--color-border, #CBD5E1)', borderRadius: '16px', color: 'var(--color-text-secondary)' }}>
          {tenants.length === 0 ? 'No municipalities yet. Add the first one to get started.' : 'No municipality matches your search.'}
        </div>
      ) : (
        <div style={{ background: 'var(--color-surface, #FFFFFF)', border: '1.5px solid var(--color-border, #E2E8F0)', borderRadius: '16px', overflow: 'hidden' }}>
          <table className="tenant-table">
            <thead>
              <tr><th>Municipality / city</th><th>Status</th><th>Plan</th><th>Staff seats</th><th>Members</th><th>Awaiting</th><th>Admin</th></tr>
            </thead>
            <tbody>
              {shown.map((t) => (
                <tr key={t.id} className="tenant-row" tabIndex={0} onClick={() => setOpenId(t.id)} onKeyDown={(e) => (e.key === 'Enter' || e.key === ' ') && setOpenId(t.id)}>
                  <td><strong>{t.name}</strong><br /><span style={{ color: 'var(--color-text-secondary, #64748B)' }}>{[t.municipality, t.province].filter(Boolean).join(', ')}</span></td>
                  <td><StatusChip status={t.effectiveStatus} />{trialText(t) && <div style={{ fontSize: '11px', color: 'var(--color-text-secondary, #64748B)', marginTop: '3px' }}>{trialText(t)}</div>}</td>
                  <td>{t.plan || '—'} {t.subscription?.planCode === 'pilot' && <PilotBadge />}</td>
                  <td>{seatsText(t)}</td>
                  <td>{t.memberCount}</td>
                  <td>{t.pendingCount}</td>
                  <td style={{ wordBreak: 'break-all' }}>{t.adminEmail || <span style={{ color: '#B45309', fontWeight: 600 }}>No admin yet</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {creating && <CreateTenantModal onClose={() => setCreating(false)} onCreated={load} />}
      {open && <TenantDetailModal key={open.id} tenant={open} onClose={() => setOpenId(null)} onChanged={load} />}
    </div>
  );
};
