import React, { useCallback, useEffect, useState } from 'react';
import { Link, Navigate } from 'react-router-dom';
import { reportsApi } from '../api/profile';
import { FormField, Modal } from '../components/tenant/TenantUi';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import { REPORT_REASONS } from '../types/profile';
import type { MemberReport } from '../types/profile';
import { formatDate } from '../utils/formatDate';

const REASON = Object.fromEntries(REPORT_REASONS.map((r) => [r.key, r.label]));

const ResolveModal: React.FC<{ report: MemberReport; onClose: () => void; onDone: () => void }> = ({ report, onClose, onDone }) => {
  const { success, error: toastError } = useToast();
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      await reportsApi.resolve(report.id, note);
      success('Report resolved', 'It is recorded in the audit trail.');
      onDone();
      onClose();
    } catch (err: any) {
      toastError('Could not resolve', err?.response?.data?.error || 'Please try again.');
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      title="Resolve report"
      subtitle={`About ${report.targetName}. Take any action first (for example suspend the account in Staff & Approvals), then note what you did.`}
      onClose={onClose}
      width={520}
      confirmClose={note !== '' && !busy}
      footer={(requestClose) => (
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose}>Cancel</button>
          <button type="submit" form="resolve-form" className="btn btn-primary" disabled={busy}>{busy ? 'Saving…' : 'Mark as resolved'}</button>
        </>
      )}
    >
      <form id="resolve-form" onSubmit={submit} noValidate>
        <FormField label="What was done? (optional)" htmlFor="rs-note" hint={`${note.length}/300. Only the platform team sees this.`}>
          <textarea id="rs-note" className="form-input" rows={4} maxLength={300} value={note} onChange={(e) => setNote(e.target.value)} style={{ resize: 'vertical' }} />
        </FormField>
      </form>
    </Modal>
  );
};

/** Platform Admin: reports members filed about other members. */
export const PlatformReportsPage: React.FC = () => {
  const { user } = useAuth();
  const [status, setStatus] = useState<'open' | 'resolved'>('open');
  const [reports, setReports] = useState<MemberReport[] | null>(null);
  const [resolving, setResolving] = useState<MemberReport | null>(null);
  const isPlatformAdmin = user?.role === 'super_admin';

  const load = useCallback(() => {
    setReports(null);
    reportsApi.list(status).then(setReports).catch(() => setReports([]));
  }, [status]);
  useEffect(() => { if (isPlatformAdmin) load(); }, [isPlatformAdmin, load]);

  if (!isPlatformAdmin) return <Navigate to="/dashboard" replace />;

  return (
    <div className="app-container" style={{ paddingBottom: 100 }}>
      <h1 style={{ fontSize: 24, fontWeight: 800, color: 'var(--color-dark-green, #0E4A27)', margin: '0 0 4px 0' }}>Member reports</h1>
      <p style={{ fontSize: 14, color: 'var(--color-text-secondary, #64748B)', margin: '0 0 14px 0' }}>Reports members sent about other members. Resolving a report is recorded in the audit trail.</p>

      <div role="tablist" aria-label="Report status" style={{ display: 'flex', gap: 6, marginBottom: 16 }}>
        {(['open', 'resolved'] as const).map((s) => (
          <button key={s} type="button" role="tab" aria-selected={status === s} className={status === s ? 'btn btn-primary' : 'btn btn-secondary'} onClick={() => setStatus(s)}>{s === 'open' ? 'Open' : 'Resolved'}</button>
        ))}
      </div>

      {reports === null && <p role="status">Loading…</p>}
      {reports && reports.length === 0 && <div className="card" style={{ padding: 24, textAlign: 'center' }}>{status === 'open' ? 'No open reports.' : 'No resolved reports yet.'}</div>}
      <div style={{ display: 'grid', gap: 12 }}>
        {(reports ?? []).map((r) => (
          <article key={r.id} className="card" style={{ padding: 16 }}>
            <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between' }}>
              <div style={{ minWidth: 0 }}>
                <div style={{ fontWeight: 800, fontSize: 16 }}>
                  <Link to={`/community/profile/${r.targetId}`}>{r.targetName}</Link> <span style={{ fontSize: 12, fontWeight: 700, color: 'var(--color-text-secondary, #64748B)' }}>({r.targetRole})</span>
                </div>
                <div style={{ fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }}>Reported by {r.reporterName} on {formatDate(r.createdAt)}</div>
              </div>
              <span style={{ fontSize: 12, fontWeight: 800, padding: '3px 10px', borderRadius: 999, background: '#FEF3C7', color: '#92400E' }}>{REASON[r.reason] ?? r.reason}</span>
            </div>
            {r.note && <p style={{ margin: '10px 0 0', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{r.note}</p>}
            {r.status === 'open' ? (
              <button type="button" className="btn btn-primary" style={{ marginTop: 12 }} onClick={() => setResolving(r)}>Resolve</button>
            ) : (
              <p style={{ margin: '10px 0 0', fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }}>Resolved {r.resolvedAt ? formatDate(r.resolvedAt) : ''}{r.resolutionNote ? `: ${r.resolutionNote}` : ''}</p>
            )}
          </article>
        ))}
      </div>
      {resolving && <ResolveModal report={resolving} onClose={() => setResolving(null)} onDone={load} />}
    </div>
  );
};
