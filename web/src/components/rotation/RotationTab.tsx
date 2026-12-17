import React, { useEffect, useId, useRef, useState } from 'react';
import { Icon } from '../Icon';
import { Skeleton } from '../Skeleton';
import { Modal } from '../tenant/TenantUi';
import { rotationApi } from '../../api/rotation';
import { useToast } from '../../contexts/ToastContext';
import type { RotationApplyPayload, RotationCrop, RotationGoal, RotationOption, RotationSuggestPayload, RotationSuggestResponse } from '../../types/rotation';
import { GOALS, MONTH_NAMES, levelRows, monthName, monthOf, monthsLabel, rankLabel, stripCells, toggleGoal, whenLabel, yearOfIndex } from './rotationUtils';
import './rotation.css';
import { takeFromReport } from '../../utils/fieldReportPlanner';

const STEP_COLORS = ['rot-c0', 'rot-c1', 'rot-c2', 'rot-c3'];

/** The year at a glance: twelve cells, the crop's colour where it is in the ground. Decorative: the same facts are in the list beside it. */
const Strip: React.FC<{ option: RotationOption; startMonth: number }> = ({ option, startMonth }) => {
  const cells = stripCells(option.steps);
  return (
    <div className="rot-strip" aria-hidden="true">
      {cells.map((c, i) => (
        <span key={i} className={`rot-cell ${c >= 0 ? STEP_COLORS[c % STEP_COLORS.length] : 'rot-rest'}`} title={c >= 0 ? option.steps[c].name : 'Resting'}>
          {monthName(((startMonth - 1 + i) % 12) + 1).slice(0, 1)}
        </span>
      ))}
    </div>
  );
};

const OptionCard: React.FC<{ option: RotationOption; index: number; answer: RotationSuggestResponse; onKeep: () => void }> = ({ option, index, answer, onKeep }) => (
  <li className="rot-option">
    <div className="rot-option-head">
      <h3 className="rot-option-title">{index === 0 ? 'Best match' : `Option ${index + 1}`}: {option.steps.map((s) => s.name).join(' → ')}</h3>
    </div>
    <Strip option={option} startMonth={answer.startMonth} />
    <ol className="rot-steps">
      {option.steps.map((s, i) => (
        <li key={s.crop + i} className="rot-step">
          <span className={`rot-dot ${STEP_COLORS[i % STEP_COLORS.length]}`} aria-hidden="true" />
          <span><strong>{s.name}</strong> <span className="rot-muted">({monthsLabel(s.months)})</span><br />{whenLabel(s, answer.startYear, answer.startMonth)}</span>
        </li>
      ))}
    </ol>
    <dl className="rot-levels">
      {levelRows(option.levels).map((r) => (
        <div key={r.key} className={`rot-level${r.favourable ? ' is-good' : ''}`}>
          <dt>{r.label}</dt>
          <dd>{r.word}{r.key === 'income' ? ' (estimate)' : ''}</dd>
        </div>
      ))}
    </dl>
    {option.why.length > 0 && (
      <ul className="rot-why">
        {option.why.map((w) => <li key={w}><Icon name="approved" /> {w}</li>)}
      </ul>
    )}
    <button type="button" className="btn btn-primary" onClick={onKeep}><Icon name="calendar" /> Add to my calendar</button>
  </li>
);

