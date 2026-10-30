import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { api } from '../api';
import { useAuth } from '../contexts/AuthContext';
import { Icon } from '../components/Icon';
import { Spinner } from '../components/Spinner';
import type { CatalogCrop, MarketPriceRecord, PriceWatch, WatchDirection } from '../types/app';
import { editedSentence, recordedDay } from '../utils/editedNote';

const THRESHOLDS = [5, 10, 20, 30];
const DIRECTIONS: { value: WatchDirection; label: string }[] = [
  { value: 'any', label: 'Up or down' },
  { value: 'up', label: 'Rises' },
  { value: 'down', label: 'Falls' },
];

/** Latest official prices by crop, and price alerts for farmers, buyers and suppliers. */
export const PricesScreen: React.FC = () => {
  const { user } = useAuth();
  const navigate = useNavigate();
  const canFollow = user?.role === 'farmer' || user?.role === 'buyer' || user?.role === 'supplier';

  const [crops, setCrops] = useState<CatalogCrop[]>([]);
  const [cropId, setCropId] = useState('');
  const [records, setRecords] = useState<MarketPriceRecord[]>([]);
  const [watches, setWatches] = useState<PriceWatch[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadingPrices, setLoadingPrices] = useState(false);
  const [sheet, setSheet] = useState<{ crop?: CatalogCrop; watch?: PriceWatch } | null>(null);
  const [pct, setPct] = useState(10);
  const [direction, setDirection] = useState<WatchDirection>('any');
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState<{ ok: boolean; text: string } | null>(null);

  const loadWatches = useCallback(async () => {
    if (!canFollow) return;
    try {
      setWatches(await api.listPriceWatches());
    } catch {
      /* alerts are optional; prices still show */
    }
  }, [canFollow]);

  useEffect(() => {
    (async () => {
      try {
        const list = await api.listCrops();
        setCrops(list);
        setCropId(list[0]?.id ?? '');
      } catch {
        /* shown as the empty state */
      } finally {
        setLoading(false);
      }
    })();
    loadWatches();
  }, [loadWatches]);

  useEffect(() => {
    if (!cropId) return;
    let live = true;
    setLoadingPrices(true);
    api.listMarketPrices(cropId, user?.region).then((r) => live && setRecords(r)).catch(() => live && setRecords([])).finally(() => live && setLoadingPrices(false));
    return () => { live = false; };
  }, [cropId, user?.region]);

  const crop = crops.find((c) => c.id === cropId);
  const latest = useMemo(() => [...records].sort((a, b) => b.recordedAt.localeCompare(a.recordedAt))[0], [records]);
  const following = watches.find((w) => w.cropId === cropId && w.region === user?.region);

  const openFollow = () => {
    if (!crop) return;
    setPct(10);
    setDirection('any');
    setSheet({ crop });
  };
  const openChange = (w: PriceWatch) => {
    setPct(w.thresholdPct);
    setDirection(w.direction);
    setSheet({ watch: w });
  };

  const save = async () => {
    setBusy(true);
    setFeedback(null);
    try {
      if (sheet?.watch) await api.updatePriceWatch(sheet.watch.id, { thresholdPct: pct, direction });
      else if (sheet?.crop) await api.followCrop({ cropId: sheet.crop.id, thresholdPct: pct, direction });
      setFeedback({ ok: true, text: `You will be told when the price moves ${pct}% or more.` });
      setSheet(null);
      loadWatches();
    } catch (err: any) {
      setFeedback({ ok: false, text: err.response?.data?.error || 'Could not save the alert.' });
      setSheet(null);
    } finally {
      setBusy(false);
    }
  };

  const unfollow = async (w: PriceWatch) => {
    try {
      await api.unfollowCrop(w.id);
      setFeedback({ ok: true, text: `You will no longer get alerts for ${w.cropName}.` });
      loadWatches();
    } catch (err: any) {
      setFeedback({ ok: false, text: err.response?.data?.error || 'Could not unfollow.' });
    }
  };

  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate('/dashboard')}><span aria-hidden="true">←</span> Home</button>
        <div className="top-bar-title">Market Prices</div>
        <div style={{ width: 40 }} />
      </div>

      {loading ? (
        <Spinner />
      ) : crops.length === 0 ? (
        <div className="section"><div className="preview-card"><div className="preview-sub">No crops are listed yet.</div></div></div>
      ) : (
        <>
          <div className="chips-wrapper">
            <div className="chips-scroll">
              {crops.map((c) => (
                <button key={c.id} className={`chip ${c.id === cropId ? 'active' : ''}`} onClick={() => setCropId(c.id)}>
                  {c.emoji ? `${c.emoji} ` : ''}{c.name}
                </button>
              ))}
            </div>
          </div>

          {feedback && (
            <div role="status" style={{ margin: '12px 16px 0', padding: '10px 14px', borderRadius: 12, fontSize: 13, fontWeight: 600, background: feedback.ok ? '#dcfce7' : '#fee2e2', color: feedback.ok ? '#15803d' : '#b91c1c' }}>
              {feedback.text}
            </div>
          )}

          <div className="section">
            <div className="section-title" style={{ marginBottom: 12 }}>{crop?.name} in {user?.region || 'your region'}</div>
            {loadingPrices ? (
              <Spinner />
            ) : !latest ? (
              <div className="preview-card"><div className="preview-sub">No price has been recorded for this crop in your region yet.</div></div>
            ) : (
              <div className="preview-card">
                <div className="preview-price-meta">
                  <div className="preview-title">Latest price</div>
                  <div className="price-tag">₱{latest.price.toFixed(2)} / {latest.unit}</div>
                </div>
                <div className="preview-sub"><Icon name="location" /> {latest.marketLocation || 'Market not stated'} · {recordedDay(latest.recordedAt)}</div>
                {latest.edited && <div className="preview-sub" style={{ marginTop: 4 }}><strong>Edited</strong> · {editedSentence(latest)}</div>}
              </div>
            )}
            {canFollow && crop && (
              <button className="btn btn-primary" disabled={!!following} onClick={openFollow}>
                <Icon name="bell" /> {following ? `Following ${crop.name}` : `Follow ${crop.name}`}
              </button>
            )}
          </div>

          {canFollow && (
            <div className="section">
              <div className="section-title" style={{ marginBottom: 12 }}>Your price alerts</div>
              {watches.length === 0 ? (
                <div className="preview-card"><div className="preview-sub">Follow a crop to get a notification when its price moves.</div></div>
              ) : (
                watches.map((w) => (
                  <div key={w.id} className="preview-card">
                    <div className="preview-price-meta">
                      <div className="preview-title">{w.cropEmoji ? `${w.cropEmoji} ` : ''}{w.cropName}</div>
                      {w.currentPrice !== undefined && <div className="price-tag">₱{w.currentPrice.toFixed(2)} / {w.unit}</div>}
                    </div>
                    <div className="preview-sub">Alert at {w.thresholdPct}% · {DIRECTIONS.find((d) => d.value === w.direction)?.label} · {w.region}</div>
                    <div style={{ display: 'flex', gap: 8, marginTop: 10 }}>
                      <button className="btn btn-outline" style={{ padding: 8, fontSize: 13 }} onClick={() => openChange(w)} aria-label={`Change alert for ${w.cropName}`}>Change</button>
                      <button className="btn btn-outline" style={{ padding: 8, fontSize: 13 }} onClick={() => unfollow(w)} aria-label={`Unfollow ${w.cropName}`}>Unfollow</button>
                    </div>
                  </div>
                ))
              )}
            </div>
          )}
        </>
      )}

      {sheet && (
        <div className="modal-backdrop" onClick={() => !busy && setSheet(null)}>
          <div className="modal-sheet" role="dialog" aria-modal="true" aria-label="Price alert" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <div className="modal-title">{sheet.watch ? `Change alert: ${sheet.watch.cropName}` : `Follow ${sheet.crop?.name}`}</div>
              <button className="modal-close" onClick={() => setSheet(null)} aria-label="Close"><Icon name="close" /></button>
            </div>
            <div className="field">
              <div className="label">Tell me when the price moves by</div>
              <div className="chips-scroll" style={{ padding: 0, flexWrap: 'wrap' }}>
                {THRESHOLDS.map((t) => <button key={t} className={`chip ${pct === t ? 'active' : ''}`} onClick={() => setPct(t)}>{t}% or more</button>)}
              </div>
            </div>
            <div className="field">
              <div className="label">Direction</div>
              <div className="chips-scroll" style={{ padding: 0, flexWrap: 'wrap' }}>
                {DIRECTIONS.map((d) => <button key={d.value} className={`chip ${direction === d.value ? 'active' : ''}`} onClick={() => setDirection(d.value)}>{d.label}</button>)}
              </div>
            </div>
            <button className="btn btn-primary" disabled={busy} onClick={save}>{busy ? 'Saving…' : sheet.watch ? 'Save' : 'Follow'}</button>
          </div>
        </div>
      )}
    </div>
  );
};
