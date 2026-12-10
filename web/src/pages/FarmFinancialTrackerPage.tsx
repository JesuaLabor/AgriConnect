import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { Icon } from '../components/Icon';
import { Skeleton } from '../components/Skeleton';
import { Modal } from '../components/tenant/TenantUi';
import { AddRecordModal } from '../components/finance/AddRecordModal';
import { financialApi } from '../api/financial';
import { useToast } from '../contexts/ToastContext';
import type { EntryType, FinancialEntry, FinancialSummary } from '../types/financial';
import { PERIODS, categoryLabel, dayLabel, percentChange, periodRanges, pesos, topExpenseCategory, type PeriodKey } from '../components/finance/financeUtils';
import { FarmCalendarTab } from '../components/calendar/FarmCalendarTab';
import { ComingUp } from '../components/calendar/ComingUp';
import { RotationTab } from '../components/rotation/RotationTab';
import '../components/finance/finance.css';

type Tab = 'overview' | 'calendar' | 'rotation' | 'records';
type Filter = 'all' | EntryType;

const Row: React.FC<{ e: FinancialEntry; onDelete?: (e: FinancialEntry) => void }> = ({ e, onDelete }) => {
  const isIn = e.type === 'income';
  return (
    <li className={`fin-row ${isIn ? 'fin-row--in' : 'fin-row--out'}${onDelete ? ' has-del' : ''}`}>
      <span className="fin-row-icon"><Icon name={isIn ? 'arrowIn' : 'arrowOut'} /></span>
      <div style={{ minWidth: 0 }}>
        <p className="fin-row-title">{e.title}</p>
        <p className="fin-row-meta">{dayLabel(e.date)} · {categoryLabel(e.category)}{e.relatedCrop ? ` · ${e.relatedCrop}` : ''}</p>
        {e.notes && <p className="fin-row-meta">{e.notes}</p>}
      </div>
      <span className="fin-row-amount"><span className="fin-sr">{isIn ? 'Money earned ' : 'Money spent '}</span>{isIn ? '+' : '-'}{pesos(e.amount)}</span>
      {onDelete && (
        <button type="button" className="fin-row-del" aria-label={`Delete record: ${e.title}`} onClick={() => onDelete(e)}><Icon name="trash" /></button>
      )}
    </li>
  );
};