export const RotationTab: React.FC<{ onOpenCalendar: () => void }> = ({ onOpenCalendar }) => {
  const { success: toastSuccess, error: toastError } = useToast(); // the functions are stable; the context object is not
  const monthId = useId();
  const prevId = useId();
  const [crops, setCrops] = useState<RotationCrop[]>([]);
  const [goals, setGoals] = useState<RotationGoal[]>([]);
  const [startMonth, setStartMonth] = useState(monthOf(new Date()));
  const [handed] = useState(takeFromReport); // the crop the Field Report just found, read once
  const [previous, setPrevious] = useState('');
  const [state, setState] = useState<'idle' | 'loading' | 'error'>('idle');
  const [errorText, setErrorText] = useState('');
  // The answer remembers the exact request it was made for: keeping a plan sends THAT request, never what the form says now.
  const [answer, setAnswer] = useState<{ res: RotationSuggestResponse; asked: RotationSuggestPayload } | null>(null);
  const [keeping, setKeeping] = useState<RotationOption | null>(null);
  const [busyKeep, setBusyKeep] = useState(false);
  const [kept, setKept] = useState<{ added: number; skipped: number } | null>(null);
  const [notice, setNotice] = useState<{ reviewed: boolean; note: string; disclaimer: string } | null>(null);
  const latest = useRef(0);
  const resultsRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    let live = true;
    rotationApi.crops().then((r) => { if (live) { setCrops(r.crops); if (handed && r.crops.some((c) => c.key === handed)) setPrevious(handed); setNotice({ reviewed: r.reviewed, note: r.note, disclaimer: r.disclaimer }); } }).catch(() => { /* the planner works without the list; only "what did you just plant?" is missing */ });
    return () => { live = false; };
  }, [handed]);

  // a new answer takes focus (after it is on screen), so a screen-reader user hears how many ideas there are
  useEffect(() => { if (answer) resultsRef.current?.focus(); }, [answer]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (goals.length === 0 || state === 'loading') return;
    const asked: RotationSuggestPayload = { goals, startMonth, ...(previous ? { previousCrop: previous } : {}) };
    const ticket = ++latest.current; // an older answer must not replace a newer one
    setState('loading');
    setKept(null);
    try {
      const res = await rotationApi.suggest(asked);
      if (ticket !== latest.current) return;
      setAnswer({ res, asked });
      setNotice({ reviewed: res.reviewed, note: res.note, disclaimer: res.disclaimer });
      setState('idle');
    } catch (err: any) {
      if (ticket !== latest.current) return;
      setErrorText(err?.response?.data?.error || 'Could not get rotation ideas. Check your connection and try again.');
      setState('error');
    }
  };

  const keep = async () => {
    if (!keeping || !answer) return;
    const payload: RotationApplyPayload = { startMonth: answer.asked.startMonth, crops: keeping.steps.map((s) => s.crop), ...(answer.asked.previousCrop ? { previousCrop: answer.asked.previousCrop } : {}) };
    setBusyKeep(true);
    try {
      const r = await rotationApi.apply(payload);
      setKept({ added: r.created.length, skipped: r.skipped });
      toastSuccess(r.created.length > 0 ? 'Added to your calendar' : 'Already on your calendar', r.created.length > 0 ? `${r.created.length} activities were added.` : 'Nothing new was added.');
      setKeeping(null);
    } catch (err: any) {
      toastError('Not added', err?.response?.data?.error || 'Please check your connection and try again.');
    } finally {
      setBusyKeep(false);
    }
  };

  const res = answer?.res;
  return (
    <section aria-label="Rotation planner">
      {notice && (
        <div className="cal-alert rot-notice" role="note">
          <span>
            <Icon name="info" /> {notice.disclaimer}
            {!notice.reviewed && <strong> Draft data: the values have not yet been checked by an agronomist.</strong>}
          </span>
        </div>
      )}

      <form className="rot-form" onSubmit={(e) => void submit(e)} noValidate>
        <fieldset className="rot-fieldset">
          <legend className="rot-legend">What matters most to you?</legend>
          <p className="rot-help" id={`${monthId}-goals`}>Pick up to {3}. The first one you tap counts the most.</p>
          <div className="rot-goals" role="group" aria-describedby={`${monthId}-goals`}>
            {GOALS.map((g) => {
              const rank = rankLabel(goals, g.key);
              return (
                <button key={g.key} type="button" className="rot-goal" aria-pressed={rank !== ''} onClick={() => setGoals((cur) => toggleGoal(cur, g.key))}>
                  <Icon name={g.icon} />
                  <span className="rot-goal-text"><span className="rot-goal-label">{g.label}</span><span className="rot-goal-hint">{g.hint}</span></span>
                  {rank && <span className="rot-rank">{rank}</span>}
                </button>
              );
            })}
          </div>
        </fieldset>

        <div className="rot-row">
          <div className="rot-field">
            <label htmlFor={monthId} className="rot-label">When do you plant next?</label>
            <select id={monthId} className="form-input" value={startMonth} onChange={(e) => setStartMonth(Number(e.target.value))}>
              {MONTH_NAMES.map((n, i) => <option key={n} value={i + 1}>{n}</option>)}
            </select>
          </div>
          <div className="rot-field">
            <label htmlFor={prevId} className="rot-label">What did you harvest last?</label>
            <select id={prevId} className="form-input" value={previous} onChange={(e) => setPrevious(e.target.value)}>
              <option value="">Nothing, or I am not sure</option>
              {crops.map((c) => <option key={c.key} value={c.key}>{c.name}{c.localNames[0] && c.localNames[0].toLowerCase() !== c.name.toLowerCase() ? ` (${c.localNames[0]})` : ''}</option>)}
            </select>
          </div>
          <button type="submit" className="btn btn-primary rot-submit" disabled={goals.length === 0 || state === 'loading'}>
            <Icon name="sparkles" /> {state === 'loading' ? 'Finding ideas...' : 'Show rotation ideas'}
          </button>
        </div>
        {goals.length === 0 && <p className="rot-help">Choose at least one goal to see ideas.</p>}
      </form>

      {state === 'error' && (
        <div className="cal-alert cal-alert--error" role="alert">
          <span>{errorText}</span>
        </div>
      )}

      {state === 'loading' && (
        <div role="status" aria-busy="true">
          <span className="cal-sr">Finding rotation ideas</span>
          <Skeleton variant="rounded" height={220} count={2} style={{ marginBottom: 12 }} />
        </div>
      )}

      {kept && (
        <div className="rot-kept" role="status">
          <span><Icon name="approved" /> {kept.added > 0 ? `${kept.added} activities added to your Farm Calendar.` : 'Those activities were already on your Farm Calendar.'}{kept.added > 0 && kept.skipped > 0 ? ` ${kept.skipped} were already there.` : ''}</span>
          <button type="button" className="btn btn-secondary" onClick={onOpenCalendar}><Icon name="calendar" /> Open Farm Calendar</button>
        </div>
      )}

      {res && state !== 'loading' && (
        <div className="rot-results">
          <h2 className="rot-results-title" tabIndex={-1} ref={resultsRef}>
            {res.options.length === 0 ? 'No rotation fits these choices' : `${res.options.length} rotation ${res.options.length === 1 ? 'idea' : 'ideas'} for ${monthName(res.startMonth)} ${res.startYear}`}
          </h2>
          {res.options.length === 0 ? (
            <p className="rot-help">Try another planting month or leave the last crop blank.</p>
          ) : (
            <ul className="rot-options">
              {res.options.map((o, i) => <OptionCard key={o.steps.map((s) => s.crop).join('>')} option={o} index={i} answer={res} onKeep={() => setKeeping(o)} />)}
            </ul>
          )}
        </div>
      )}

      {keeping && res && (
        <Modal
          title="Add this plan to your calendar?"
          subtitle={keeping.steps.map((s) => s.name).join(' → ')}
          onClose={() => !busyKeep && setKeeping(null)}
          width={460}
          footer={(requestClose) => (
            <>
              <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={busyKeep}>Not now</button>
              <button type="button" className="btn btn-primary" onClick={() => void keep()} disabled={busyKeep}>{busyKeep ? 'Adding...' : 'Add to calendar'}</button>
            </>
          )}
        >
          <p style={{ margin: '0 0 10px', lineHeight: 1.5 }}>A planting and a harvest for each crop will be added to your Farm Calendar. You can change or delete them there.</p>
          <ul className="rot-confirm">
            {keeping.steps.map((s) => (
              <li key={s.crop + s.startIdx}>
                <strong>{s.name}</strong>: plant in {monthName(s.plantMonth)} {yearOfIndex(res.startYear, res.startMonth, s.startIdx)}, harvest in {monthName(s.harvestMonth)} {yearOfIndex(res.startYear, res.startMonth, s.startIdx + s.months - 1)}
              </li>
            ))}
          </ul>
          <p className="rot-help" style={{ marginBottom: 0 }}>Planting is set for the start of the month and harvest for the end of it, so adjust the days to your own plan.</p>
        </Modal>
      )}
    </section>
  );
};
