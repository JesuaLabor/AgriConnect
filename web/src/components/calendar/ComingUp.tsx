import React, { useEffect, useState } from 'react';
import { Icon } from '../Icon';
import { farmCalendarApi } from '../../api/farmCalendar';
import type { FarmActivity } from '../../types/farmCalendar';
import { addDays, comingUp, dayKey, kindInfo, relativeLabel } from './calendarUtils';
import { useToday } from './useToday';
import './calendar.css';

/** The next few things to do on the farm, on the Overview tab. Shows nothing while loading or if the calendar cannot be read. */
export const ComingUp: React.FC<{ onOpen: () => void }> = ({ onOpen }) => {
  const today = useToday();
  const [list, setList] = useState<FarmActivity[] | null>(null);

  useEffect(() => {
    let alive = true;
    farmCalendarApi.list({ startDate: dayKey(today), endDate: dayKey(addDays(today, 14)) })
      .then((l) => { if (alive) setList(l); })
      .catch(() => { if (alive) setList(null); });
    return () => { alive = false; };
  }, [today]);

  if (list === null) return null;
  const next = comingUp(list, today, 3);
  return (
    <section className="fin-panel cal-coming" aria-label="Coming up on the farm">
      <div className="fin-panel-head">
        <h2 className="fin-panel-title">Coming up</h2>
        <button type="button" className="btn btn-secondary" onClick={onOpen}><Icon name="calendar" /> {next.length === 0 ? 'Plan an activity' : 'Open calendar'}</button>
      </div>
      {next.length === 0 ? (
        <p className="cal-coming-empty">Nothing planned for the next 2 weeks.</p>
      ) : (
        <ul className="fin-list">
          {next.map((a) => (
            <li key={a.id} className="cal-coming-row">
              <span className="cal-kind-icon" aria-hidden="true"><Icon name={kindInfo(a.kind).icon} /></span>
              <span className="cal-row-title">{a.title}</span>
              <span className="cal-coming-when">{relativeLabel(a, today)}</span>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
};
