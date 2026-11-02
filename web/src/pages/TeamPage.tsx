import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { Navigate, useLocation } from 'react-router-dom';
import { adminApi } from '../api/admin';
import { tenantApi } from '../api/tenant';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import { FormField, InviteOutcome, Modal, StatusChip } from '../components/tenant/TenantUi';
import { takeInviteDraft } from '../utils/agribot';
import { formatDate } from '../utils/formatDate';
import { hasPermission, isLguRole, MAX_POSITION_LENGTH, PERM, PERMISSION_LABELS, roleLabel, STAFF_PERMISSIONS, STAFF_POSITIONS, STAFF_PRESETS } from '../utils/roles';
import type { User } from '../types/auth';
import type { InviteMemberPayload, InviteResult, TenantMe } from '../types/tenant';

type Tab = 'invite' | 'staff' | 'pending';

const apiError = (e: any, fallback: string): string => e?.response?.data?.error || fallback;
const MEMBER_ROLES: InviteMemberPayload['role'][] = ['farmer', 'buyer', 'supplier'];

/** Reads pasted rows: email, first name, last name, role (default farmer), barangay (optional). */
const parseRows = (text: string): { rows: InviteMemberPayload[]; skipped: number } => {
  const rows: InviteMemberPayload[] = [];
  let skipped = 0;
  text.split(/\r?\n/).forEach((line, i) => {
    if (!line.trim()) return;
    const cells = line.split(/[,\t;]/).map((c) => c.trim());
    if (i === 0 && /^e-?mail$/i.test(cells[0] ?? '')) return; // header row
    const [email, firstName, lastName, role = 'farmer', barangay = ''] = cells;
    const r = (role || 'farmer').toLowerCase() as InviteMemberPayload['role'];
    if (!email || !firstName || !lastName || !MEMBER_ROLES.includes(r)) {
      skipped++;
      return;
    }
    rows.push({ email, firstName, lastName, role: r, barangay });
  });
  return { rows, skipped };
};

const inputStyle: React.CSSProperties = { width: '100%', boxSizing: 'border-box', padding: '10px 12px', fontSize: '15px', borderRadius: '10px', minHeight: '44px' };
const EMAIL_PATTERN = /^\S+@\S+\.\S+$/;

const sameSet = (a: string[], b: string[]): boolean => a.length === b.length && a.every((p) => b.includes(p));

