import React, { useState, useEffect } from 'react';
import { useNavigate } from 'react-router-dom';
import { api } from '../api';
import { db, type CachedFinancialEntry } from '../db/db';
import { useOffline } from '../contexts/OfflineContext';
import { Spinner } from '../components/Spinner';
import { Icon } from '../components/Icon';
import { useAuth } from '../contexts/AuthContext';
import { isNoAnswer } from '../utils/offlineQueue';

const LABEL: Record<string, string> = { produce_sale: 'Produce sale', seeds: 'Seeds', fertilizer: 'Fertilizer', labor: 'Labor', equipment: 'Equipment', other: 'Other' };
/** The categories each side may use (the server enforces the same table). */
const CATEGORIES_FOR: Record<'income' | 'expense', string[]> = { income: ['produce_sale', 'other'], expense: ['seeds', 'fertilizer', 'labor', 'equipment', 'other'] };
const MAX_TITLE = 120, MAX_NOTES = 500, MAX_CROP = 80, MAX_AMOUNT = 100_000_000;
const pesos = (n: number) => `₱${n.toLocaleString('en-PH', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
const todayYmd = () => { const d = new Date(); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; };

/** The first thing wrong with a new entry, in the server's own rules (cleanFinancialRequest), or '' when it is fine. */
export function entryProblem(f: { type: string; category: string; title: string; amount: string; date: string; notes: string; crop: string }, today = todayYmd()): string {
  if (!CATEGORIES_FOR[f.type as 'income' | 'expense']?.includes(f.category)) return 'Choose a category from the list.';
  const title = f.title.trim();
  if (!title) return 'Write what this is for.';
  if (title.length > MAX_TITLE) return `Keep the title under ${MAX_TITLE} characters.`;
  const amt = Number(f.amount);
  if (!(amt > 0) || Math.round(amt * 100) < 1) return 'The amount must be more than zero.';
  if (amt > MAX_AMOUNT) return 'That amount is too large.';
  if (!/^\d{4}-\d{2}-\d{2}$/.test(f.date)) return 'Choose the date.';
  if (f.date > today) return 'The date cannot be in the future.';
  if (f.notes.trim().length > MAX_NOTES) return `Keep the notes under ${MAX_NOTES} characters.`;
  if (f.crop.trim().length > MAX_CROP) return `Keep the crop name under ${MAX_CROP} characters.`;
  return '';
}

export const FinancialTrackerScreen: React.FC = () => {
  const navigate = useNavigate();
  const { user } = useAuth();
  const { isOnline, enqueueOfflineItem } = useOffline();
  const [entries, setEntries] = useState<CachedFinancialEntry[]>([]);
  const [loading, setLoading] = useState(true);

  // New entry modal
  const [showModal, setShowModal] = useState(false);
  const [type, setType] = useState<'income' | 'expense'>('income');
  const [category, setCategory] = useState('produce_sale');
  const [amount, setAmount] = useState('');
  const [title, setTitle] = useState('');
  const [date, setDate] = useState(todayYmd());
  const [notes, setNotes] = useState('');
  const [crop, setCrop] = useState('');
  const [formErr, setFormErr] = useState('');
  const [saving, setSaving] = useState(false);

  const fetchEntries = async () => {
    setLoading(true);
    try {
      const pending = (await db.financialCache.toArray()).filter((e) => e.pendingSync); // waiting to be sent: kept, shown, never counted
      if (navigator.onLine) {
        const data: CachedFinancialEntry[] = await api.listFinancialEntries();
        setEntries([...pending, ...data]);
        await db.financialCache.clear();
        await db.financialCache.bulkPut([...pending, ...data]);
      } else {
        setEntries(await db.financialCache.toArray());
      }
    } catch (e) {
      console.warn('Network request failed, reading financial log from IndexedDB cache:', e);
      setEntries(await db.financialCache.toArray());
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (user?.role === 'farmer') fetchEntries();
  }, [user?.role]);

  // Only what the server saved counts.
  const saved = entries.filter((e) => !e.pendingSync);
  const totalIncome = saved.filter((e) => e.type === 'income').reduce((sum, e) => sum + e.amount, 0);
  const totalExpense = saved.filter((e) => e.type === 'expense').reduce((sum, e) => sum + e.amount, 0);
  const netProfit = totalIncome - totalExpense;

  const handleAddEntry = async (e: React.FormEvent) => {
    e.preventDefault();
    const problem = entryProblem({ type, category, title, amount, date, notes, crop });
    if (problem) { setFormErr(problem); return; }
    setSaving(true); setFormErr('');

    const payload = {
      type,
      category,
      title: title.trim(),
      amount: Math.round(Number(amount) * 100) / 100,
      date,
      ...(notes.trim() ? { notes: notes.trim() } : {}),
      ...(crop.trim() ? { relatedCrop: crop.trim() } : {}),
    };
    const queue = async () => {
      const tempId = `offline-${Date.now()}`;
      const localRecord: CachedFinancialEntry = { ...payload, id: tempId, pendingSync: true };
      await db.financialCache.put(localRecord);
      await enqueueOfflineItem('FINANCIAL_ENTRY', { ...payload, tempId });
      setEntries((prev) => [localRecord, ...prev]);
    };

    try {
      if (isOnline) {
        await api.createFinancialEntry(payload);
        await fetchEntries();
      } else {
        await queue();
      }
      setShowModal(false);
      setAmount(''); setTitle(''); setNotes(''); setCrop(''); setDate(todayYmd());
    } catch (err: any) {
      // Only "no answer" is queued. A refusal keeps the form open with the server's words.
      if (isNoAnswer(err)) {
        await queue();
        setShowModal(false);
        setAmount(''); setTitle(''); setNotes(''); setCrop(''); setDate(todayYmd());
      } else {
        setFormErr(err.response?.data?.error || 'The server did not accept this entry. Check it and try again.');
      }
    } finally {
      setSaving(false);
    }
  };

  if (user && user.role !== 'farmer') {
    return <div className="scroll-content"><div className="rbac-box">Farm finances are only for farmers.</div></div>;
  }

  return (
    <div>
      {/* ── Top Bar ──────────────────────────────────────────── */}
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate('/dashboard')}>
          <span aria-hidden="true">←</span> Back
        </button>
        <div className="top-bar-title">Financial Tracker</div>
        <button className="btn-action" onClick={() => { setFormErr(''); setShowModal(true); }}>
          + Log
        </button>
      </div>

      {/* ── Net Profit Summary Header ─────────────────────────── */}
      <div className="summary-box">
        <div className="net-box">
          <div className="net-label">Net Profit / Loss</div>
          <div className={`net-value ${netProfit < 0 ? 'negative' : ''}`}>
            {netProfit < 0 ? '-' : ''}{pesos(Math.abs(netProfit))}
          </div>
        </div>

        <div className="stat-row">
          <div className="stat-card">
            <div className="stat-label">Income</div>
            <div className="stat-income">+{pesos(totalIncome)}</div>
          </div>
          <div className="stat-divider" />
          <div className="stat-card">
            <div className="stat-label">Expenses</div>
            <div className="stat-expense">-{pesos(totalExpense)}</div>
          </div>
        </div>
      </div>

      {/* ── Transaction Log List ───────────────────────────────── */}
      <div className="scroll-content">
        <div className="section-title" style={{ marginBottom: 12 }}>Transaction Log</div>
        {loading ? (
          <Spinner />
        ) : entries.length === 0 ? (
          <div className="empty-card">
            <div className="empty-icon"><Icon name="chart" /></div>
            <div className="empty-title">No financial records</div>
            <div className="empty-desc">Tap "+ Log" above to record your farm income or expenses.</div>
          </div>
        ) : (
          entries.map((item) => (
            <div key={item.id} className="item-card">
              <div className="item-left">
                <div className={`icon-circle ${item.type === 'income' ? 'income-circle' : 'expense-circle'}`}>
                  {item.type === 'income' ? '↗' : '↘'}
                </div>
                <div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                    <span className="item-category">{LABEL[item.category] ?? 'Other'}</span>
                    {item.pendingSync && (
                      <span className="pending-badge">Pending Sync <Icon name="pending" /></span>
                    )}
                  </div>
                  <div className="item-desc">{item.title ?? (item as unknown as { description?: string }).description}</div>
                  <div className="item-desc">{new Date(item.date).toLocaleDateString('en-PH', { month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' })}{item.pendingSync ? ' · not counted until sent' : ''}</div>
                </div>
              </div>
              <div className={`item-amount ${item.type === 'income' ? 'amount-income' : 'amount-expense'}`}>
                {item.type === 'income' ? '+' : '-'}{pesos(item.amount)}
              </div>
            </div>
          ))
        )}
      </div>

      {/* ── Log Entry Modal ────────────────────────────────────── */}
      {showModal && (
        <div className="modal-backdrop" onClick={() => setShowModal(false)}>
          <div className="modal-sheet" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <div className="modal-title">Log Financial Entry</div>
              <button className="modal-close" type="button" aria-label="Close" onClick={() => setShowModal(false)}><Icon name="close" /></button>
            </div>

            <form onSubmit={handleAddEntry}>
              {/* Type selector */}
              <div className="type-selector">
                <button
                  type="button"
                  className={`type-option ${type === 'income' ? 'income-active' : ''}`}
                  aria-pressed={type === 'income'}
                  onClick={() => { setType('income'); setCategory('produce_sale'); }}
                >
                  Income (+)
                </button>
                <button
                  type="button"
                  className={`type-option ${type === 'expense' ? 'expense-active' : ''}`}
                  aria-pressed={type === 'expense'}
                  onClick={() => { setType('expense'); setCategory('seeds'); }}
                >
                  Expense (-)
                </button>
              </div>

              <div className="field">
                <label className="label" htmlFor="fin-category">Category</label>
                <select id="fin-category" className="input" value={category} onChange={(e) => setCategory(e.target.value)}>
                  {CATEGORIES_FOR[type].map((c) => <option key={c} value={c}>{LABEL[c]}</option>)}
                </select>
              </div>

              <div className="field">
                <label className="label" htmlFor="fin-title">What is it for?</label>
                <input id="fin-title" className="input" placeholder="e.g. Sold 50 sacks of palay" maxLength={MAX_TITLE} value={title} onChange={(e) => setTitle(e.target.value)} required />
              </div>

              <div className="field">
                <label className="label" htmlFor="fin-amount">Amount (₱)</label>
                <input id="fin-amount" className="input" type="number" step="0.01" min="0.01" inputMode="decimal" placeholder="e.g. 15000" value={amount} onChange={(e) => setAmount(e.target.value)} required />
              </div>

              <div className="field">
                <label className="label" htmlFor="fin-date">Date</label>
                <input id="fin-date" className="input" type="date" max={todayYmd()} value={date} onChange={(e) => setDate(e.target.value)} required />
              </div>

              <div className="field">
                <label className="label" htmlFor="fin-crop">Crop (optional)</label>
                <input id="fin-crop" className="input" maxLength={MAX_CROP} value={crop} onChange={(e) => setCrop(e.target.value)} />
              </div>

              <div className="field">
                <label className="label" htmlFor="fin-notes">Notes (optional)</label>
                <input id="fin-notes" className="input" maxLength={MAX_NOTES} value={notes} onChange={(e) => setNotes(e.target.value)} />
              </div>

              <div role="status" aria-live="polite">{formErr && <div className="error-box">{formErr}</div>}</div>

              <button className="btn btn-primary" type="submit" disabled={saving}>
                {saving ? <Spinner size={20} /> : !isOnline ? <>Save Offline <Icon name="bolt" /></> : 'Save Entry'}
              </button>
            </form>
          </div>
        </div>
      )}
    </div>
  );
};
