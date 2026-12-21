import React, { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { overviewApi } from '../api/overview';
import type { DayCount, PlatformOverview as Overview } from '../types/overview';
import { formatDate } from '../utils/formatDate';
import { peso } from '../utils/money';
import { Icon } from './Icon';
import { medianText } from '../utils/farmFunnel';
import { StatusChip } from './tenant/TenantUi';

const STATUS_ORDER = ['active', 'trial', 'suspended', 'cancelled'] as const;
const day = (iso: string): string => new Date(`${iso}T00:00:00`).toLocaleDateString('en-PH', { month: 'short', day: 'numeric' });

/** Bars for the last 30 days. The numbers are also available as a table, so the chart is not the only way to read them. */
const PricesChart: React.FC<{ days: DayCount[] }> = ({ days }) => {
  const max = Math.max(1, ...days.map((d) => d.count));
  const w = 600;
  const h = 120;
  const bar = w / days.length;
  const total = days.reduce((s, d) => s + d.count, 0);
  return (
    <div>
      <svg viewBox={`0 0 ${w} ${h + 20}`} role="img" aria-label={`Prices recorded per day over the last ${days.length} days: ${total} in total, up to ${max} in a day.`} style={{ width: '100%', height: 'auto', display: 'block' }}>
        {[0, 0.5, 1].map((f) => (
          <line key={f} x1={0} x2={w} y1={h - h * f} y2={h - h * f} stroke="var(--color-border, #E2E8F0)" strokeWidth={1} />
        ))}
        {days.map((d, i) => {
          const bh = (d.count / max) * h;
          return (
            <rect key={d.date} x={i * bar + 2} y={h - bh} width={Math.max(2, bar - 4)} height={bh} rx={2} fill="#16A34A">
              <title>{`${day(d.date)}: ${d.count} price${d.count === 1 ? '' : 's'}`}</title>
            </rect>
          );
        })}
        <text x={0} y={h + 15} fontSize={11} fill="var(--color-text-secondary, #64748B)">{day(days[0].date)}</text>
        <text x={w} y={h + 15} fontSize={11} fill="var(--color-text-secondary, #64748B)" textAnchor="end">{day(days[days.length - 1].date)}</text>
        <text x={0} y={11} fontSize={11} fill="var(--color-text-secondary, #64748B)">{max} a day at most</text>
      </svg>
      <details style={{ marginTop: 6, fontSize: 12 }}>
        <summary style={{ cursor: 'pointer' }}>Show the numbers</summary>
        <table style={{ borderCollapse: 'collapse', marginTop: 6 }}>
          <tbody>
            {days.filter((d) => d.count > 0).map((d) => (
              <tr key={d.date}><td style={{ padding: '2px 12px 2px 0' }}>{day(d.date)}</td><td style={{ fontWeight: 700 }}>{d.count}</td></tr>
            ))}
            {total === 0 && <tr><td>No prices were recorded.</td></tr>}
          </tbody>
        </table>
      </details>
    </div>
  );
};

const Tile: React.FC<{ label: string; value: React.ReactNode; hint?: string; to?: string; warn?: boolean }> = ({ label, value, hint, to, warn }) => {
  const body = (
    <>
      <div style={{ fontSize: 11, fontWeight: 700, textTransform: 'uppercase', letterSpacing: 0.4, color: 'var(--color-text-secondary, #64748B)' }}>{label}</div>
      <div style={{ fontSize: 26, fontWeight: 800, color: warn ? '#B45309' : 'inherit', lineHeight: 1.2 }}>{value}</div>
      {hint && <div style={{ fontSize: 12, color: 'var(--color-text-secondary, #64748B)' }}>{hint}</div>}
    </>
  );
  const style: React.CSSProperties = { display: 'block', padding: '14px 16px', borderRadius: 14, border: '1.5px solid var(--color-border, #E2E8F0)', background: 'var(--color-surface, #FFFFFF)', textDecoration: 'none', color: 'inherit' };
  return to ? <Link to={to} style={style}>{body}</Link> : <div style={style}>{body}</div>;
};

/** The Platform Admin's "is anyone using this?" overview, at the top of their dashboard. */
export const PlatformOverview: React.FC = () => {
  const [data, setData] = useState<Overview | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    overviewApi.get().then(setData).catch(() => setFailed(true));
  }, []);

  if (failed) return <div role="alert" style={{ marginBottom: 20, fontSize: 13, color: '#991B1B' }}>The platform overview could not be loaded.</div>;
  if (!data) return <p role="status" style={{ marginBottom: 20, fontSize: 13 }}>Loading the platform overview…</p>;

  const t = data.tenants;
  const q = data.queues;
  const members = Object.values(data.people.members).reduce((a, b) => a + b, 0);
  const jobsStale = !data.jobs.lastRunAt || Date.now() - new Date(data.jobs.lastRunAt).getTime() > 36 * 3_600_000 || !!data.jobs.lastError;

  return (
    <section aria-label="Platform overview" style={{ marginBottom: 28 }}>
      <h2 style={{ fontSize: 16, fontWeight: 800, marginBottom: 12 }}><Icon name="chart" /> Platform overview</h2>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: 12, marginBottom: 16 }}>
        <Tile label="Municipalities" value={t.total} hint={STATUS_ORDER.map((s) => `${t.byStatus[s] ?? 0} ${s}`).join(' · ')} to="/platform/tenants" />
        <Tile label="Staff active (30 days)" value={`${data.people.activeStaff30d} / ${data.people.staff}`} hint="signed in during the last 30 days" />
        <Tile label="Members" value={members} hint={`${data.people.newMembers30d} new in 30 days, ${data.people.activeMembers7d} signed in this week`} />
        <Tile label="Prices today" value={data.prices.today} hint={`${data.prices.total30d} in 30 days`} to="/market-prices/manage" />
        <Tile label="Marketplace (30 days)" value={data.market.cropOrders30d + data.market.supplyOrders30d} hint={`orders · ${data.market.listings30d} listings · ${data.market.messages30d} messages`} />
      </div>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: 12, marginBottom: 16 }}>
        <Tile label="Crop requests" value={q.cropRequests} hint="waiting for you" to="/platform/crops" warn={q.cropRequests > 0} />
        <Tile label="Accounts to approve" value={q.pendingApprovals} to="/admin/approvals" warn={q.pendingApprovals > 0} />
        <Tile label="Trials ending soon" value={t.trialsEndingSoon} hint="within 7 days" to="/platform/tenants" warn={t.trialsEndingSoon > 0} />
        <Tile label="No admin signed in yet" value={t.noAdminYet} hint="invitation not accepted" to="/platform/tenants" warn={t.noAdminYet > 0} />
        <Tile label="At their seat limit" value={t.atSeatLimit} to="/platform/tenants" />
        <Tile label="Unmatched price names" value={q.unmatchedPriceNames} to="/platform/crops" warn={q.unmatchedPriceNames > 0} />
        <Tile label="Member reports" value={q.openReports} hint="waiting for you" to="/platform/reports" warn={q.openReports > 0} />
      </div>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: 12, marginBottom: 8 }}>
        <Tile label="Monthly revenue" value={peso(data.billing.mrrCentavos)} hint={`${data.billing.paying} paying`} to="/platform/billing" />
        <Tile label="Outstanding" value={peso(data.billing.outstandingCentavos)} hint="issued, not yet paid" to="/platform/billing" />
        <Tile label="Overdue" value={peso(data.billing.overdueCentavos)} hint={`${data.billing.overdueCount} statement${data.billing.overdueCount === 1 ? '' : 's'}`} to="/platform/billing" warn={data.billing.overdueCount > 0} />
        <Tile label="AI assistant" value={data.ai.tenantsEnabled} hint={`${data.ai.tokens30d.toLocaleString('en-PH')} tokens in 30 days`} to="/platform/tenants" />
        <Tile label="Free pilots" value={data.billing.pilots} hint={`${data.billing.withoutPlan} with no plan yet`} to="/platform/tenants" warn={data.billing.withoutPlan > 0} />
      </div>
      <p style={{ margin: '0 0 16px', fontSize: 12, color: jobsStale ? '#B45309' : 'var(--color-text-secondary, #64748B)' }}>
        {data.jobs.lastRunAt ? `Daily reminders last ran ${new Date(data.jobs.lastRunAt).toLocaleString('en-PH', { dateStyle: 'medium', timeStyle: 'short' })}${data.jobs.lastError ? ` with an error: ${data.jobs.lastError}` : ''}${jobsStale ? '. That is more than 36 hours ago.' : '.'}` : 'Daily reminders have not run yet: the scheduler must call the jobs endpoint.'}
      </p>

      <div className="card" style={{ padding: '16px 18px', borderRadius: 16, border: '1.5px solid var(--color-border, #E2E8F0)', marginBottom: 16 }}>
        <div style={{ fontWeight: 800, marginBottom: 8 }}>Prices recorded per day</div>
        <PricesChart days={data.prices.perDay} />
      </div>

      <div className="card" style={{ padding: '16px 18px', borderRadius: 16, border: '1.5px solid var(--color-border, #E2E8F0)', overflowX: 'auto' }}>
        <div style={{ fontWeight: 800, marginBottom: 8 }}>Who is using it</div>
        {data.adoption.length === 0 ? (
          <p style={{ margin: 0, fontSize: 13 }}>No municipalities yet.</p>
        ) : (
          <table style={{ width: '100%', minWidth: 620, borderCollapse: 'collapse', fontSize: 13 }}>
            <thead>
              <tr style={{ textAlign: 'left', color: 'var(--color-text-secondary, #64748B)', fontSize: 11, textTransform: 'uppercase' }}>
                <th style={{ padding: '6px 8px' }}>Municipality</th><th>Status</th><th>Staff</th><th>Active</th><th>Prices (7 days)</th><th>Last activity</th>
              </tr>
            </thead>
            <tbody>
              {data.adoption.map((a) => (
                <tr key={a.tenantId} style={{ borderTop: '1px solid var(--color-border, #F1F5F9)' }}>
                  <td style={{ padding: '8px', fontWeight: 700 }}>{a.name}</td>
                  <td><StatusChip status={a.status} /></td>
                  <td>{a.staff}{a.seatLimit > 0 ? ` / ${a.seatLimit}` : ''}</td>
                  <td>{a.activeStaff30d}</td>
                  <td>{a.prices7d}</td>
                  <td>
                    {a.lastActivityAt ? formatDate(a.lastActivityAt) : 'never'}
                    {a.quiet && <span style={{ marginLeft: 8, fontSize: 11, fontWeight: 700, padding: '1px 6px', borderRadius: 6, background: '#FEF3C7', color: '#92400E' }}>Quiet for 14+ days</span>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
      {data.adoption.some((a) => a.farms) && (
        <div className="card" tabIndex={0} role="region" aria-label="Farms and applications by municipality" style={{ padding: '16px 18px', borderRadius: 16, border: '1.5px solid var(--color-border, #E2E8F0)', overflowX: 'auto', marginTop: 16 }}>
          <div style={{ fontWeight: 800, marginBottom: 8 }}>Farms and applications by municipality</div>
          <table aria-label="Farms and applications by municipality" style={{ width: '100%', minWidth: 720, borderCollapse: 'collapse', fontSize: 13 }}>
            <caption style={{ textAlign: 'left', fontSize: 12, color: 'var(--color-text-secondary, #64748B)', paddingBottom: 6 }}>Counts only. Time to decision covers farms decided in the last 30 days.</caption>
            <thead>
              <tr style={{ textAlign: 'left', color: 'var(--color-text-secondary, #64748B)', fontSize: 11, textTransform: 'uppercase' }}>
                <th style={{ padding: '6px 8px' }}>Municipality</th><th>Waiting</th><th>Verified</th><th>Sent back</th><th>Applications</th><th>With a farm</th><th>Median time to decision</th>
              </tr>
            </thead>
            <tbody>
              {data.adoption.filter((a) => a.farms).map((a) => (
                <tr key={a.tenantId} style={{ borderTop: '1px solid var(--color-border, #F1F5F9)' }}>
                  <td style={{ padding: '8px', fontWeight: 700 }}>{a.name}</td>
                  <td>{a.farms!.submitted}</td><td>{a.farms!.verified}</td><td>{a.farms!.sentBack}</td>
                  <td>{a.farms!.applications}</td><td>{a.farms!.applicationsWithFarm}</td><td>{medianText(a.farms!)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
};