/** Role cards (one tap for the usual bundles) plus an optional list to fine-tune. The cards mirror the checkboxes. */
const PermissionPicker: React.FC<{ perms: string[]; onChange: (perms: string[]) => void; error?: string }> = ({ perms, onChange, error }) => {
  const activePreset = STAFF_PRESETS.find((p) => sameSet(p.permissions, perms))?.key;
  const [fineTune, setFineTune] = useState(() => perms.length > 0 && !activePreset);
  const selectedLabels = STAFF_PERMISSIONS.filter((p) => perms.includes(p.key)).map((p) => p.label);

  return (
    <fieldset id="st-perms" tabIndex={-1} style={{ border: 'none', padding: 0, margin: 0, outline: 'none' }}>
      <legend style={{ fontSize: '13px', fontWeight: 700, padding: 0, marginBottom: '4px' }}>
        What can they do? <span aria-hidden="true" style={{ color: '#DC2626' }}>*</span>
      </legend>
      <p style={{ margin: '0 0 10px 0', fontSize: '12px', color: 'var(--color-text-secondary, #64748B)' }}>Pick the role that fits. You can fine-tune it below.</p>

      <div role="radiogroup" aria-label="Staff role" style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(210px, 1fr))', gap: '8px' }}>
        {STAFF_PRESETS.map((p) => {
          const on = activePreset === p.key;
          return (
            <button
              key={p.key}
              type="button"
              role="radio"
              aria-checked={on}
              onClick={() => onChange(p.permissions)}
              style={{
                textAlign: 'left', cursor: 'pointer', padding: '10px 12px', borderRadius: '12px', minHeight: '56px',
                gridColumn: p.key === 'full' ? '1 / -1' : undefined, // the superset gets its own row
                border: on ? '2px solid #176B3A' : '1.5px solid var(--color-border, #CBD5E1)',
                background: on ? 'rgba(23,107,58,0.10)' : 'transparent', color: 'var(--color-text, #0F172A)', display: 'flex', gap: '10px', alignItems: 'flex-start',
              }}
            >
              <span aria-hidden="true" style={{ flexShrink: 0, width: '18px', height: '18px', marginTop: '1px', borderRadius: '50%', border: on ? '5px solid #176B3A' : '2px solid var(--color-border, #94A3B8)', boxSizing: 'border-box' }} />
              <span>
                <span style={{ display: 'block', fontSize: '14px', fontWeight: 800 }}>{p.label}</span>
                <span style={{ display: 'block', fontSize: '12px', color: 'var(--color-text-secondary, #64748B)', marginTop: '2px' }}>{p.help}</span>
              </span>
            </button>
          );
        })}
      </div>

      <div aria-live="polite" style={{ marginTop: '10px', fontSize: '13px' }}>
        {perms.length === 0 ? (
          <span style={{ color: error ? '#DC2626' : 'var(--color-text-secondary, #64748B)', fontWeight: error ? 700 : 400 }}>{error || 'Nothing selected yet.'}</span>
        ) : (
          <span>
            <strong>{activePreset ? STAFF_PRESETS.find((p) => p.key === activePreset)?.label : 'Custom access'}</strong>
            <span style={{ color: 'var(--color-text-secondary, #64748B)' }}> · {selectedLabels.join(', ')}</span>
          </span>
        )}
      </div>

      <button
        type="button"
        onClick={() => setFineTune((v) => !v)}
        aria-expanded={fineTune}
        style={{ marginTop: '8px', padding: '4px 0', border: 'none', background: 'transparent', cursor: 'pointer', fontSize: '13px', fontWeight: 700, color: 'var(--color-dark-green, #166534)' }}
      >
        {fineTune ? 'Hide' : 'Fine-tune'} permissions {fineTune ? '▴' : '▾'}
      </button>
      {fineTune && (
        <div style={{ marginTop: '6px', border: '1px solid var(--color-border, #E2E8F0)', borderRadius: '12px', overflow: 'hidden' }}>
          {STAFF_PERMISSIONS.map((p, idx) => {
            const on = perms.includes(p.key);
            return (
              <label
                key={p.key}
                style={{ display: 'grid', gridTemplateColumns: '20px 1fr', gap: '10px', alignItems: 'start', padding: '10px 12px', cursor: 'pointer', borderTop: idx ? '1px solid var(--color-border, #E2E8F0)' : 'none', background: on ? 'rgba(23,107,58,0.06)' : 'transparent' }}
              >
                <input
                  type="checkbox"
                  checked={on}
                  onChange={(e) => onChange(e.target.checked ? [...perms, p.key] : perms.filter((x) => x !== p.key))}
                  style={{ width: '18px', height: '18px', minHeight: 0, margin: '1px 0 0 0', padding: 0, accentColor: '#176B3A' }}
                />
                <span>
                  <span style={{ display: 'block', fontSize: '14px', fontWeight: 700 }}>{p.label}</span>
                  <span style={{ display: 'block', fontSize: '12px', color: 'var(--color-text-secondary, #64748B)' }}>{p.help}</span>
                </span>
              </label>
            );
          })}
        </div>
      )}
    </fieldset>
  );
};

