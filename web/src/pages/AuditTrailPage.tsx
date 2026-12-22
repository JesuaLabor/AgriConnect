import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Navigate } from 'react-router-dom';
import { auditApi } from '../api/audit';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import { Skeleton } from '../components/Skeleton';
import { UserAvatar } from '../components/UserAvatar';
import type { AuditEntry, AuditOutcome } from '../types/audit';
import { hasPermission, isLguRole, PERM } from '../utils/roles';
import { platformApi } from '../api/tenant';
import type { TenantSummary } from '../types/tenant';
import { Icon } from '../components/Icon';

import { CloseButton } from '../components/CloseButton';
const ACTION_LABELS: Record<string, string> = {
  'user.approve': 'Approved account',
  'user.reject': 'Rejected account',
  'user.suspend': 'Suspended account',
  'user.unsuspend': 'Reinstated account',
  'user.create': 'Created staff account',
  'user.update': 'Updated staff details',
  'user.invite': 'Invited a person',
  'invite.accept': 'Accepted an invitation',
  'role.assign': 'Changed staff permissions',
  'tenant.create': 'Added a municipality',
  'tenant.update': 'Updated a municipality',
  'tenant.status': 'Changed subscription status',
  'tenant.plan_assign': 'Assigned a plan',
  'tenant.pilot_convert': 'Converted a pilot to a paid plan',
  'tenant.export': 'Exported the municipality data',
  'plan.create': 'Added a plan',
  'plan.update': 'Edited a plan',
  'invoice.create': 'Created a billing statement',
  'invoice.issue': 'Issued a billing statement',
  'invoice.pay': 'Recorded a payment',
  'invoice.void': 'Voided a billing statement',
  'billing.reminder': 'Sent a billing reminder',
  'ai.connect': 'Connected an AI provider',
  'ai.update': 'Changed the AI assistant settings',
  'ai.disconnect': 'Removed the AI connection',
  'ai.test': 'Tested the AI connection',
  'ai.platform_switch': 'Switched the AI assistant on or off for a municipality',
  'report.resolve': 'Resolved a member report',
  'farm.submit': 'A farmer sent a farm for checking',
  'farm.verify': 'Verified a farm',
  'farm.reject': 'Sent a farm back',
  'farm.revoke': 'Withdrew a farm verification',
  'farm.update': 'A farmer changed a farm',
  'farm.delete': 'A farmer removed a farm',
  'farm.list_view': 'Opened the farm list',
  'farm.export': 'Downloaded the farm list',
  'farm.assist_create': 'Marked a farm with a farmer',
  'farm.assist_update': 'Changed a farm marked with a farmer',
  'farm.assist_delete': 'Removed a farm marked with a farmer',
  'tenant.settings': 'Changed a municipality setting',
  'guide.publish': 'Published a field guide',
  'guide.update': 'Edited a field guide',
  'guide.archive': 'Archived a field guide',
  'program.create': 'Created program',
  'program.status': 'Changed program status',
  'program.draft_delete': 'Deleted program draft',
  'program.list_upload': 'Posted beneficiary list',
  'program.list_replace': 'Replaced beneficiary list',
  'program.list_remove': 'Removed beneficiary list',
  'program.list_view': 'Opened beneficiary list',
  'audit.view': 'Opened the audit trail',
  'auth.session_revoke': 'Signed a device out',
  'auth.sessions_revoke_others': 'Signed every other device out',
  'auth.lockout': 'Sign-in refused: too many failures',
  'auth.email_verify': 'Confirmed an e-mail address',
  'system.job_run': 'Daily jobs ran',
  'system.reseal': 'Re-encrypted stored secrets',
  'ai.budget_reached': 'Assistant daily limit reached',
  'privacy.accept': 'Accepted the privacy notice',
  'me.export': 'Downloaded their own data',
  'account.delete_request': 'Asked to delete their account',
  'account.delete_cancel': 'Cancelled an account deletion',
  'account.anonymize': 'Account data removed after deletion',
  'application.review': 'Reviewed application',
  'price.record': 'Recorded market price',
  'price.update': 'Edited a market price',
  'price.delete': 'Deleted a market price',
  'crop.create': 'Added a crop',
  'crop.update': 'Edited a crop',
  'crop.retire': 'Retired a crop',
  'crop.reactivate': 'Brought back a crop',
  'crop.assign': 'Linked old prices to a crop',
  'crop.request': 'Requested a crop',
  'crop.request_approve': 'Approved a crop request',
  'crop.request_reject': 'Declined a crop request',
  'auth.login': 'Signed in',
  'auth.login_failed': 'Failed sign-in',
  'auth.password_reset': 'Reset password',
  'auth.password_change': 'Changed password',
  'system.seed_admin': 'Created initial admin',
};