export const FarmFinancialTrackerPage: React.FC = () => {
  const navigate = useNavigate();
  const location = useLocation();
  const { success: toastSuccess, error: toastError } = useToast(); // the functions are stable; the context object is not

  const tab: Tab = location.hash === '#records' ? 'records' : location.hash === '#calendar' ? 'calendar' : location.hash === '#rotation' ? 'rotation' : 'overview';
  const setTab = (t: Tab) => navigate(t === 'overview' ? '/finances' : `/finances#${t}`, { replace: true });
  const finTab = tab === 'overview' || tab === 'records'; // the tabs that show the money records

  const [period, setPeriod] = useState<PeriodKey>('month');
  const [filter, setFilter] = useState<Filter>('all');
  const [entries, setEntries] = useState<FinancialEntry[]>([]);
  const [before, setBefore] = useState<FinancialSummary | null>(null);
  const [state, setState] = useState<'loading' | 'ready' | 'error' | 'forbidden'>('loading');
  const [adding, setAdding] = useState<EntryType | null>(null);
  const [deleting, setDeleting] = useState<FinancialEntry | null>(null);
  const [busyDelete, setBusyDelete] = useState(false);
  const latest = useRef(0);

  const ranges = useMemo(() => periodRanges(period), [period]);

  // quiet = a refresh after saving or deleting: what is on screen stays (no skeleton, no jump to the top) until the new numbers arrive
  const load = useCallback(async (quiet = false) => {
    const ticket = ++latest.current; // an answer for an older period must not replace a newer one
    if (!quiet) setState('loading');
    try {
      const [list, prev] = await Promise.all([
        financialApi.listEntries(ranges.current),
        ranges.previous ? financialApi.getSummary(ranges.previous) : Promise.resolve(null),
      ]);
      if (ticket !== latest.current) return;
      setEntries(list);
      setBefore(prev);
      setState('ready');
    } catch (err: any) {
      if (ticket !== latest.current) return;
      if (err?.response?.status === 403) setState('forbidden');
      else if (quiet) toastError('Could not refresh your records', 'Your change was saved. Reload the page to see the new totals.');
      else setState('error');
    }
  }, [ranges, toastError]);

  useEffect(() => { void load(); }, [load]);

  const confirmDelete = async () => {
    if (!deleting) return;
    setBusyDelete(true);
    try {
      await financialApi.deleteEntry(deleting.id);
      toastSuccess('Record deleted', deleting.title);
      setDeleting(null);
      void load(true);
    } catch (err: any) {
      toastError('Record not deleted', err?.response?.data?.error || 'Please check your connection and try again.');
    } finally {
      setBusyDelete(false);
    }
  };

  const periodName = PERIODS.find((p) => p.key === period)!.label.toLowerCase();
  // the totals of the period come from the records on screen, added in whole centavos (no floating point drift)
  const { income, expense, net } = useMemo(() => {
    let inC = 0;
    let outC = 0;
    for (const e of entries) {
      const c = Math.round(e.amount * 100);
      if (e.type === 'income') inC += c;
      else if (e.type === 'expense') outC += c;
    }
    return { income: inC / 100, expense: outC / 100, net: (inC - outC) / 100 };
  }, [entries]);
  const incomeCount = entries.filter((e) => e.type === 'income').length;
  const expenseCount = entries.filter((e) => e.type === 'expense').length;
  const incomeChange = before ? percentChange(income, before.totalIncome) : null;
  const topSpend = topExpenseCategory(entries);
  const shown = filter === 'all' ? entries : entries.filter((e) => e.type === filter);
  const empty = state === 'ready' && entries.length === 0;

  const earnedNote = incomeChange !== null
    ? `${Math.abs(incomeChange)}% ${incomeChange >= 0 ? 'more' : 'less'} than ${ranges.previousName}`
    : incomeCount > 0 ? `${incomeCount} sale${incomeCount === 1 ? '' : 's'} recorded` : 'Nothing recorded yet';
  const spentNote = topSpend ? `Most spent on ${topSpend.label.toLowerCase()}` : expenseCount > 0 ? `${expenseCount} expense${expenseCount === 1 ? '' : 's'} recorded` : 'Nothing recorded yet';
  const netNote = income === 0 && expense === 0 ? 'Add records to see your profit' : net > 0 ? 'You earned more than you spent' : net < 0 ? 'You spent more than you earned' : 'You earned exactly what you spent';

  const addButtons = (
    <div className="fin-actions">
      <button type="button" className="btn btn-primary" onClick={() => setAdding('income')}><Icon name="plus" /> Add money earned</button>
      <button type="button" className="btn btn-secondary" onClick={() => setAdding('expense')}><Icon name="plus" /> Add money spent</button>
    </div>
  );

  if (state === 'forbidden') {
    return (
      <div className="app-container fin-page">
        <h1 className="fin-title">Farm Earnings &amp; Expenses</h1>
        <div className="fin-error" role="alert"><p>This page is for farmer accounts. Your account cannot keep farm records.</p></div>
      </div>
    );
  }

  return (
    <div className="app-container fin-page">
      <div className="fin-head">
        <div>
          <h1 className="fin-title">{tab === 'calendar' ? 'Farm Calendar' : tab === 'rotation' ? 'Rotation Planner' : 'Farm Earnings & Expenses'}</h1>
          <p className="fin-sub">{tab === 'overview' ? 'Track what you earn from crops, what you spend on your farm, and your profit.' : tab === 'calendar' ? 'Plan planting, watering, fertilizing and harvest, and tick off the work as you finish it.' : tab === 'rotation' ? 'Choose what matters to you and see what to plant next, season after season.' : 'Every record you saved for the period you chose.'}</p>
        </div>
        <div className="fin-tabs" role="group" aria-label="Farm finances view">
          <button type="button" className="fin-tab" aria-pressed={tab === 'overview'} onClick={() => setTab('overview')}><Icon name="money" /> Overview</button>
          <button type="button" className="fin-tab" aria-pressed={tab === 'calendar'} onClick={() => setTab('calendar')}><Icon name="calendar" /> Farm Calendar</button>
          <button type="button" className="fin-tab" aria-pressed={tab === 'rotation'} onClick={() => setTab('rotation')}><Icon name="seedling" /> Rotation Planner</button>
          <button type="button" className="fin-tab" aria-pressed={tab === 'records'} onClick={() => setTab('records')}><Icon name="list" /> Records Log</button>
        </div>
      </div>

      {tab === 'calendar' && <FarmCalendarTab />}

      {tab === 'rotation' && <RotationTab onOpenCalendar={() => setTab('calendar')} />}

      {finTab && (
      <div className="fin-toolbar">
        <div className="fin-chips" role="group" aria-label="Period">
          {PERIODS.map((p) => (
            <button key={p.key} type="button" className="fin-chip" aria-pressed={period === p.key} onClick={() => setPeriod(p.key)}>{p.label}</button>
          ))}
        </div>
        {addButtons}
      </div>
      )}

      {finTab && state === 'error' && (
        <div className="fin-error" role="alert">
          <p>Could not load your records. Check your connection and try again.</p>
          <button type="button" className="btn btn-secondary" onClick={() => void load()}><Icon name="refresh" /> Try again</button>
        </div>
      )}

      {finTab && state === 'loading' && (
        <div role="status" aria-busy="true">
          <span className="fin-sr">Loading your records</span>
          <div className="fin-cards">
            {[0, 1, 2].map((i) => <div key={i} className="fin-card"><Skeleton variant="text-sm" width="60%" /><Skeleton variant="title" width="50%" /><Skeleton variant="text-sm" width="70%" /></div>)}
          </div>
          <div className="fin-panel"><Skeleton variant="rounded" height={56} count={3} style={{ marginBottom: 10 }} /></div>
        </div>
      )}

      {finTab && state === 'ready' && (
        <>
          <section aria-label={`Summary for ${periodName}`} className={`fin-cards${empty ? ' is-empty' : ''}`}>
            <div className="fin-card fin-card--in">
              <p className="fin-card-label"><Icon name="trend" /> Money earned</p>
              <p className="fin-card-value">{pesos(income)}</p>
              <p className="fin-card-note">{earnedNote}</p>
            </div>
            <div className="fin-card fin-card--out">
              <p className="fin-card-label"><Icon name="cash" /> Money spent</p>
              <p className="fin-card-value">{pesos(expense)}</p>
              <p className="fin-card-note">{spentNote}</p>
            </div>
            <div className={`fin-card fin-card--net${net < 0 ? ' is-loss' : ''}`}>
              <p className="fin-card-label"><Icon name={net < 0 ? 'trendDown' : 'money'} /> {net < 0 ? 'Net loss' : 'Net profit'}</p>
              <p className="fin-card-value">{pesos(net)}</p>
              <p className="fin-card-note">{netNote}</p>
            </div>
          </section>

          {tab === 'overview' && <ComingUp onOpen={() => setTab('calendar')} />}

          {tab === 'overview' && (
            <section className="fin-panel" aria-label="Recent activity">
              <div className="fin-panel-head">
                <h2 className="fin-panel-title">Recent activity</h2>
                {entries.length > 5 && <button type="button" className="btn btn-secondary" onClick={() => setTab('records')}>View all {entries.length} records</button>}
              </div>
              {empty ? (
                <div className="fin-empty">
                  <span className="fin-empty-icon"><Icon name="ledger" /></span>
                  <h3>No records for {periodName}</h3>
                  <p>Use Add money earned or Add money spent above to see your profit here. Your records are private to you. You can also choose another period.</p>
                </div>
              ) : (
                <ul className="fin-list">{entries.slice(0, 5).map((e) => <Row key={e.id} e={e} />)}</ul>
              )}
            </section>
          )}

          {tab === 'records' && (
            <section className="fin-panel" aria-label="All records">
              <div className="fin-panel-head">
                <h2 className="fin-panel-title">{entries.length} record{entries.length === 1 ? '' : 's'} for {periodName}</h2>
                <div className="fin-chips" role="group" aria-label="Kind of record">
                  {([['all', 'All'], ['income', 'Money earned'], ['expense', 'Money spent']] as [Filter, string][]).map(([k, label]) => (
                    <button key={k} type="button" className="fin-chip" aria-pressed={filter === k} onClick={() => setFilter(k)}>{label}</button>
                  ))}
                </div>
              </div>
              {shown.length === 0 ? (
                <div className="fin-empty">
                  <span className="fin-empty-icon"><Icon name="ledger" /></span>
                  <h3>{empty ? `No records for ${periodName}` : 'No records of this kind'}</h3>
                  <p>{empty ? 'Add a sale or an expense, or choose another period above.' : 'Choose All to see every record of this period.'}</p>
                </div>
              ) : (
                <ul className="fin-list">{shown.map((e) => <Row key={e.id} e={e} onDelete={setDeleting} />)}</ul>
              )}
            </section>
          )}
        </>
      )}

      {adding && <AddRecordModal startType={adding} onClose={() => setAdding(null)} onSaved={() => { setAdding(null); void load(true); }} />}

      {deleting && (
        <Modal
          title="Delete this record?"
          subtitle={`${deleting.title}: ${deleting.type === 'income' ? '+' : '-'}${pesos(deleting.amount)}`}
          onClose={() => !busyDelete && setDeleting(null)}
          width={420}
          footer={(requestClose) => (
            <>
              <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={busyDelete}>Keep it</button>
              <button type="button" className="btn fin-btn-danger" onClick={() => void confirmDelete()} disabled={busyDelete}>{busyDelete ? 'Deleting...' : 'Delete record'}</button>
            </>
          )}
        >
          <p style={{ margin: 0, lineHeight: 1.5 }}>It will be removed from your totals. This cannot be undone.</p>
        </Modal>
      )}
    </div>
  );
};
