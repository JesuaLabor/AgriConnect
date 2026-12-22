import React, { Suspense, lazy, useCallback, useEffect, useMemo, useState } from 'react';
import axios from 'axios';
import { Navigate } from 'react-router-dom';
import { Icon } from '../components/Icon';
import { useAuth } from '../contexts/AuthContext';
import { useToast } from '../contexts/ToastContext';
import { FormField, Modal } from '../components/tenant/TenantUi';
import { teamFarmsApi } from '../api/farms';
import { getImageUrl } from '../api';
import { medianText } from '../utils/farmFunnel';
import type { TeamFarm, FarmStats } from '../types/farm';
import { AssistPanel } from '../components/farms/AssistPanel';
import { daysWaiting, medianVsTarget, oldestFirst, pastTargetLabel } from '../utils/farmTarget';
import { FarmMapView } from '../components/farms/FarmMapView';
import { CHECK_LABEL, RESULT_LABEL, STATUS_LABEL, flaggedCount, statusTone, visitProblem } from '../components/farms/farmUtils';
import { FIELD_MAP } from '../components/field/mapConfig';
import '../components/calendar/calendar.css';
import '../components/field/fieldReport.css';
import '../components/farms/farms.css';

const FarmsOverviewMap = lazy(() => import('../components/farms/FarmsOverviewMap').then((m) => ({ default: m.FarmsOverviewMap })));

type Tab = 'submitted' | 'verified' | 'rejected';
const TABS: { key: Tab; label: string }[] = [
  { key: 'submitted', label: 'Waiting' },
  { key: 'verified', label: 'Verified' },
  { key: 'rejected', label: 'Sent back' },
];
const PAGE = 50;