const ACTION_GROUPS: { value: string; label: string }[] = [
  { value: 'all', label: 'All activity' },
  { value: 'user.*', label: 'Accounts' },
  { value: 'program.*', label: 'Programs' },
  { value: 'application.*', label: 'Applications' },
  { value: 'price.*', label: 'Market prices' },
  { value: 'crop.*', label: 'Crop catalog' },
  { value: 'auth.*', label: 'Sign-ins & passwords' },
  { value: 'role.*', label: 'Staff permissions' },
  { value: 'tenant.*', label: 'Municipalities' },
  { value: 'plan.*', label: 'Plans' },
  { value: 'invoice.*', label: 'Billing statements' },
  { value: 'billing.*', label: 'Billing reminders' },
  { value: 'ai.*', label: 'AI assistant' },
];

const OUTCOME_STYLE: Record<AuditOutcome, { label: React.ReactNode; bg: string; color: string; border: string }> = {
  success: { label: '✓ Success', bg: '#F0FDF4', color: '#166534', border: '#BBF7D0' },
  denied: { label: '⊘ Denied', bg: '#FFFBEB', color: '#92400E', border: '#FDE68A' },
  failed: { label: <><Icon name="close" /> Failed</>, bg: '#FEF2F2', color: '#991B1B', border: '#FECACA' },
};

const ROLE_LABELS: Record<string, string> = {
  super_admin: 'Platform Admin',
  lgu_staff: 'LGU Staff',
  tenant_admin: 'Municipal / City Admin',
  system: 'System',
};

const PAGE_SIZE = 25;

const controlStyle: React.CSSProperties = {
  padding: '9px 12px',
  borderRadius: '10px',
  border: '1.5px solid var(--color-border, #CBD5E1)',
  fontSize: '13px',
  fontWeight: 600,
  backgroundColor: 'var(--color-surface, #FFFFFF)',
  color: 'var(--color-text, #0F172A)',
};

const labelOf = (action: string) => ACTION_LABELS[action] || action;

const formatTime = (iso: string) =>
  new Date(iso).toLocaleString('en-PH', { dateStyle: 'medium', timeStyle: 'short' });

const initialsOf = (name: string) =>
  name
    .split(' ')
    .filter(Boolean)
    .slice(0, 2)
    .map((p) => p[0]?.toUpperCase())
    .join('') || '?';

function useDebounced<T>(value: T, ms: number): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setDebounced(value), ms);
    return () => clearTimeout(t);
  }, [value, ms]);
  return debounced;
}

const OutcomeBadge: React.FC<{ outcome: AuditOutcome }> = ({ outcome }) => {
  const s = OUTCOME_STYLE[outcome] || OUTCOME_STYLE.failed;
  return (
    <span
      style={{
        display: 'inline-block',
        fontSize: '12px',
        fontWeight: 700,
        padding: '2px 10px',
        borderRadius: '20px',
        background: s.bg,
        color: s.color,
        border: `1px solid ${s.border}`,
        whiteSpace: 'nowrap',
      }}
    >
      {s.label}
    </span>
  );
};

const DetailRow: React.FC<{ label: string; children: React.ReactNode }> = ({ label, children }) => (
  <div style={{ marginBottom: '14px' }}>
    <div style={{ fontSize: '11px', fontWeight: 700, color: '#64748B', textTransform: 'uppercase', letterSpacing: '0.4px' }}>
      {label}
    </div>
    <div style={{ fontSize: '14px', color: 'var(--color-text, #0F172A)', marginTop: '2px', wordBreak: 'break-word' }}>{children}</div>
  </div>
);

