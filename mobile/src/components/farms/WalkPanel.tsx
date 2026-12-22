import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Icon } from '../Icon';
import { F } from '../../screens/farms/strings';
import type { Corner } from '../../utils/fieldGeometry';
import { judgeFix, pathLengthM, signalOf, walkToCorners } from '../../utils/walkPath';

type Phase = 'explain' | 'walking' | 'paused' | 'denied' | 'nogps';

/** "Walk the edge": records the phone's location path in memory only (never stored or sent), then hands corners to the normal editor. */
export const WalkPanel: React.FC<{ replacing: boolean; onFinish: (c: Corner[]) => void; onTap: () => void; onActive: (a: boolean) => void; onTrack: (path: Corner[], here: Corner | null) => void }> = ({ replacing, onFinish, onTap, onActive, onTrack }) => {
  const [phase, setPhase] = useState<Phase>('explain');
  const [msg, setMsg] = useState('');
  const [stats, setStats] = useState({ corners: 0, metres: 0, accuracy: NaN });
  const path = useRef<Corner[]>([]);
  const watch = useRef<number | null>(null);
  const lock = useRef<{ release: () => Promise<void> } | null>(null);
  const live = useRef(false);

  const stop = useCallback(() => {
    if (watch.current !== null) navigator.geolocation.clearWatch(watch.current);
    watch.current = null;
    void lock.current?.release().catch(() => undefined);
    lock.current = null;
  }, []);
  useEffect(() => () => { stop(); onTrack([], null); }, [stop]); // eslint-disable-line react-hooks/exhaustive-deps

  const keepAwake = () => {
    const w = (navigator as unknown as { wakeLock?: { request: (t: 'screen') => Promise<{ release: () => Promise<void> }> } }).wakeLock;
    w?.request('screen').then((l) => { if (live.current) lock.current = l; else void l.release(); }, () => undefined); // best effort
  };
  useEffect(() => { // the lock is let go when the page is hidden: ask again when it is back
    const back = () => { if (document.visibilityState === 'visible' && live.current) keepAwake(); };
    document.addEventListener('visibilitychange', back);
    return () => document.removeEventListener('visibilitychange', back);
  }, []);

  const begin = (first: boolean) => {
    if (!navigator.geolocation) { setPhase('nogps'); return; }
    if (first) { path.current = []; setStats({ corners: 0, metres: 0, accuracy: NaN }); }
    live.current = true; onActive(true); keepAwake();
    setPhase('walking'); setMsg(F.walkStarted);
    watch.current = navigator.geolocation.watchPosition((p) => {
      const fix = { lng: p.coords.longitude, lat: p.coords.latitude, accuracy: p.coords.accuracy };
      const verdict = judgeFix(path.current[path.current.length - 1] ?? null, fix);
      if (verdict === 'weak') setMsg(F.walkWaiting(fix.accuracy));
      else { setMsg(F.walkStarted); if (verdict === 'take') path.current.push([fix.lng, fix.lat]); }
      onTrack(path.current.slice(), [fix.lng, fix.lat]);
      setStats({ corners: path.current.length, metres: pathLengthM(path.current), accuracy: fix.accuracy });
    }, (e) => {
      if (e.code === 1) { stop(); live.current = false; onActive(false); setPhase('denied'); onTrack([], null); } else setMsg(F.walkLost);
    }, { enableHighAccuracy: true, maximumAge: 0, timeout: 20000 });
  };
  const pause = () => { stop(); live.current = false; setPhase('paused'); setMsg(F.walkPaused); };
  const finish = () => {
    const corners = walkToCorners(path.current);
    if (corners.length < 3) { setMsg(F.walkTooShort); return; }
    stop(); live.current = false; onActive(false); onTrack([], null); onFinish(corners);
  };

  if (phase === 'denied' || phase === 'nogps') {
    return (
      <div className="pf-card">
        <div className="pf-note pf-note--warn" role="status">{phase === 'denied' ? F.walkDenied : F.walkNoGps}</div>
        <button type="button" className="btn btn-primary" onClick={onTap}><Icon name="pin" /> {F.walkTapInstead}</button>
      </div>
    );
  }
  if (phase === 'explain') {
    return (
      <div className="pf-card">
        <h2 className="pf-title">{F.walkTitle}</h2>
        <p className="pf-meta">{F.walkWhy}</p>
        {replacing && <p className="pf-meta"><strong>{F.walkReplace}</strong></p>}
        <button type="button" className="btn btn-primary" onClick={() => begin(true)}><Icon name="location" /> {F.walkStart}</button>
        <button type="button" className="btn btn-secondary" onClick={onTap}>{F.walkTapInstead}</button>
      </div>
    );
  }
  const sig = Number.isFinite(stats.accuracy) ? signalOf(stats.accuracy) : null;
  return (
    <>
      <div className="pf-card">
        <h2 className="pf-title">{phase === 'walking' ? F.walkingLabel : F.pausedLabel}</h2>
        <div className="pf-meta" aria-live="polite" role="status">{msg}</div>
        <div className="pf-meta" style={{ fontSize: 16 }}><strong>{Math.round(stats.metres)} m</strong>{F.walkedTail}<strong>{stats.corners}</strong>{F.pointWord(stats.corners)}{stats.corners < 3 && F.walkMin}</div>
        <div className="pf-meta">{sig ? `${F.walkSignal[sig]} (about ${Math.round(stats.accuracy)} m)` : F.walkLooking}</div>
      </div>
      <div className="pf-bar">
        {phase === 'walking'
          ? <button type="button" className="btn btn-secondary" onClick={pause}><Icon name="pause" /> {F.walkPause}</button>
          : <button type="button" className="btn btn-secondary" onClick={() => begin(false)}><Icon name="location" /> {F.walkResume}</button>}
        <button type="button" className="btn btn-primary" onClick={finish}><Icon name="approved" /> {F.walkFinish}</button>
      </div>
    </>
  );
};