const StaffModal: React.FC<{ staff?: User; onClose: () => void; onSaved: (result?: InviteResult) => void }> = ({ staff, onClose, onSaved }) => {
  const { error: toastError, success } = useToast();
  const editing = !!staff;
  const initial = { first: staff?.firstName ?? '', last: staff?.lastName ?? '', position: staff?.position ?? '', perms: staff?.permissions ?? [] };
  const [first, setFirst] = useState(initial.first);
  const [last, setLast] = useState(initial.last);
  const [email, setEmail] = useState('');
  const [position, setPosition] = useState(initial.position);
  const [perms, setPerms] = useState<string[]>(initial.perms);
  const [busy, setBusy] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [serverError, setServerError] = useState('');

  const dirty = first !== initial.first || last !== initial.last || position !== initial.position || email !== '' || !sameSet(perms, initial.perms);

  const errors = {
    first: first.trim() ? '' : 'Enter a first name.',
    last: last.trim() ? '' : 'Enter a last name.',
    email: editing ? '' : !email.trim() ? 'Enter an email address.' : EMAIL_PATTERN.test(email.trim()) ? '' : 'Enter a valid email address.',
    perms: perms.length ? '' : 'Choose a role or at least one permission.',
  };
  const show = (k: keyof typeof errors) => (submitted ? errors[k] : '');

  // Choosing a suggested position pre-selects its usual permissions, but only while nothing is chosen yet.
  const changePosition = (value: string) => {
    setPosition(value);
    const suggestion = STAFF_POSITIONS.find((p) => p.label === value);
    const bundle = suggestion && STAFF_PRESETS.find((p) => p.key === suggestion.preset);
    if (bundle && perms.length === 0) setPerms(bundle.permissions);
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitted(true);
    setServerError('');
    const firstInvalid = (['first', 'last', 'email', 'perms'] as const).find((k) => errors[k]);
    if (firstInvalid) {
      const target = document.getElementById({ first: 'st-first', last: 'st-last', email: 'st-email', perms: 'st-perms' }[firstInvalid]);
      target?.focus();
      target?.scrollIntoView({ block: 'center', behavior: 'smooth' });
      return;
    }
    setBusy(true);
    try {
      if (staff) {
        await tenantApi.updateStaff(staff.id, { firstName: first.trim(), lastName: last.trim(), position: position.trim(), permissions: perms });
        success('Saved', `${first.trim()} ${last.trim()} was updated.`);
        onSaved();
      } else {
        const res = await tenantApi.createStaff({ email: email.trim(), firstName: first.trim(), lastName: last.trim(), position: position.trim(), permissions: perms });
        onSaved(res);
      }
    } catch (err: any) {
      const msg = apiError(err, 'Something went wrong. Please try again.');
      setServerError(msg);
      toastError(editing ? 'Could not save' : 'Could not add staff', msg);
    } finally {
      setBusy(false);
    }
  };

  const describe = (id: string, hasError: string, hasHint: boolean) => (hasError ? `${id}-err` : hasHint ? `${id}-hint` : undefined);
  const invalid = (msg: string) => (msg ? ({ 'aria-invalid': true, style: { ...inputStyle, borderColor: '#DC2626' } } as const) : ({ style: inputStyle } as const));

  return (
    <Modal
      title={editing ? 'Edit staff member' : 'Add a staff member'}
      subtitle={editing ? staff.email : 'They get an email to choose their own password. You never see or set it.'}
      onClose={onClose}
      confirmClose={dirty && !busy}
      width={640}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={busy}>Cancel</button>
          <button type="submit" form="staff-form" className="btn btn-primary" disabled={busy}>
            {busy ? 'Saving…' : editing ? 'Save changes' : 'Send invitation'}
          </button>
        </>
      )}
    >
      <form id="staff-form" onSubmit={submit} noValidate>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))', gap: '0 14px' }}>
          <FormField label="First name" htmlFor="st-first" required error={show('first')}>
            <input id="st-first" className="form-input" autoFocus autoComplete="given-name" value={first} onChange={(e) => setFirst(e.target.value)} aria-describedby={describe('st-first', show('first'), false)} {...invalid(show('first'))} />
          </FormField>
          <FormField label="Last name" htmlFor="st-last" required error={show('last')}>
            <input id="st-last" className="form-input" autoComplete="family-name" value={last} onChange={(e) => setLast(e.target.value)} aria-describedby={describe('st-last', show('last'), false)} {...invalid(show('last'))} />
          </FormField>
        </div>
        {!editing && (
          <FormField label="Email address" htmlFor="st-email" required error={show('email')} hint="The invitation is sent here.">
            <input id="st-email" className="form-input" type="email" inputMode="email" autoComplete="off" value={email} onChange={(e) => setEmail(e.target.value)} aria-describedby={describe('st-email', show('email'), true)} {...invalid(show('email'))} />
          </FormField>
        )}
        <FormField label="Position in the LGU" htmlFor="st-position" hint="Optional. Pick one or type your own. It is shown next to their name and does not change what they can do.">
          <input
            id="st-position"
            className="form-input"
            list="st-position-options"
            value={position}
            maxLength={MAX_POSITION_LENGTH}
            onChange={(e) => changePosition(e.target.value)}
            placeholder="e.g. Municipal Agriculturist"
            autoComplete="off"
            aria-describedby="st-position-hint"
            style={inputStyle}
          />
          <datalist id="st-position-options">
            {STAFF_POSITIONS.map((p) => (
              <option key={p.label} value={p.label} />
            ))}
          </datalist>
        </FormField>

        <hr style={{ border: 'none', borderTop: '1px solid var(--color-border, #E2E8F0)', margin: '6px 0 16px 0' }} />

        <PermissionPicker perms={perms} onChange={setPerms} error={show('perms')} />

        {serverError && (
          <div role="alert" style={{ marginTop: '14px', padding: '10px 12px', borderRadius: '10px', background: '#FEF2F2', color: '#991B1B', border: '1px solid #FECACA', fontSize: '13px', fontWeight: 600 }}>
            {serverError}
          </div>
        )}
      </form>
    </Modal>
  );
};

