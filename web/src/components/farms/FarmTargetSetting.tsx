import React, { useEffect, useState } from 'react';
import axios from 'axios';
import { useToast } from '../../contexts/ToastContext';
import { teamFarmsApi } from '../../api/farms';
import { tenantApi } from '../../api/tenant';
import { targetProblem } from '../../utils/farmTarget';
import './farms.css';

/** Settings card for the Municipal/City Admin: how many days the team aims to take to decide a sent farm. */
export const FarmTargetSetting: React.FC = () => {
  const { success } = useToast();
  const [saved, setSaved] = useState<number | null>(null);
  const [text, setText] = useState('');
  const [loadFailed, setLoadFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  useEffect(() => {
    let live = true;
    teamFarmsApi.stats().then(
      (s) => { if (live) { setSaved(s.targetDays ?? 5); setText(String(s.targetDays ?? 5)); } },
      () => { if (live) setLoadFailed(true); },
    );
    return () => { live = false; };
  }, []);

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    const bad = targetProblem(text);
    if (bad || busy) return setProblem(bad);
    setBusy(true);
    setProblem('');
    try {
      await tenantApi.setFarmTarget(Number(text));
      setSaved(Number(text));
      success('Target saved', `Farms should be decided within ${text} ${Number(text) === 1 ? 'day' : 'days'}.`);
    } catch (err) {
      setProblem(axios.isAxiosError(err) && typeof err.response?.data?.error === 'string' ? err.response.data.error : 'We could not save the target. Check your connection and try again.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card settings-main-card farms-page" style={{ padding: '28px' }}>
      <h2 className="settings-section-title" style={{ margin: '0 0 6px', fontSize: 24, fontWeight: 800, color: 'var(--color-dark-green)' }}>Farm checking target</h2>
      <p className="farms-note">How many days your team aims to take to verify or send back a farm a farmer has sent. Farms waiting longer are marked on the Farm Verification page, and your team gets a reminder.</p>
      {loadFailed ? (
        <div className="cal-alert cal-alert--error" role="alert"><span>We could not load the target. Reload the page to try again.</span></div>
      ) : saved === null ? (
        <p className="farms-note" role="status" aria-busy="true">Loading...</p>
      ) : (
        <form className="farms-target" onSubmit={save} noValidate>
          <div>
            <label htmlFor="farm-target-days" className="farms-label">Days (1 to 30)</label>
            <input id="farm-target-days" className="form-input" type="number" inputMode="numeric" min={1} max={30} value={text} onChange={(e) => setText(e.target.value)} aria-describedby={problem ? 'farm-target-problem' : undefined} />
          </div>
          <button type="submit" className="btn btn-primary" disabled={busy || text === String(saved)}>{busy ? 'Saving...' : 'Save target'}</button>
        </form>
      )}
      {problem && <div id="farm-target-problem" className="cal-alert cal-alert--error fr-problem" role="alert"><span>{problem}</span></div>}
    </div>
  );
};
