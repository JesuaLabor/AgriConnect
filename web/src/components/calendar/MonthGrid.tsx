import React from 'react';
import { Icon } from '../Icon';
import type { FarmActivity } from '../../types/farmCalendar';
import { WEEKDAY_SHORT, activityKey, dayKey, kindInfo, monthGrid, monthTitle, shortDay, type Day } from './calendarUtils';

interface Props {
  year: number;
  month: number;
  today: Day;
  /** The activities shown on the grid (the month and the days of the weeks around it). */
  activities: FarmActivity[];
  selected: string | null;
  onSelect: (key: string | null) => void;
  onMove: (by: number) => void;
  onToday: () => void;
}

export const MonthGrid: React.FC<Props> = ({ year, month, today, activities, selected, onSelect, onMove, onToday }) => {
  const byDay = new Map<string, FarmActivity[]>();
  for (const a of activities) {
    const k = activityKey(a);
    byDay.set(k, [...(byDay.get(k) ?? []), a]);
  }
  const todayKey = dayKey(today);
  return (
    <section className="cal-grid-card" aria-label="Month calendar">
      <div className="cal-grid-head">
        <h2 className="cal-grid-title" aria-live="polite">{monthTitle(year, month)}</h2>
        <div className="cal-grid-nav">
          <button type="button" className="cal-nav-btn" onClick={() => onMove(-1)} aria-label="Previous month"><Icon name="previous" /></button>
          <button type="button" className="cal-today-btn" onClick={onToday}>Today</button>
          <button type="button" className="cal-nav-btn" onClick={() => onMove(1)} aria-label="Next month"><Icon name="next" /></button>
        </div>
      </div>
      <div className="cal-weekdays" aria-hidden="true">{WEEKDAY_SHORT.map((d) => <span key={d}>{d}</span>)}</div>
      <div className="cal-cells">
        {monthGrid(year, month).flat().map((c) => {
          const items = byDay.get(c.key) ?? [];
          const open = items.filter((a) => !a.done).length;
          const kinds = [...new Set(items.map((a) => a.kind))].slice(0, 3);
          const label = `${shortDay(c)}${c.key === todayKey ? ', today' : ''}, ${items.length === 0 ? 'no activities' : `${items.length} ${items.length === 1 ? 'activity' : 'activities'}${open < items.length ? `, ${items.length - open} done` : ''}`}`;
          return (
            <button
              key={c.key}
              type="button"
              className={`cal-cell${c.inMonth ? '' : ' is-outside'}${c.key === todayKey ? ' is-today' : ''}${c.key === selected ? ' is-selected' : ''}`}
              aria-pressed={c.key === selected}
              aria-label={label}
              onClick={() => onSelect(c.key === selected ? null : c.key)}
            >
              <span className="cal-cell-num">{c.d}</span>
              {items.length > 0 && (
                <span className="cal-cell-marks" aria-hidden="true">
                  {kinds.map((k) => <Icon key={k} name={kindInfo(k).icon} size="0.85em" />)}
                  {items.length > 1 && <span className="cal-cell-count">{items.length}</span>}
                </span>
              )}
            </button>
          );
        })}
      </div>
    </section>
  );
};