const reasonOf = (err: unknown): string => (axios.isAxiosError(err) && typeof err.response?.data?.error === 'string' ? err.response.data.error : '');
const when = (iso?: string): string => (iso ? new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' }) : '');

export const LGUFarmVerificationPage: React.FC = () => {
  const { user } = useAuth();
  const { success, error } = useToast();
  const [tab, setTab] = useState<Tab>('submitted');
  const [farms, setFarms] = useState<TeamFarm[] | null>(null);
  const [more, setMore] = useState(false);
  const [failed, setFailed] = useState(false);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [stats, setStats] = useState<FarmStats | null>(null);
  const [deciding, setDeciding] = useState<'verify' | 'reject' | 'revoke' | null>(null);
  const [visited, setVisited] = useState('');
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [exporting, setExporting] = useState(false);
  const [assisting, setAssisting] = useState(false);

  const isTeam = user?.role === 'tenant_admin' || user?.role === 'lgu_staff';

  const load = useCallback(async (t: Tab) => {
    setFarms(null);
    setFailed(false);
    try {
      const raw = await teamFarmsApi.list({ status: t, limit: PAGE });
      const page = t === 'submitted' ? oldestFirst(raw) : raw; // the farm that has waited longest first
      setFarms(page);
      setMore(page.length === PAGE);
      setSelectedId((cur) => (page.some((f) => f.id === cur) ? cur : page[0]?.id ?? null));
    } catch {
      setFailed(true);
    }
  }, []);
  useEffect(() => {
    if (isTeam) void load(tab);
  }, [isTeam, tab, load]);

  const showMore = async () => {
    if (!farms?.length) return;
    try {
      const next = await teamFarmsApi.list({ status: tab, limit: PAGE, before: farms[farms.length - 1].id });
      setFarms((cur) => (tab === 'submitted' ? oldestFirst([...(cur ?? []), ...next]) : [...(cur ?? []), ...next]));
      setMore(next.length === PAGE);
    } catch {
      error('Could not load more', 'Check your connection and try again.');
    }
  };

  const selected = useMemo(() => farms?.find((f) => f.id === selectedId) ?? null, [farms, selectedId]);

  // the Platform Admin has no farm access at all (the API refuses too)
  useEffect(() => {
    if (!isTeam || (tab !== 'verified' && tab !== 'submitted')) return;
    let live = true;
    teamFarmsApi.stats().then((s) => { if (live) setStats(s); }).catch(() => { if (live) setStats(null); });
    return () => { live = false; };
  }, [tab, isTeam]);

  if (!isTeam) return <Navigate to="/dashboard" replace />;

  const target = stats?.targetDays;
  const now = Date.now();
  const marker = (f: TeamFarm): string | null => (f.status === 'submitted' ? pastTargetLabel(daysWaiting(f.submittedAt, now), target) : null);

  if (assisting) {
    return (
      <div className="app-container fin-page farms-page">
        <AssistPanel onBack={() => setAssisting(false)} />
      </div>
    );
  }

  const close = () => {
    setDeciding(null);
    setReason('');
    setVisited('');
    setProblem('');
  };

  const decide = async () => {
    if (!selected || !deciding || busy) return;
    const bad = deciding === 'verify' ? visitProblem(visited) : reason.trim().length < 3 ? 'Give the farmer a reason of at least 3 characters.' : '';
    if (bad) {
      setProblem(bad);
      return;
    }
    setBusy(true);
    setProblem('');
    try {
      if (deciding === 'verify') await teamFarmsApi.verify(selected.id, selected.version, visited || undefined);
      else if (deciding === 'revoke') await teamFarmsApi.revoke(selected.id, selected.version, reason.trim());
      else await teamFarmsApi.reject(selected.id, selected.version, reason.trim());
      success(deciding === 'verify' ? 'Farm verified' : deciding === 'revoke' ? 'Verification withdrawn' : 'Farm sent back', selected.name);
      close();
      void load(tab);
    } catch (err) {
      if (axios.isAxiosError(err) && err.response?.status === 409) {
        error('This farm changed', 'The farmer edited it or someone else decided it. The list was reloaded.');
        close();
        void load(tab);
      } else {
        setProblem(reasonOf(err) || 'We could not save the decision. Check your connection and try again.');
      }
    } finally {
      setBusy(false);
    }
  };

  const download = async (format: 'csv' | 'geojson') => {
    setExporting(true);
    try {
      const blob = await teamFarmsApi.export(format, tab);
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `farms-${tab}.${format === 'csv' ? 'csv' : 'geojson'}`;
      a.click();
      URL.revokeObjectURL(url);
    } catch {
      error('Export failed', 'Try again in a moment. Exports are limited to 10 an hour.');
    } finally {
      setExporting(false);
    }
  };

  return (
    <div className="app-container fin-page farms-page">
      <div className="fin-head">
        <div>
          <h1 className="fin-title">Farm Verification</h1>
          <p className="fin-sub">Farms your municipality's farmers marked on the map and sent for checking.</p>
        </div>
        <div className="farms-card-actions">
          <button type="button" className="btn btn-primary" onClick={() => setAssisting(true)}><Icon name="users" /> Help a farmer mark a farm</button>
          <button type="button" className="btn btn-secondary" disabled={exporting} onClick={() => void download('csv')}><Icon name="download" /> Download CSV</button>
          <button type="button" className="btn btn-secondary" disabled={exporting} onClick={() => void download('geojson')}><Icon name="download" /> Download GeoJSON</button>
        </div>
      </div>
      <p className="fr-privacy"><Icon name="lock" /> These outlines are people's land. Only you and your colleagues with this permission see them, and every download is recorded.</p>
      <p className="farms-note">A desk review shows a farm is plausible and consistent with what the farmer told us. It does not prove who owns the land.</p>

      <div className="farms-tabs" role="tablist" aria-label="Farm status">
        {TABS.map((t) => (
          <button key={t.key} type="button" role="tab" id={`farm-tab-${t.key}`} aria-selected={tab === t.key} aria-controls="farm-panel" className="farms-tab" onClick={() => setTab(t.key)}>{t.label}</button>
        ))}
      </div>

      <div id="farm-panel" role="tabpanel" aria-labelledby={`farm-tab-${tab}`}>
        {failed && <div className="cal-alert cal-alert--error" role="alert"><span>We could not load the farms.</span><button type="button" className="btn btn-secondary" onClick={() => void load(tab)}>Try again</button></div>}
        {tab === 'submitted' && stats?.funnel && (
          <section className="farms-stats" aria-label="Farms and applications in numbers">
            <ul className="farms-files">
              <li><span>Waiting for you</span><span className="farms-meta">{stats.funnel.submitted}</span></li>
              <li><span>Verified</span><span className="farms-meta">{stats.funnel.verified}</span></li>
              <li><span>Sent back</span><span className="farms-meta">{stats.funnel.sentBack}</span></li>
              <li><span>Program applications</span><span className="farms-meta">{stats.funnel.applications} ({stats.funnel.applicationsWithFarm} with a farm)</span></li>
              <li><span>Median time to decide a farm (last 30 days)</span><span className="farms-meta">{medianText(stats.funnel)}{medianVsTarget(stats.funnel.medianDecisionHours, target) ? `, ${medianVsTarget(stats.funnel.medianDecisionHours, target)}` : ''}</span></li>
            </ul>
          </section>
        )}
        {tab === 'verified' && stats && stats.farms > 0 && (
          <section className="farms-stats" aria-label="Verified farms in numbers">
            <p className="farms-meta"><strong>{stats.farms}</strong> verified {stats.farms === 1 ? 'farm' : 'farms'} · <strong>{stats.areaHa.toFixed(2)}</strong> ha in total</p>
            <div className="farms-stats-grid">
              <div>
                <h3 className="farms-label">By barangay</h3>
                <ul className="farms-files">
                  {stats.byBarangay.slice(0, 8).map((b) => <li key={`${b.code ?? ''}${b.name}`}><span>{b.name}</span><span className="farms-meta">{b.farms} · {b.areaHa.toFixed(2)} ha</span></li>)}
                </ul>
              </div>
              <div>
                <h3 className="farms-label">By crop</h3>
                <ul className="farms-files">
                  {stats.byCrop.slice(0, 8).map((c) => <li key={c.crop}><span>{c.crop}</span><span className="farms-meta">{c.farms}</span></li>)}
                </ul>
              </div>
            </div>
          </section>
        )}
        {!farms && !failed && <p className="farms-note" role="status" aria-busy="true">Loading farms...</p>}
        {farms && farms.length === 0 && (
          <div className="farms-empty"><p><strong>{tab === 'submitted' ? 'No farms are waiting.' : tab === 'verified' ? 'No farm is verified yet.' : 'No farm was sent back.'}</strong></p></div>
        )}
        {farms && farms.length > 0 && (
          <div className="farms-split">
            <div>
              <ul className="farms-rows" aria-label={`${TABS.find((t) => t.key === tab)!.label} farms`}>
                {farms.map((f) => (
                  <li key={f.id}>
                    <button type="button" className="farms-row" aria-current={f.id === selectedId} onClick={() => setSelectedId(f.id)}>
                      <strong>{f.name}</strong>
                      <span className="farms-meta">{f.farmerName}{f.barangay ? `, ${f.barangay}` : ''} · {f.areaHa.toFixed(2)} ha</span>
                      <span>
                        <span className={`farms-chip farms-chip--${statusTone(f.status)}`}>{STATUS_LABEL[f.status]}</span>{' '}
                        {marker(f) && <><span className="farms-chip farms-chip--warn">{marker(f)}</span>{' '}</>}
                        {flaggedCount(f.checks) > 0 && <span className="farms-chip farms-chip--warn">{flaggedCount(f.checks)} to look at</span>}
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
              {more && <button type="button" className="btn btn-secondary" style={{ marginTop: 10 }} onClick={() => void showMore()}>Show more</button>}
            </div>

            <div className="farms-detail" aria-live="polite">
              {FIELD_MAP.ready && farms.length > 1 && (
                <Suspense fallback={<div className="fr-map farms-overview" role="status" aria-busy="true"><span className="cal-sr">Loading the map</span></div>}>
                  <FarmsOverviewMap farms={farms} selectedId={selectedId} onSelect={setSelectedId} />
                </Suspense>
              )}
              {selected && (
                <>
                  <div className="farms-card-head">
                    <h2 className="farms-card-name">{selected.name}</h2>
                    <span className={`farms-chip farms-chip--${statusTone(selected.status)}`}>{STATUS_LABEL[selected.status]}</span>
                  </div>
                  <p className="farms-meta">
                    {selected.farmerName}{selected.barangay ? `, ${selected.barangay}` : ''} · {selected.areaHa.toFixed(2)} ha{selected.crops?.length ? ` · ${selected.crops.join(', ')}` : ''}
                    {selected.submittedAt ? ` · sent ${when(selected.submittedAt)}` : ''}
                  </p>
                  {selected.evidence && selected.evidence.length > 0 && (
                    <>
                      <h3 className="farms-label">Files from the farmer</h3>
                      <ul className="farms-files">
                        {selected.evidence.map((f) => (
                          <li key={f.url}>
                            <a href={getImageUrl(f.url)} target="_blank" rel="noopener noreferrer">{f.name}</a>
                            <span className="farms-meta">{f.kind === 'document' ? 'Document' : 'Photo'}</span>
                          </li>
                        ))}
                      </ul>
                    </>
                  )}
                  {farms.length <= 1 && <FarmMapView ring={selected.ring} id={selected.id} />}
                  <h3 className="farms-label">Automatic checks</h3>
                  <ul className="farms-checks">
                    {selected.checks.map((c) => (
                      <li key={c.key} className={`farms-check${c.result === 'flag' ? ' farms-check--flag' : ''}`}>
                        <strong>{CHECK_LABEL[c.key]}</strong><strong>{RESULT_LABEL[c.result]}</strong>
                        <span>{c.message}</span>
                      </li>
                    ))}
                  </ul>
                  {selected.decisionNote && <p className="farms-reason"><strong>Reason given:</strong> {selected.decisionNote}</p>}
                  {selected.visited && <p className="farms-meta">Seen on site {when(selected.visited)}.</p>}
                  {selected.status === 'submitted' && (
                    <div className="farms-card-actions">
                      <button type="button" className="btn btn-primary" onClick={() => setDeciding('verify')}><Icon name="shield" /> Verify</button>
                      <button type="button" className="btn btn-secondary" onClick={() => setDeciding('reject')}><Icon name="undo" /> Send back</button>
                    </div>
                  )}
                  {selected.status === 'verified' && (
                    <div className="farms-card-actions">
                      <button type="button" className="btn btn-secondary" onClick={() => setDeciding('revoke')}><Icon name="undo" /> Withdraw verification</button>
                    </div>
                  )}
                </>
              )}
            </div>
          </div>
        )}
      </div>

      {deciding && selected && (
        <Modal
          title={deciding === 'verify' ? 'Verify this farm?' : deciding === 'revoke' ? 'Withdraw this verification?' : 'Send this farm back?'}
          subtitle={selected.name}
          onClose={close}
          width={520}
          footer={(requestClose) => (
            <>
              <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={busy}>Cancel</button>
              <button type="button" className="btn btn-primary" onClick={() => void decide()} disabled={busy}>{busy ? 'Saving...' : deciding === 'verify' ? 'Verify farm' : deciding === 'revoke' ? 'Withdraw verification' : 'Send back'}</button>
            </>
          )}
        >
          {deciding === 'verify' ? (
            <>
              <p>You are saying this farm looks plausible and consistent. The farmer is told.</p>
              <FormField label="Visited on site (optional)" htmlFor="farm-visited" hint="The day someone from the municipality saw the farm, if they did.">
                <input id="farm-visited" type="date" className="form-input" value={visited} onChange={(e) => setVisited(e.target.value)} max={new Date().toISOString().slice(0, 10)} />
              </FormField>
            </>
          ) : (
            <FormField label="Reason the farmer will read" htmlFor="farm-reason" required hint="3 to 300 characters. Say what to fix, for example which side of the outline looks wrong.">
              <textarea id="farm-reason" className="form-input" rows={4} maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} />
            </FormField>
          )}
          {problem && <div className="cal-alert cal-alert--error fr-problem" role="alert"><span>{problem}</span></div>}
        </Modal>
      )}
    </div>
  );
};

export default LGUFarmVerificationPage;
