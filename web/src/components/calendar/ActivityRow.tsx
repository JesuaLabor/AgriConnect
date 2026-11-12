import React from 'react';
import { Icon } from '../Icon';
import type { FarmActivity } from '../../types/farmCalendar';
import { STATUS_LABEL, kindInfo, relativeLabel, statusOf, type Day } from './calendarUtils';

interface Props {
  activity: FarmActivity;
  today: Day;
  busy: boolean;
  onToggle: (a: FarmActivity) => void;
  onEdit: (a: FarmActivity) => void;
  onDelete: (a: FarmActivity) => void;
}

const STATUS_ICON = { done: 'approved', overdue: 'warning', today: 'clock', upcoming: 'calendar' } as const;

export const ActivityRow: React.FC<Props> = ({ activity: a, today, busy, onToggle, onEdit, onDelete }) => {
  const status = statusOf(a, today);
  const kind = kindInfo(a.kind);
  return (
    <li className={`cal-row cal-row--${status}`}>
      <button type="button" className="cal-check" aria-pressed={a.done} aria-label={`Mark done: ${a.title}`} disabled={busy} onClick={() => onToggle(a)}>
        <Icon name={a.done ? 'approved' : 'dot'} />
      </button>
      <span className="cal-kind-icon" aria-hidden="true"><Icon name={kind.icon} /></span>
      <div className="cal-row-body">
        <p className="cal-row-title">{a.title}</p>
        <p className="cal-row-meta">
          <span className={`cal-badge cal-badge--${status}`}><Icon name={STATUS_ICON[status]} size="0.9em" /> {STATUS_LABEL[status]}</span>
          <span>{relativeLabel(a, today)}</span>
          <span>{kind.label}</span>
          {a.crop && <span>{a.crop}</span>}
        </p>
        {a.notes && <p className="cal-row-notes">{a.notes}</p>}
      </div>
      <div className="cal-row-actions">
        <button type="button" className="cal-icon-btn" aria-label={`Edit: ${a.title}`} onClick={() => onEdit(a)}><Icon name="edit" /></button>
        <button type="button" className="cal-icon-btn cal-icon-btn--danger" aria-label={`Delete: ${a.title}`} onClick={() => onDelete(a)}><Icon name="trash" /></button>
      </div>
    </li>
  );
};