const DetailDrawer: React.FC<{ entry: AuditEntry; onClose: () => void }> = ({ entry, onClose }) => {
  const closeRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);

  // Move focus into the dialog, restore it on close, close on Esc and keep Tab inside the panel.
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    closeRef.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        onClose();
        return;
      }
      if (e.key !== 'Tab' || !panelRef.current) return;
      const focusable = panelRef.current.querySelectorAll<HTMLElement>('button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])');
      if (focusable.length === 0) return;
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      if (e.shiftKey && document.activeElement === first) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && document.activeElement === last) {
        e.preventDefault();
        first.focus();
      }
    };
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('keydown', onKey);
      previous?.focus?.();
    };
  }, [onClose]);

  const place = [entry.municipality, entry.province, entry.region].filter(Boolean).join(', ');

  return (
    <div className="audit-backdrop" onClick={onClose}>
      <div
        ref={panelRef}
        className="audit-drawer"
        role="dialog"
        aria-modal="true"
        aria-labelledby="audit-drawer-title"
        onClick={(e) => e.stopPropagation()}
      >
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: '12px', marginBottom: '18px' }}>
          <div>
            <h2 id="audit-drawer-title" style={{ fontSize: '18px', fontWeight: 800, color: 'var(--color-dark-green, #0E4A27)', margin: 0 }}>
              {labelOf(entry.action)}
            </h2>
            <div style={{ marginTop: '6px' }}>
              <OutcomeBadge outcome={entry.outcome} />
            </div>
          </div>
          <CloseButton onClick={onClose} label="Close details" />
        </div>

        <DetailRow label="When">{formatTime(entry.timestamp)}</DetailRow>
        <DetailRow label="Performed by">
          {entry.actorName} <span style={{ color: '#64748B' }}>({[ROLE_LABELS[entry.actorRole] || entry.actorRole, entry.actorPosition].filter(Boolean).join(' · ')})</span>
        </DetailRow>
        {entry.targetLabel && <DetailRow label="Target">{entry.targetLabel}</DetailRow>}
        {place && <DetailRow label="Jurisdiction">{place}</DetailRow>}
        {entry.changes && Object.keys(entry.changes).length > 0 && (
          <DetailRow label="Changes">
            {Object.entries(entry.changes).map(([field, [before, after]]) => (
              <div key={field}>
                <strong>{field}</strong>: {before || '—'} → {after || '—'}
              </div>
            ))}
          </DetailRow>
        )}
        {entry.note && <DetailRow label="Note">{entry.note}</DetailRow>}
        {entry.ip && <DetailRow label="IP address">{entry.ip}</DetailRow>}
        {entry.userAgent && <DetailRow label="Device">{entry.userAgent}</DetailRow>}
        {entry.requestId && <DetailRow label="Request ID">{entry.requestId}</DetailRow>}
      </div>
    </div>
  );
};

