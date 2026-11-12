import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Icon } from '../Icon';
import { Skeleton } from '../Skeleton';
import { Modal } from '../tenant/TenantUi';
import { ActivityModal, type ActivityPreset } from './ActivityModal';
import { ActivityRow } from './ActivityRow';
import { MonthGrid } from './MonthGrid';
import { farmCalendarApi } from '../../api/farmCalendar';
import { useToast } from '../../contexts/ToastContext';
import type { FarmActivity } from '../../types/farmCalendar';
import { KINDS, activityDay, activityKey, addDays, dayKey, gridRange, groupByDay, longDay, monthTitle, parseKey, shiftMonth } from './calendarUtils';
import { useToday } from './useToday';
import './calendar.css';

type Filter = 'all' | 'todo' | 'done';
type Editing = { activity: FarmActivity | null; preset?: ActivityPreset } | null;

const TEMPLATES = KINDS.filter((k) => ['planting', 'irrigation', 'fertilizing', 'harvest'].includes(k.key));

export const FarmCalendarTab: React.FC = () => {
  const { success: toastSuccess, error: toastError } = useToast(); // the functions are stable; the context object is not
  const today = useToday();
  const todayKey = dayKey(today);
  const [cursor, setCursor] = useState({ y: today.y, m: today.m });
  const [selected, setSelected] = useState<string | null>(null);
  const [filter, setFilter] = useState<Filter>('all');
  const [items, setItems] = useState<FarmActivity[]>([]);
  const [overdue, setOverdue] = useState<FarmActivity[]>([]);
  const [state, setState] = useState<'loading' | 'ready' | 'error'>('loading');
  const [editing, setEditing] = useState<Editing>(null);
  const [deleting, setDeleting] = useState<FarmActivity | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [busyDelete, setBusyDelete] = useState(false);
  const latest = useRef(0);
  const overdueFor = useRef(''); // the day the overdue list was read for

  // quiet = a refresh after a change: what is on screen stays until the new data arrives.
  // The overdue list does not depend on the month shown, so it is read again only after a change or on a new day, not on every month change.
  const load = useCallback(async (quiet = false, refreshOverdue = false) => {
    const ticket = ++latest.current; // an answer for an older month must not replace a newer one
    if (!quiet) setState('loading');
    const wantOverdue = refreshOverdue || overdueFor.current !== todayKey;
    try {
      const [grid, before] = await Promise.all([
        farmCalendarApi.list(gridRange(cursor.y, cursor.m)),
        wantOverdue ? farmCalendarApi.list({ startDate: dayKey({ y: today.y - 25, m: 0, d: 1 }), endDate: dayKey(addDays(today, -1)) }) : Promise.resolve(null),
      ]);
      if (ticket !== latest.current) return;
      setItems(grid);
      if (before) { setOverdue(before.filter((a) => !a.done)); overdueFor.current = todayKey; }
      setState('ready');
    } catch {
      if (ticket !== latest.current) return;
      if (quiet) toastError('Could not refresh your calendar', 'Your change was saved. Reload the page to see it.');
      else setState('error');
    }
  }, [cursor, today, todayKey, toastError]);

  useEffect(() => { void load(); }, [load]);

  const move = (by: number) => { setCursor((c) => shiftMonth(c.y, c.m, by)); setSelected(null); };
  const goToday = () => { setCursor({ y: today.y, m: today.m }); setSelected(todayKey); };
  const showOverdue = () => {
    const first = [...overdue].sort((a, b) => (activityKey(a) < activityKey(b) ? -1 : 1))[0];
    if (!first) return;
    const d = activityDay(first);
    setCursor({ y: d.y, m: d.m });
    setSelected(null);
    setFilter('todo');
  };

  const toggle = async (a: FarmActivity) => {
    setBusyId(a.id);
    try {
      await farmCalendarApi.setDone(a.id, !a.done);
      await load(true, true);
    } catch (err: any) {
      toastError('Not changed', err?.response?.data?.error || 'Please check your connection and try again.');
    } finally {
      setBusyId(null);
    }
  };

  const confirmDelete = async () => {
    if (!deleting) return;
    setBusyDelete(true);
    try {
      await farmCalendarApi.remove(deleting.id);
      toastSuccess('Activity deleted', deleting.title);
      setDeleting(null);
      void load(true, true);
    } catch (err: any) {
      toastError('Activity not deleted', err?.response?.data?.error || 'Please check your connection and try again.');
    } finally {
      setBusyDelete(false);
    }
  };

  const isThisMonth = cursor.y === today.y && cursor.m === today.m;
  const defaultDate = selected ?? (isThisMonth ? todayKey : dayKey({ y: cursor.y, m: cursor.m, d: 1 }));
  const inMonth = items.filter((a) => { const d = activityDay(a); return d.y === cursor.y && d.m === cursor.m; });
  const base = selected ? items.filter((a) => activityKey(a) === selected) : inMonth;
  const shown = base.filter((a) => (filter === 'all' ? true : filter === 'done' ? a.done : !a.done));
  const groups = groupByDay(shown);
  const monthEmpty = state === 'ready' && inMonth.length === 0;
  const openCount = inMonth.filter((a) => !a.done).length;

  return (
    <section aria-label="Farm calendar">
      <div className="cal-toolbar">
        <p className="cal-summary" aria-live="polite">
          {state === 'ready' ? (inMonth.length === 0 ? `Nothing planned for ${monthTitle(cursor.y, cursor.m)}.` : `${openCount} to do and ${inMonth.length - openCount} done in ${monthTitle(cursor.y, cursor.m)}.`) : ' '}
        </p>
        <button type="button" className="btn btn-primary" onClick={() => setEditing({ activity: null, preset: { date: defaultDate } })}><Icon name="plus" /> Add activity</button>
      </div>

      {overdue.length > 0 && state === 'ready' && (
        <div className="cal-alert" role="status">
          <span><Icon name="warning" /> {overdue.length} {overdue.length === 1 ? 'activity is' : 'activities are'} overdue and not marked done.</span>
          <button type="button" className="btn btn-secondary" onClick={showOverdue}>Show them</button>
        </div>
      )}

      {state === 'error' && (
        <div className="cal-alert cal-alert--error" role="alert">
          <span>Could not load your calendar. Check your connection and try again.</span>
          <button type="button" className="btn btn-secondary" onClick={() => void load(false, true)}><Icon name="refresh" /> Try again</button>
        </div>
      )}

      {state === 'loading' && (
        <div role="status" aria-busy="true" className="cal-layout">
          <span className="cal-sr">Loading your calendar</span>
          <div className="cal-grid-card"><Skeleton variant="rounded" height={320} /></div>
          <div className="cal-agenda"><Skeleton variant="rounded" height={64} count={3} style={{ marginBottom: 10 }} /></div>
        </div>
      )}

      {state !== 'loading' && (
        <div className="cal-layout">
          <MonthGrid year={cursor.y} month={cursor.m} today={today} activities={items} selected={selected} onSelect={setSelected} onMove={move} onToday={goToday} />

          <div className="cal-agenda">
            <div className="cal-agenda-head">
              <h2 className="cal-agenda-title">{selected ? longDay(parseKey(selected)) : monthTitle(cursor.y, cursor.m)}</h2>
              <div className="fin-chips" role="group" aria-label="Show">
                {([['all', 'All'], ['todo', 'To do'], ['done', 'Done']] as [Filter, string][]).map(([k, label]) => (
                  <button key={k} type="button" className="fin-chip" aria-pressed={filter === k} onClick={() => setFilter(k)}>{label}</button>
                ))}
              </div>
            </div>
            {selected && (
              <div className="cal-selected-bar">
                <button type="button" className="btn btn-secondary" onClick={() => setSelected(null)}>Show the whole month</button>
                <button type="button" className="btn btn-secondary" onClick={() => setEditing({ activity: null, preset: { date: selected } })}><Icon name="plus" /> Add on this day</button>
              </div>
            )}

            {groups.length === 0 ? (
              <div className="fin-empty">
                <span className="fin-empty-icon"><Icon name="calendar" /></span>
                <h3>{monthEmpty && !selected ? `Plan your first activity for ${monthTitle(cursor.y, cursor.m)}` : selected && base.length === 0 ? 'Nothing planned on this day' : 'No activities match this filter'}</h3>
                <p>{monthEmpty || (selected && base.length === 0) ? 'Start from a common job, or add your own with the button above.' : 'Choose All to see every activity.'}</p>
                {(monthEmpty || (selected && base.length === 0)) && (
                  <div className="cal-templates">
                    {TEMPLATES.map((t) => (
                      <button key={t.key} type="button" className="btn btn-secondary" onClick={() => setEditing({ activity: null, preset: { kind: t.key, date: defaultDate } })}><Icon name={t.icon} /> {t.label}</button>
                    ))}
                  </div>
                )}
              </div>
            ) : (
              groups.map((g) => (
                <div key={g.key} className="cal-day-group">
                  <h3 className="cal-day-title">{longDay(g.day)}{g.key === todayKey ? ' · Today' : ''}</h3>
                  <ul className="fin-list">
                    {g.items.map((a) => (
                      <ActivityRow key={a.id} activity={a} today={today} busy={busyId === a.id} onToggle={(x) => void toggle(x)} onEdit={(x) => setEditing({ activity: x })} onDelete={setDeleting} />
                    ))}
                  </ul>
                </div>
              ))
            )}
          </div>
        </div>
      )}

      {editing && <ActivityModal activity={editing.activity} preset={editing.preset} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); void load(true, true); }} />}

      {deleting && (
        <Modal
          title="Delete this activity?"
          subtitle={`${deleting.title}, ${longDay(activityDay(deleting))}`}
          onClose={() => !busyDelete && setDeleting(null)}
          width={420}
          footer={(requestClose) => (
            <>
              <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={busyDelete}>Keep it</button>
              <button type="button" className="btn fin-btn-danger" onClick={() => void confirmDelete()} disabled={busyDelete}>{busyDelete ? 'Deleting...' : 'Delete activity'}</button>
            </>
          )}
        >
          <p style={{ margin: 0, lineHeight: 1.5 }}>It will be removed from your calendar. This cannot be undone.</p>
        </Modal>
      )}
    </section>
  );
};
