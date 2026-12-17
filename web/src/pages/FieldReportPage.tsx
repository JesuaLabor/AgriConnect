import React, { Suspense, lazy, useCallback, useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import axios from 'axios';
import { Icon } from '../components/Icon';
import { useAuth } from '../contexts/AuthContext';
import { fieldReportApi } from '../api/fieldReport';
import { FieldReportView } from '../components/field/FieldReportView';
import type { FieldMapHandle } from '../components/field/FieldMap';
import { FIELD_MAP } from '../components/field/mapConfig';
import { placeSearchUrl } from '../components/field/mapConfig';
import { PlaceSearch } from '../components/field/PlaceSearch';
import { checkOutline, roughAreaHa, type Corner } from '../utils/fieldGeometry';
import { withRetryHint } from '../utils/retryAfter';
import { handToPlanner } from '../utils/fieldReportPlanner';
import type { FieldReport } from '../types/fieldReport';
import '../components/calendar/calendar.css';
import '../components/field/fieldReport.css';

const FieldMap = lazy(() => import('../components/field/FieldMap').then((m) => ({ default: m.FieldMap })));

type Phase = 'drawing' | 'reading' | 'done';

const sentence = (s: string): string => (s ? s.charAt(0).toUpperCase() + s.slice(1) + (/[.!?]$/.test(s) ? '' : '.') : s);

export const FieldReportPage: React.FC = () => {
  const { user } = useAuth();
  const navigate = useNavigate();
  const mapRef = useRef<FieldMapHandle>(null);
  const [names, setNames] = useState(true);
  const abort = useRef<AbortController | null>(null);
  const headingRef = useRef<HTMLHeadingElement>(null);

  const [corners, setCorners] = useState<Corner[]>([]);
  const [phase, setPhase] = useState<Phase>('drawing');
  const [report, setReport] = useState<FieldReport | null>(null);
  const [failure, setFailure] = useState('');
  const [seconds, setSeconds] = useState(0);
  const [budgetUsed, setBudgetUsed] = useState(false);

  useEffect(() => () => abort.current?.abort(), []);

  useEffect(() => {
    if (phase !== 'reading') return;
    setSeconds(0);
    const t = setInterval(() => setSeconds((s) => s + 1), 1000);
    return () => clearInterval(t);
  }, [phase]);

  useEffect(() => {
    if (phase === 'done') headingRef.current?.focus();
  }, [phase]);

  const check = corners.length >= 3 ? checkOutline(corners) : null;
  const ok = check?.ok === true;
  const problem = check && !check.ok ? sentence(check.error) : '';
  const area = check?.areaHa ?? roughAreaHa(corners);

  const addCorner = useCallback((c: Corner) => setCorners((cur) => [...cur, c]), []);
  const moveCorner = useCallback((i: number, c: Corner) => setCorners((cur) => cur.map((x, k) => (k === i ? c : x))), []);

  const read = async () => {
    if (!ok) return;
    setFailure('');
    setPhase('reading');
    const ctl = new AbortController();
    abort.current = ctl;
    try {
      setReport(await fieldReportApi.analyze(corners, ctl.signal));
      setPhase('done');
    } catch (err) {
      if (axios.isCancel(err)) return; // the farmer pressed Cancel
      const res = axios.isAxiosError(err) ? err.response : undefined;
      const reason = typeof res?.data?.error === 'string' ? res.data.error : '';
      setFailure(withRetryHint(reason, res?.status, res?.headers?.['retry-after']) || 'We could not read your field. Check your connection and try again.');
      setPhase('drawing');
    }
  };

  const cancel = () => {
    abort.current?.abort();
    setPhase('drawing');
  };

  const drawAgain = () => {
    setCorners([]);
    setReport(null);
    setFailure('');
    setPhase('drawing');
  };

  const planNext = (crop: string) => {
    handToPlanner(crop);
    navigate('/finances#rotation');
  };

  if (user?.role !== 'farmer') {
    return (
      <div className="app-container fin-page">
        <h1 className="fin-title">Field Report</h1>
        <div className="fin-error" role="alert"><p>The Field Report is for farmer accounts.</p></div>
      </div>
    );
  }

  return (
    <div className="app-container fin-page">
      <div className="fin-head">
        <div>
          <h1 className="fin-title">Field Report</h1>
          <p className="fin-sub">Draw your field on the map and we read a year of satellite photos of it.</p>
        </div>
      </div>

      {phase === 'done' && report ? (
        <>
          <h2 className="fr-h" tabIndex={-1} ref={headingRef}>Your field report</h2>
          <FieldReportView report={report} onPlanNext={planNext} onDraw={drawAgain} />
        </>
      ) : (
        <>
          <p className="fr-intro">Tap the corners of your field in order, going around it. You can drag a corner to move it. We use free Sentinel-2 satellite photos (about 10 metres a pixel), so small fields give rougher answers. This is a pilot: it shows an estimate, never advice.</p>
          <p className="fr-privacy"><Icon name="lock" /> The outline you draw is sent to our server only to read the photos. It is not saved.</p>

          {!FIELD_MAP.ready && <div className="cal-alert cal-alert--error fr-problem" role="alert"><span>The map is not available right now. Please try again later.</span></div>}
          {budgetUsed && <div className="cal-alert fr-problem" role="status"><span>The map pictures have stopped loading for this visit to keep the service free for everyone. Reload the page to continue.</span></div>}
          {FIELD_MAP.ready && <PlaceSearch disabled={phase === 'reading'} onPick={(p) => mapRef.current?.goTo(p.lng, p.lat, p.bbox)} />}
          {FIELD_MAP.ready && <Suspense fallback={<div className="fr-map" role="status" aria-busy="true"><span className="cal-sr">Loading the map</span></div>}>
            <FieldMap ref={mapRef} names={names} corners={corners} invalid={problem !== ''} disabled={phase === 'reading'} onAdd={addCorner} onMove={moveCorner} onBudget={() => setBudgetUsed(true)} />
          </Suspense>}

          <div className="fr-bar">
            <span className={`fr-area${problem ? ' fr-area--bad' : ''}`} role="status">
              {corners.length === 0 ? 'No corners yet' : `${corners.length} ${corners.length === 1 ? 'corner' : 'corners'}${corners.length >= 3 ? `, about ${area.toFixed(2)} ha` : ''}`}
            </span>
            {placeSearchUrl('x') !== null && <button type="button" className="btn btn-secondary" aria-pressed={names} onClick={() => setNames((v) => !v)}><Icon name="map" /> Place names: {names ? 'on' : 'off'}</button>}
            <button type="button" className="btn btn-secondary" disabled={phase === 'reading'} onClick={() => mapRef.current && addCorner(mapRef.current.centre())}><Icon name="pin" /> Add a corner at the map centre</button>
            <button type="button" className="btn btn-secondary" disabled={corners.length === 0 || phase === 'reading'} onClick={() => setCorners((c) => c.slice(0, -1))}><Icon name="undo" /> Undo last corner</button>
            <button type="button" className="btn btn-secondary" disabled={corners.length === 0 || phase === 'reading'} onClick={() => setCorners([])}><Icon name="trash" /> Clear</button>
            <button type="button" className="btn btn-primary" disabled={!ok || phase === 'reading'} onClick={() => void read()}><Icon name="search" /> Read my field</button>
          </div>

          {problem && <div className="cal-alert fr-problem" role="alert"><span>{problem}</span></div>}
          {failure && <div className="cal-alert cal-alert--error fr-problem" role="alert"><span>{failure}</span></div>}

          {phase === 'reading' && (
            <div className="fr-wait" role="status" aria-live="polite">
              <p><strong>Reading the satellite photos... {seconds} s</strong></p>
              <p className="fr-help">This usually takes 10 to 40 seconds. Please keep this page open.</p>
              <button type="button" className="btn btn-secondary" onClick={cancel}><Icon name="close" /> Cancel</button>
            </div>
          )}
        </>
      )}
    </div>
  );
};