export const TeamPage: React.FC = () => {
  const { user } = useAuth();
  const { success, error: toastError } = useToast();
  const location = useLocation();

  const canInvite = hasPermission(user, PERM.usersInvite);
  const canManageStaff = hasPermission(user, PERM.staffManage);
  const allowed = isLguRole(user?.role) && (canInvite || canManageStaff);

  const [tab, setTab] = useState<Tab>(canInvite ? 'invite' : 'staff');
  const [me, setMe] = useState<TenantMe | null>(null);
  const [staff, setStaff] = useState<User[]>([]);
  const [pending, setPending] = useState<User[]>([]);
  const [loading, setLoading] = useState(true);
  const [staffModal, setStaffModal] = useState<{ staff?: User } | null>(null);
  const [outcome, setOutcome] = useState<InviteResult | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);

  // single invite
  const [one, setOne] = useState({ first: '', last: '', email: '', role: 'farmer' as InviteMemberPayload['role'], barangay: '' });
  const [sending, setSending] = useState(false);
  const [draftFromBot, setDraftFromBot] = useState(false);
  // bulk invite
  const [bulkText, setBulkText] = useState('');
  const [bulkResults, setBulkResults] = useState<InviteResult[] | null>(null);
  const parsed = useMemo(() => parseRows(bulkText), [bulkText]);

  const load = useCallback(async () => {
    try {
      const [meRes, inv, st] = await Promise.all([
        tenantApi.me(),
        canInvite ? tenantApi.listInvites() : Promise.resolve([] as User[]),
        canManageStaff ? tenantApi.listStaff() : Promise.resolve([] as User[]),
      ]);
      setMe(meRes);
      setPending(inv);
      setStaff(st);
    } catch (e: any) {
      toastError('Could not load your team', apiError(e, 'Please try again.'));
    } finally {
      setLoading(false);
    }
  }, [canInvite, canManageStaff, toastError]);

  useEffect(() => {
    if (allowed) load();
  }, [allowed, load]);

  // AgriBot may hand over ONE invitation draft. It is read once; the form opens filled in, and nothing is sent until the person
  // checks it and presses Send invitation. (A new navigation, even to this same page, has a new key and reads a new draft.)
  useEffect(() => {
    if (!allowed || !canInvite) return;
    const draft = takeInviteDraft();
    if (!draft) return;
    setTab('invite');
    setOne({ first: draft.firstName, last: draft.lastName, email: draft.email, role: draft.role, barangay: draft.barangay ?? '' });
    setOutcome(null);
    setDraftFromBot(true);
  }, [allowed, canInvite, location.key]);

  if (!allowed) return <Navigate to="/dashboard" replace />;

  const sendOne = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!one.first.trim() || !one.last.trim() || !one.email.trim()) {
      toastError('Incomplete', 'Enter the first name, last name and email.');
      return;
    }
    setSending(true);
    setOutcome(null);
    try {
      const res = await tenantApi.invite({ email: one.email.trim(), firstName: one.first.trim(), lastName: one.last.trim(), role: one.role, barangay: one.barangay.trim() });
      setOutcome(res);
      setDraftFromBot(false);
      setOne({ ...one, first: '', last: '', email: '' });
      load();
    } catch (err: any) {
      toastError('Could not send invitation', apiError(err, 'Please try again.'));
    } finally {
      setSending(false);
    }
  };

  const sendBulk = async () => {
    if (parsed.rows.length === 0) return;
    setSending(true);
    try {
      const res = await tenantApi.bulkInvite(parsed.rows);
      setBulkResults(res);
      const ok = res.filter((r) => r.status !== 'failed').length;
      success('Invitations processed', `${ok} sent, ${res.length - ok} failed.`);
      if (ok > 0) load();
    } catch (err: any) {
      toastError('Could not send invitations', apiError(err, 'Please try again.'));
    } finally {
      setSending(false);
    }
  };

  const resend = async (u: User) => {
    setBusyId(u.id);
    try {
      setOutcome(await tenantApi.resendInvite(u.id));
    } catch (err: any) {
      toastError('Could not resend', apiError(err, 'Please try again.'));
    } finally {
      setBusyId(null);
    }
  };

  const toggleSuspend = async (u: User) => {
    setBusyId(u.id);
    try {
      if (u.status === 'suspended') await adminApi.unsuspendUser(u.id);
      else await adminApi.suspendUser(u.id);
      success(u.status === 'suspended' ? 'Reactivated' : 'Suspended', `${u.firstName} ${u.lastName}`);
      await load();
    } catch (err: any) {
      toastError('Could not change status', apiError(err, 'Please try again.'));
    } finally {
      setBusyId(null);
    }
  };

  const tabs: { key: Tab; label: string; show: boolean }[] = [
    { key: 'invite', label: 'Invite people', show: canInvite },
    { key: 'staff', label: 'Staff', show: canManageStaff },
    { key: 'pending', label: `Pending invites${pending.length ? ` (${pending.length})` : ''}`, show: canInvite },
  ];
  const seatsFull = !!me && me.tenant.seatLimit > 0 && me.seatsUsed >= me.tenant.seatLimit;

  return (
    <div className="app-container" style={{ paddingBottom: '40px' }}>
      <div style={{ marginBottom: '16px' }}>
        <h1 style={{ fontSize: '24px', fontWeight: 800, color: 'var(--color-dark-green, #0E4A27)', margin: '0 0 4px 0' }}>Team &amp; invitations</h1>
        <p style={{ fontSize: '14px', color: 'var(--color-text-secondary, #64748B)', margin: 0 }}>
          {me ? `${me.tenant.name}. ` : ''}Invite farmers, buyers and suppliers{canManageStaff ? ' and manage your LGU staff' : ''}. Everyone chooses their own password from an emailed link.
        </p>
      </div>

      {me && (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: '10px', alignItems: 'center', marginBottom: '16px', padding: '10px 14px', border: '1.5px solid var(--color-border, #E2E8F0)', borderRadius: '14px', background: 'var(--color-surface, #FFFFFF)', fontSize: '13px' }}>
          <StatusChip status={me.effectiveStatus} />
          {me.tenant.status === 'trial' && me.tenant.trialEndsAt && <span>Trial ends {formatDate(me.tenant.trialEndsAt)}</span>}
          <span>Staff seats used: <strong>{me.seatsUsed}</strong> of <strong>{me.tenant.seatLimit > 0 ? me.tenant.seatLimit : 'unlimited'}</strong></span>
          {seatsFull && <span style={{ color: '#B45309', fontWeight: 700 }}>No seats left. Ask the platform administrator to raise the limit.</span>}
        </div>
      )}

      <div role="tablist" style={{ display: 'flex', gap: '6px', flexWrap: 'wrap', marginBottom: '16px' }}>
        {tabs.filter((t) => t.show).map((t) => (
          <button key={t.key} role="tab" aria-selected={tab === t.key} type="button" onClick={() => setTab(t.key)} className={tab === t.key ? 'btn btn-primary' : 'btn btn-secondary'} style={{ padding: '7px 16px' }}>
            {t.label}
          </button>
        ))}
      </div>

      {loading && <p role="status" style={{ color: 'var(--color-text-secondary)' }}>Loading…</p>}

      {outcome && <div style={{ marginBottom: '14px' }}><InviteOutcome result={outcome} /></div>}

      {tab === 'invite' && canInvite && (
        <div style={{ display: 'grid', gap: '18px' }}>
          <form onSubmit={sendOne} noValidate style={{ background: 'var(--color-surface, #FFFFFF)', border: '1.5px solid var(--color-border, #E2E8F0)', borderRadius: '16px', padding: '18px' }}>
            <h2 style={{ fontSize: '16px', fontWeight: 800, margin: '0 0 12px 0' }}>Invite one person</h2>
            {draftFromBot && (
              <div role="status" style={{ marginBottom: '12px', padding: '10px 12px', borderRadius: '10px', background: '#EAF6EE', border: '1px solid #BBF7D0', color: '#14532D', fontSize: '13px', fontWeight: 600 }}>
                AgriBot filled this in for one person. Check the name, email and role. Nothing has been sent: it is only sent when you press Send invitation.
              </div>
            )}
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: '12px' }}>
              <div className="form-group"><label className="form-label" htmlFor="inv-first">First name</label><input id="inv-first" className="form-input" value={one.first} onChange={(e) => setOne({ ...one, first: e.target.value })} /></div>
              <div className="form-group"><label className="form-label" htmlFor="inv-last">Last name</label><input id="inv-last" className="form-input" value={one.last} onChange={(e) => setOne({ ...one, last: e.target.value })} /></div>
              <div className="form-group"><label className="form-label" htmlFor="inv-email">Email</label><input id="inv-email" className="form-input" type="email" value={one.email} onChange={(e) => setOne({ ...one, email: e.target.value })} /></div>
              <div className="form-group">
                <label className="form-label" htmlFor="inv-role">They are a</label>
                <select id="inv-role" className="form-input" value={one.role} onChange={(e) => setOne({ ...one, role: e.target.value as InviteMemberPayload['role'] })}>
                  {MEMBER_ROLES.map((r) => <option key={r} value={r}>{roleLabel(r)}</option>)}
                </select>
              </div>
              <div className="form-group"><label className="form-label" htmlFor="inv-brgy">Barangay (optional)</label><input id="inv-brgy" className="form-input" value={one.barangay} onChange={(e) => setOne({ ...one, barangay: e.target.value })} /></div>
            </div>
            <p style={{ fontSize: '12px', color: 'var(--color-text-secondary, #64748B)', margin: '0 0 12px 0' }}>
              Their account is approved for {me ? me.tenant.municipality : 'your municipality'} as soon as they set a password.
            </p>
            <button type="submit" className="btn btn-primary" data-guide="invite-send" disabled={sending}>{sending ? 'Sending…' : 'Send invitation'}</button>
          </form>

          <div style={{ background: 'var(--color-surface, #FFFFFF)', border: '1.5px solid var(--color-border, #E2E8F0)', borderRadius: '16px', padding: '18px' }}>
            <h2 style={{ fontSize: '16px', fontWeight: 800, margin: '0 0 4px 0' }}>Invite many at once</h2>
            <p style={{ fontSize: '12px', color: 'var(--color-text-secondary, #64748B)', margin: '0 0 10px 0' }}>
              Paste one person per line (copy from a spreadsheet): <code>email, first name, last name, role, barangay</code>. Role is farmer, buyer or supplier (default farmer); barangay is optional. Up to 500 people; large lists keep running if you leave the page.
            </p>
            <textarea aria-label="People to invite" className="form-input" rows={6} value={bulkText} onChange={(e) => { setBulkText(e.target.value); setBulkResults(null); }} placeholder={'juan@example.com, Juan, Dela Cruz, farmer, Casisang\nmaria@example.com, Maria, Santos'} style={{ width: '100%', boxSizing: 'border-box', fontFamily: 'monospace', fontSize: '12px' }} />
            <div style={{ display: 'flex', alignItems: 'center', gap: '12px', flexWrap: 'wrap', marginTop: '8px' }}>
              <button type="button" className="btn btn-primary" disabled={sending || parsed.rows.length === 0 || parsed.rows.length > 500} onClick={sendBulk}>
                {sending ? 'Sending…' : `Send ${parsed.rows.length} invitation${parsed.rows.length === 1 ? '' : 's'}`}
              </button>
              {parsed.skipped > 0 && <span style={{ fontSize: '12px', color: '#B45309', fontWeight: 600 }}>{parsed.skipped} line{parsed.skipped === 1 ? '' : 's'} skipped (missing email or name, or an unknown role)</span>}
              {parsed.rows.length > 500 && <span style={{ fontSize: '12px', color: '#B91C1C', fontWeight: 600 }}>Too many rows: send 500 at a time.</span>}
            </div>
            {bulkResults && (
              <div style={{ marginTop: '14px', maxHeight: '260px', overflowY: 'auto', display: 'grid', gap: '6px' }}>
                {bulkResults.map((r, i) => (
                  <div key={`${r.email}-${i}`}><InviteOutcome result={r} /></div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}

      {tab === 'staff' && canManageStaff && (
        <div>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px', gap: '8px', flexWrap: 'wrap' }}>
            <h2 style={{ fontSize: '16px', fontWeight: 800, margin: 0 }}>Admins and LGU staff</h2>
            <button type="button" className="btn btn-primary" disabled={seatsFull} onClick={() => setStaffModal({})}>Add staff</button>
          </div>
          <div style={{ display: 'grid', gap: '8px' }}>
            {staff.map((u) => (
              <div key={u.id} style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '10px', padding: '12px 14px', border: '1.5px solid var(--color-border, #E2E8F0)', borderRadius: '14px', background: 'var(--color-surface, #FFFFFF)' }}>
                <div style={{ flex: '1 1 200px', minWidth: 0 }}>
                  <div style={{ fontWeight: 700 }}>{u.firstName} {u.lastName}</div>
                  {u.position && <div style={{ fontSize: '12px', fontWeight: 600, color: 'var(--color-dark-green, #166534)', overflowWrap: 'anywhere' }}>{u.position}</div>}
                  <div style={{ fontSize: '12px', color: 'var(--color-text-secondary, #64748B)', wordBreak: 'break-all' }}>{u.email}</div>
                </div>
                <div style={{ flex: '2 1 240px', display: 'flex', flexWrap: 'wrap', gap: '4px' }}>
                  {u.role === 'tenant_admin' ? (
                    <span style={{ fontSize: '12px', fontWeight: 700, color: '#1E40AF' }}>{roleLabel(u.role)}: full access</span>
                  ) : (
                    (u.permissions ?? []).map((p) => (
                      <span key={p} style={{ fontSize: '11px', fontWeight: 600, padding: '2px 8px', borderRadius: '20px', background: '#E2E8F0', color: '#334155' }}>{PERMISSION_LABELS[p] ?? p}</span>
                    ))
                  )}
                </div>
                {u.mustSetPassword ? <StatusChip status="pending" label="Invite pending" /> : <StatusChip status={u.status} />}
                {u.role === 'lgu_staff' && (
                  <div style={{ display: 'flex', gap: '6px' }}>
                    <button type="button" className="btn btn-secondary" style={{ padding: '4px 10px', fontSize: '12px' }} onClick={() => setStaffModal({ staff: u })}>Edit access</button>
                    {u.mustSetPassword && <button type="button" className="btn btn-secondary" style={{ padding: '4px 10px', fontSize: '12px' }} disabled={busyId === u.id} onClick={() => resend(u)}>Resend invite</button>}
                    <button type="button" className="btn btn-secondary" style={{ padding: '4px 10px', fontSize: '12px' }} disabled={busyId === u.id} onClick={() => toggleSuspend(u)}>{u.status === 'suspended' ? 'Reactivate' : 'Suspend'}</button>
                  </div>
                )}
              </div>
            ))}
            {!loading && staff.length === 0 && <p style={{ color: 'var(--color-text-secondary)' }}>No staff yet.</p>}
          </div>
        </div>
      )}

      {tab === 'pending' && canInvite && (
        <div>
          <h2 style={{ fontSize: '16px', fontWeight: 800, margin: '0 0 10px 0' }}>Invitations not yet accepted</h2>
          {pending.length === 0 && !loading && <p style={{ color: 'var(--color-text-secondary)' }}>Nobody is waiting. Invitations expire after 72 hours; resend them from here.</p>}
          <div style={{ display: 'grid', gap: '8px' }}>
            {pending.map((u) => (
              <div key={u.id} style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '10px', padding: '10px 14px', border: '1.5px solid var(--color-border, #E2E8F0)', borderRadius: '14px', background: 'var(--color-surface, #FFFFFF)' }}>
                <div style={{ flex: '1 1 220px', minWidth: 0 }}>
                  <div style={{ fontWeight: 700 }}>{u.firstName} {u.lastName} <span style={{ fontWeight: 500, color: 'var(--color-text-secondary, #64748B)' }}>· {roleLabel(u.role)}</span></div>
                  <div style={{ fontSize: '12px', color: 'var(--color-text-secondary, #64748B)', wordBreak: 'break-all' }}>{u.email} · invited {formatDate(u.createdAt)}</div>
                </div>
                <button type="button" className="btn btn-secondary" style={{ padding: '5px 12px', fontSize: '12px' }} disabled={busyId === u.id} onClick={() => resend(u)}>Resend invite</button>
              </div>
            ))}
          </div>
        </div>
      )}

      {staffModal && (
        <StaffModal
          staff={staffModal.staff}
          onClose={() => setStaffModal(null)}
          onSaved={(res) => {
            setStaffModal(null);
            if (res) setOutcome(res);
            load();
          }}
        />
      )}
    </div>
  );
};