export const AuditTrailPage: React.FC = () => {
  const { user } = useAuth();
  const { success, error: toastError } = useToast();

  const isSuperAdmin = user?.role === 'super_admin';
  // A municipality's team needs the audit.view permission; the server enforces it and shows only its own tenant.
  const allowed = isSuperAdmin || (isLguRole(user?.role) && hasPermission(user, PERM.auditView));

  const [group, setGroup] = useState('all');
  const [outcome, setOutcome] = useState('all');
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [role, setRole] = useState('all');
  const [qInput, setQInput] = useState('');
  const [muniInput, setMuniInput] = useState('');
  const [tenantId, setTenantId] = useState('all');
  const [tenants, setTenants] = useState<TenantSummary[]>([]);
  const q = useDebounced(qInput.trim(), 350);
  const municipality = useDebounced(muniInput.trim(), 350);

  const [items, setItems] = useState<AuditEntry[]>([]);
  const [nextCursor, setNextCursor] = useState('');
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [failed, setFailed] = useState(false);
  const [selected, setSelected] = useState<AuditEntry | null>(null);
  const [retentionDays, setRetentionDays] = useState<number | null>(null);
  const [exporting, setExporting] = useState(false);
  const [reloadKey, setReloadKey] = useState(0); // bumped by the retry button to refetch with the same filters
  const requestSeq = useRef(0);

  const buildParams = useCallback(
    (cursor?: string) => ({
      action: group === 'all' ? undefined : group,
      outcome: outcome === 'all' ? undefined : outcome,
      role: isSuperAdmin && role !== 'all' ? role : undefined,
      municipality: isSuperAdmin && municipality ? municipality : undefined,
      tenantId: isSuperAdmin && tenantId !== 'all' ? tenantId : undefined,
      from: from || undefined,
      to: to || undefined,
      q: q || undefined,
      limit: PAGE_SIZE,
      cursor,
    }),
    [group, outcome, role, municipality, tenantId, from, to, q, isSuperAdmin],
  );

  // The Platform Admin's municipality filter lists every tenant.
  useEffect(() => {
    if (!isSuperAdmin) return;
    platformApi.listTenants().then(setTenants).catch(() => setTenants([]));
  }, [isSuperAdmin]);

  // First page: reruns whenever a filter changes; a counter drops responses from superseded requests.
  useEffect(() => {
    if (!allowed) return;
    const seq = ++requestSeq.current;
    setLoading(true);
    setFailed(false);
    auditApi
      .list(buildParams())
      .then((page) => {
        if (seq !== requestSeq.current) return;
        setItems(page.items || []);
        setNextCursor(page.nextCursor || '');
        setRetentionDays(page.retentionDays ?? null);
      })
      .catch((e: any) => {
        if (seq !== requestSeq.current) return;
        setFailed(true);
        setItems([]);
        setNextCursor('');
        toastError('Failed to Load Audit Trail', e?.response?.data?.error || 'Please try again.');
      })
      .finally(() => {
        if (seq === requestSeq.current) setLoading(false);
      });
  }, [allowed, buildParams, toastError, reloadKey]);

  const loadMore = async () => {
    if (!nextCursor || loadingMore) return;
    const seq = requestSeq.current;
    setLoadingMore(true);
    try {
      const page = await auditApi.list(buildParams(nextCursor));
      if (seq !== requestSeq.current) return;
      setItems((prev) => [...prev, ...(page.items || [])]);
      setNextCursor(page.nextCursor || '');
    } catch (e: any) {
      toastError('Failed to Load More', e?.response?.data?.error || 'Please try again.');
    } finally {
      setLoadingMore(false);
    }
  };

  const closeDrawer = useCallback(() => setSelected(null), []);

  if (!user) return null;
  if (!allowed) return <Navigate to="/dashboard" replace />;

  const scope = isSuperAdmin
    ? 'All jurisdictions'
    : `${user.municipality || 'Your municipality'}${user.province ? `, ${user.province}` : ''}`;
  const exportCsv = async () => {
    setExporting(true);
    try {
      const { limit: _limit, cursor: _cursor, ...filters } = buildParams();
      const { blob, filename, rows, truncated } = await auditApi.exportCsv(filters);
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = filename;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      if (truncated) toastError('Export is incomplete', `Only the first ${rows.toLocaleString()} entries were exported. Choose a shorter date range.`);
      else success('Export ready', `${rows.toLocaleString()} entries saved to ${filename}.`);
    } catch (e: any) {
      toastError('Could not export', e?.message || 'Please try again.');
    } finally {
      setExporting(false);
    }
  };

  const hasFilters = group !== 'all' || outcome !== 'all' || role !== 'all' || from || to || qInput || muniInput || tenantId !== 'all';

  return (
    <div className="app-container" style={{ paddingBottom: '40px' }}>
      <style>{`
        .audit-table { width: 100%; border-collapse: collapse; }
        .audit-table th { text-align: left; font-size: 11px; font-weight: 700; color: var(--color-text-secondary, #64748B); text-transform: uppercase; letter-spacing: 0.4px; padding: 10px 14px; border-bottom: 1.5px solid var(--color-border, #E2E8F0); }
        .audit-table td { padding: 12px 14px; border-bottom: 1px solid var(--color-border, #F1F5F9); font-size: 13px; color: var(--color-text, #0F172A); vertical-align: middle; }
        .audit-row { cursor: pointer; }
        .audit-row:hover, .audit-row:focus-visible { background: rgba(100, 116, 139, 0.12); outline: none; }
        .audit-row:focus-visible { box-shadow: inset 0 0 0 2px #176B3A; }
        .audit-backdrop { position: fixed; inset: 0; background: rgba(15, 23, 42, 0.45); z-index: 1000; display: flex; justify-content: flex-end; }
        .audit-drawer { background: var(--color-surface, #FFFFFF); color: var(--color-text, #0F172A); width: min(440px, 100%); height: 100%; overflow-y: auto; padding: 22px; box-shadow: -8px 0 30px rgba(0,0,0,0.15); }
        .sr-only-audit { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
        @media (max-width: 640px) {
          .audit-table thead { display: none; }
          .audit-table, .audit-table tbody, .audit-table tr, .audit-table td { display: block; width: 100%; }
          .audit-table tr { border: 1px solid var(--color-border, #E2E8F0); border-radius: 12px; margin-bottom: 10px; padding: 6px 0; background: var(--color-surface, #FFFFFF); }
          .audit-table td { border: none; padding: 5px 14px; }
          .audit-table td[data-label]::before { content: attr(data-label); display: block; font-size: 10px; font-weight: 700; color: var(--color-text-secondary, #64748B); text-transform: uppercase; letter-spacing: 0.4px; }
          .audit-backdrop { align-items: flex-end; }
          .audit-drawer { width: 100%; height: auto; max-height: 85vh; border-radius: 18px 18px 0 0; }
        }
      `}</style>

      <div style={{ marginBottom: '22px' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '8px', marginBottom: '4px', flexWrap: 'wrap' }}>
          <span
            style={{
              fontSize: '12px',
              fontWeight: 700,
              padding: '3px 10px',
              borderRadius: '20px',
              background: '#F0FDF4',
              color: '#166534',
              border: '1px solid #BBF7D0',
            }}
          >
            <Icon name="shield" /> Accountability Record
          </span>
          <span style={{ fontSize: '13px', color: '#64748B', fontWeight: 600 }}>{scope}</span>
        </div>
        <h1 data-guide="audit-title" style={{ fontSize: '24px', fontWeight: 800, color: 'var(--color-dark-green, #0E4A27)', margin: '4px 0', lineHeight: 1.2 }}>Audit Trail</h1>
        <p style={{ fontSize: '14px', color: '#64748B', margin: 0 }}>
          A read-only record of who approved, suspended, reviewed or published what, and when. Entries cannot be edited or deleted.
          {retentionDays !== null && (retentionDays > 0 ? ` Entries are kept for ${retentionDays} days.` : ' Entries are kept indefinitely.')}
        </p>
      </div>

      <div
        style={{
          background: 'var(--color-surface, #FFFFFF)',
          padding: '16px 20px',
          borderRadius: '16px',
          border: '1.5px solid var(--color-border, #E2E8F0)',
          marginBottom: '20px',
          display: 'flex',
          gap: '12px',
          flexWrap: 'wrap',
          alignItems: 'center',
        }}
      >
        <select aria-label="Activity type" value={group} onChange={(e) => setGroup(e.target.value)} style={controlStyle}>
          {ACTION_GROUPS.map((g) => (
            <option key={g.value} value={g.value}>
              {g.label}
            </option>
          ))}
        </select>
        <select aria-label="Outcome" value={outcome} onChange={(e) => setOutcome(e.target.value)} style={controlStyle}>
          <option value="all">All outcomes</option>
          <option value="success">Success</option>
          <option value="denied">Denied</option>
          <option value="failed">Failed</option>
        </select>
        {isSuperAdmin && (
          <>
            <select aria-label="Performed by role" value={role} onChange={(e) => setRole(e.target.value)} style={controlStyle}>
              <option value="all">All roles</option>
              <option value="tenant_admin">Municipal / City Admin</option>
              <option value="lgu_staff">LGU Staff</option>
              <option value="super_admin">Platform Admin</option>
            </select>
            <select aria-label="Municipality or city" value={tenantId} onChange={(e) => setTenantId(e.target.value)} style={controlStyle}>
              <option value="all">All municipalities</option>
              <option value="none">Platform-level</option>
              {tenants.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name}
                </option>
              ))}
            </select>
            <input
              type="text"
              aria-label="Municipality"
              placeholder="Municipality"
              value={muniInput}
              onChange={(e) => setMuniInput(e.target.value)}
              style={{ ...controlStyle, minWidth: '150px' }}
            />
          </>
        )}
        <label style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '12px', fontWeight: 700, color: '#64748B' }}>
          From
          <input type="date" value={from} max={to || undefined} onChange={(e) => setFrom(e.target.value)} style={controlStyle} />
        </label>
        <label style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '12px', fontWeight: 700, color: '#64748B' }}>
          To
          <input type="date" value={to} min={from || undefined} onChange={(e) => setTo(e.target.value)} style={controlStyle} />
        </label>
        <input
          type="search"
          aria-label="Search by staff member or target"
          placeholder="Search staff member or target..."
          value={qInput}
          onChange={(e) => setQInput(e.target.value)}
          style={{ ...controlStyle, flex: 1, minWidth: '200px' }}
        />
        <button
          type="button"
          onClick={exportCsv}
          disabled={!from || !to || exporting}
          data-guide="audit-export"
          title={!from || !to ? 'Choose a From and To date to export' : 'Download the entries in this date range as a CSV file'}
          style={{ ...controlStyle, cursor: !from || !to || exporting ? 'not-allowed' : 'pointer', opacity: !from || !to ? 0.6 : 1, color: '#176B3A', fontWeight: 700 }}
        >
          {exporting ? 'Preparing…' : 'Export CSV'}
        </button>
        {hasFilters && (
          <button
            type="button"
            onClick={() => {
              setGroup('all');
              setOutcome('all');
              setRole('all');
              setFrom('');
              setTo('');
              setQInput('');
              setMuniInput('');
              setTenantId('all');
            }}
            style={{ ...controlStyle, cursor: 'pointer', color: '#176B3A' }}
          >
            Clear filters
          </button>
        )}
      </div>

      <div className="card" style={{ padding: 0, borderRadius: '16px', border: '1.5px solid #E2E8F0', overflow: 'hidden' }}>
        {loading ? (
          <div style={{ padding: '16px' }} aria-busy="true" aria-label="Loading audit entries">
            <Skeleton variant="rounded" height={44} count={6} style={{ marginBottom: '10px' }} />
          </div>
        ) : failed ? (
          <div role="alert" style={{ padding: '40px 20px', textAlign: 'center', color: '#991B1B', fontWeight: 600 }}>
            Could not load the audit trail.
            <div style={{ marginTop: '12px' }}>
              <button type="button" onClick={() => setReloadKey((k) => k + 1)} style={{ ...controlStyle, cursor: 'pointer' }}>
                Try again
              </button>
            </div>
          </div>
        ) : items.length === 0 ? (
          <div style={{ padding: '48px 20px', textAlign: 'center', color: '#64748B' }}>
            <div style={{ fontSize: '32px', marginBottom: '8px' }}><Icon name="list" /></div>
            <div style={{ fontWeight: 700 }}>No activity matches these filters</div>
            <div style={{ fontSize: '13px', marginTop: '4px' }}>
              Actions such as approvals, suspensions and program changes will appear here as they happen.
            </div>
          </div>
        ) : (
          <table className="audit-table">
            <caption className="sr-only-audit">Audit trail entries, newest first. Press Enter on a row for details.</caption>
            <thead>
              <tr>
                <th scope="col">When</th>
                <th scope="col">Performed by</th>
                <th scope="col">Action</th>
                <th scope="col">Target</th>
                <th scope="col">Outcome</th>
              </tr>
            </thead>
            <tbody>
              {items.map((it) => (
                <tr
                  key={it.id}
                  className="audit-row"
                  tabIndex={0}
                  onClick={() => setSelected(it)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault();
                      setSelected(it);
                    }
                  }}
                >
                  <td data-label="When" style={{ whiteSpace: 'nowrap' }}>
                    {formatTime(it.timestamp)}
                  </td>
                  <td data-label="Performed by">
                    <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
                      <UserAvatar name={it.actorName} initials={initialsOf(it.actorName)} size={32} fontSize="12px" />
                      <div>
                        <div style={{ fontWeight: 700 }}>{it.actorName}</div>
                        <div style={{ fontSize: '11px', color: '#64748B' }}>{[ROLE_LABELS[it.actorRole] || it.actorRole, it.actorPosition].filter(Boolean).join(' · ')}</div>
                      </div>
                    </div>
                  </td>
                  <td data-label="Action" style={{ fontWeight: 600 }}>
                    {labelOf(it.action)}
                  </td>
                  <td data-label="Target">{it.targetLabel || '—'}</td>
                  <td data-label="Outcome">
                    <OutcomeBadge outcome={it.outcome} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      {!loading && !failed && nextCursor && (
        <div style={{ textAlign: 'center', marginTop: '16px' }}>
          <button
            type="button"
            onClick={loadMore}
            disabled={loadingMore}
            style={{ ...controlStyle, cursor: loadingMore ? 'wait' : 'pointer', padding: '10px 22px', color: '#176B3A' }}
          >
            {loadingMore ? 'Loading…' : 'Load more'}
          </button>
        </div>
      )}

      {selected && <DetailDrawer entry={selected} onClose={closeDrawer} />}
    </div>
  );
};
