import React, { useEffect, useState } from 'react';
import { currentSubscription, disablePush, enablePush, pushApi, pushSupported } from '../api/push';

type State = 'checking' | 'hidden' | 'off' | 'on' | 'denied';

/** The switch for notifications on this phone. Hidden when this app or server cannot send them. */
export const PushCard: React.FC = () => {
  const [state, setState] = useState<State>('checking');
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState('');

  useEffect(() => {
    let live = true;
    (async () => {
      if (!pushSupported()) { if (live) setState('hidden'); return; }
      try {
        const cfg = await pushApi.config();
        if (!cfg.enabled) { if (live) setState('hidden'); return; }
        if (Notification.permission === 'denied') { if (live) setState('denied'); return; }
        const sub = await currentSubscription();
        if (live) setState(sub && Notification.permission === 'granted' ? 'on' : 'off');
      } catch { if (live) setState('hidden'); }
    })();
    return () => { live = false; };
  }, []);

  if (state === 'checking' || state === 'hidden') return null;

  const toggle = async () => {
    setBusy(true); setMsg('');
    try {
      if (state === 'on') { await disablePush(); setState('off'); setMsg('Notifications are off on this phone.'); }
      else {
        const r = await enablePush();
        if (r === 'on') { setState('on'); setMsg('Notifications are on for this phone.'); }
        else if (r === 'denied') { setState('denied'); setMsg('Notifications are blocked in your phone settings.'); }
        else setMsg('Notifications are not available right now.');
      }
    } catch { setMsg('Could not change notifications. Check your connection and try again.'); }
    finally { setBusy(false); }
  };

  return (
    <section className="card" aria-labelledby="push-title" style={{ margin: '12px 16px', padding: 16 }}>
      <h2 id="push-title" className="section-title" style={{ marginTop: 0 }}>Notifications on this phone</h2>
      <p className="empty-desc">You get a short alert for a new message, an order update or a payment. The alert never shows names, texts or amounts; open the app to read them.</p>
      {state === 'denied'
        ? <p className="empty-desc">They are blocked for this app. Allow notifications for AgriConnect in your phone's settings, then come back here.</p>
        : (
          <button type="button" role="switch" aria-checked={state === 'on'} className={`btn ${state === 'on' ? 'btn-secondary' : 'btn-primary'}`} disabled={busy} onClick={toggle}>
            {state === 'on' ? 'Turn notifications off' : 'Turn notifications on'}
          </button>
        )}
      <div role="status" aria-live="polite">{msg && <div className="empty-desc">{msg}</div>}</div>
    </section>
  );
};
