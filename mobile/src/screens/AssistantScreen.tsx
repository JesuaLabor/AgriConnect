import React, { useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { aiApi, streamChat, type AiConversation, type AiStatus } from '../api/ai';
import { useOffline } from '../contexts/OfflineContext';
import { Spinner } from '../components/Spinner';
import { Sheet } from '../components/Sheet';
import { Markdown } from '../components/Markdown';

interface Turn { role: 'user' | 'assistant'; text: string; tools?: string[]; pending?: boolean; failed?: boolean }

/** AgriBot for farmers, buyers and suppliers: only where the municipality switched it on for their role, after the notice is accepted. */
export const AssistantScreen: React.FC = () => {
  const navigate = useNavigate();
  const { isOnline } = useOffline();
  const [status, setStatus] = useState<AiStatus | null>(null);
  const [state, setState] = useState<'loading' | 'ok' | 'failed'>('loading');
  const [turns, setTurns] = useState<Turn[]>([]);
  const [conversationId, setConversationId] = useState<string | undefined>();
  const [input, setInput] = useState('');
  const [busy, setBusy] = useState(false);
  const [history, setHistory] = useState<AiConversation[] | null>(null);
  const [showHistory, setShowHistory] = useState(false);
  const [confirmWithdraw, setConfirmWithdraw] = useState(false);
  const [note, setNote] = useState('');
  const abort = useRef<AbortController | null>(null);
  const end = useRef<HTMLDivElement>(null);

  useEffect(() => {
    aiApi.status().then((s) => { setStatus(s); setState('ok'); }).catch(() => setState('failed'));
    return () => abort.current?.abort(); // leaving the screen stops the answer, and the tokens
  }, []);
  useEffect(() => { end.current?.scrollIntoView?.({ block: 'end' }); }, [turns]);

  const usable = status?.available && status.member;

  const send = async (e: React.FormEvent) => {
    e.preventDefault();
    const message = input.trim();
    if (!message || busy) return;
    setInput(''); setNote(''); setBusy(true);
    setTurns((t) => [...t, { role: 'user', text: message }, { role: 'assistant', text: '', tools: [], pending: true }]);
    const ctl = new AbortController();
    abort.current = ctl;
    const patch = (fn: (a: Turn) => Turn) => setTurns((t) => t.map((x, i) => (i === t.length - 1 ? fn(x) : x)));
    try {
      await streamChat({ conversationId, message }, (ev) => {
        if (ev.type === 'conversation') setConversationId(ev.id);
        else if (ev.type === 'delta') patch((a) => ({ ...a, text: a.text + ev.text }));
        else if (ev.type === 'tool') patch((a) => ({ ...a, tools: [...(a.tools ?? []), ev.label] }));
        else if (ev.type === 'error') patch((a) => ({ ...a, text: a.text || ev.message, failed: true, pending: false }));
      }, ctl.signal);
      patch((a) => ({ ...a, pending: false }));
    } catch (err: any) {
      if (err?.status === 428) { setStatus((s) => (s ? { ...s, needsConsent: true } : s)); setTurns((t) => t.slice(0, -2)); }
      else if (err?.name !== 'AbortError') patch((a) => ({ ...a, text: a.text || err?.message || 'The assistant could not answer.', failed: true, pending: false }));
    } finally { setBusy(false); abort.current = null; }
  };

  const accept = async () => {
    try { await aiApi.acceptConsent(); setStatus((s) => (s ? { ...s, needsConsent: false } : s)); }
    catch { setNote('Could not save your choice. Try again.'); }
  };

  const fresh = () => { abort.current?.abort(); setTurns([]); setConversationId(undefined); setShowHistory(false); setBusy(false); };

  const openHistory = async () => {
    setShowHistory(true);
    try { setHistory(await aiApi.conversations()); } catch { setHistory([]); }
  };
  const openConversation = async (c: AiConversation) => {
    try {
      setTurns((await aiApi.messages(c.id)).map((m) => ({ role: m.role, text: m.text, tools: m.tools })));
      setConversationId(c.id); setShowHistory(false);
    } catch { setNote('That conversation could not be opened.'); }
  };
  const removeConversation = async (c: AiConversation) => {
    try { await aiApi.remove(c.id); } catch { /* already gone */ }
    setHistory((h) => (h ?? []).filter((x) => x.id !== c.id));
    if (c.id === conversationId) fresh();
  };
  const withdraw = async () => {
    try { await aiApi.withdrawConsent(); fresh(); setHistory(null); setConfirmWithdraw(false); setStatus((s) => (s ? { ...s, needsConsent: true } : s)); setNote('Your conversations were deleted and your consent withdrawn.'); }
    catch { setNote('Could not withdraw. Try again.'); setConfirmWithdraw(false); }
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', minHeight: '100%' }}>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate('/dashboard')}><span aria-hidden="true">←</span> Home</button>
        <div className="top-bar-title">AgriBot</div>
        <span style={{ width: 40 }} />
      </div>
      <div role="status" aria-live="polite">{note && <div className="success-box" style={{ margin: '8px 16px' }}>{note}</div>}</div>
      <div className="scroll-content" style={{ flex: 1 }}>
        {state === 'loading' && <Spinner />}
        {state === 'failed' && <div className="error-box">Could not reach the assistant. Check your connection.</div>}
        {state === 'ok' && !usable && (
          <div className="empty-card"><div className="empty-title">AgriBot is not available</div><div className="empty-desc">Your municipality has not switched the assistant on for your account.</div></div>
        )}
        {state === 'ok' && usable && status?.needsConsent && (
          <div>
            <h2 className="section-title">Before you start</h2>
            <p style={{ lineHeight: 1.6 }}>{status.notice}</p>
            <button className="btn btn-primary" type="button" onClick={accept}>I understand, continue</button>
            <button className="btn btn-secondary" type="button" onClick={() => navigate('/dashboard')}>Not now</button>
          </div>
        )}
        {state === 'ok' && usable && !status?.needsConsent && (
          <>
            <div style={{ display: 'flex', gap: 8, marginBottom: 8 }}>
              <button type="button" className="btn btn-secondary" style={{ width: 'auto' }} onClick={fresh}>New chat</button>
              <button type="button" className="btn btn-secondary" style={{ width: 'auto' }} onClick={openHistory}>History</button>
            </div>
            <div role="log" aria-label="Conversation with AgriBot" aria-live="polite">
              {turns.length === 0 && <div className="empty-desc">Ask about open government programs or crop prices. Do not type personal details.</div>}
              {turns.map((t, i) => (
                <div key={i} style={{ display: 'flex', justifyContent: t.role === 'user' ? 'flex-end' : 'flex-start', margin: '8px 0' }}>
                  <div style={{ maxWidth: '88%', padding: '8px 12px', borderRadius: 12, background: t.role === 'user' ? 'var(--green-700)' : 'var(--color-surface)', color: t.role === 'user' ? '#fff' : 'inherit', border: t.role === 'user' ? 'none' : '1px solid var(--color-border)' }}>
                    <span className="sr-only">{t.role === 'user' ? 'You' : 'AgriBot'}: </span>
                    {t.role === 'assistant' && (t.tools ?? []).map((l, k) => <div key={k} className="empty-desc">{l}</div>)}
                    {t.role === 'assistant' ? <Markdown text={t.text} /> : t.text}
                    {t.pending && !t.text && <span className="empty-desc">Thinking</span>}
                    {t.failed && <div className="empty-desc" role="alert">The answer did not finish.</div>}
                  </div>
                </div>
              ))}
              <div ref={end} />
            </div>
            <form onSubmit={send} style={{ display: 'flex', gap: 8, marginTop: 8 }}>
              <label className="sr-only" htmlFor="ai-input">Ask AgriBot</label>
              <input id="ai-input" className="input" style={{ flex: 1 }} maxLength={1000} value={input} onChange={(e) => setInput(e.target.value)} disabled={!isOnline} placeholder={isOnline ? 'Ask a question' : 'Offline: connect to ask'} />
              <button className="btn btn-primary" style={{ width: 'auto', marginTop: 0 }} type="submit" disabled={busy || !isOnline || !input.trim()}>{busy ? <Spinner size={18} /> : 'Send'}</button>
            </form>
            <button type="button" className="btn btn-secondary" style={{ marginTop: 16 }} onClick={() => setConfirmWithdraw(true)}>Delete my conversations and withdraw my consent</button>
          </>
        )}
      </div>
      {showHistory && (
        <Sheet title="Earlier conversations" onClose={() => setShowHistory(false)}>
          <div style={{ padding: '0 16px 16px' }}>
            {history === null ? <Spinner /> : history.length === 0 ? <div className="empty-desc">No earlier conversations.</div> : history.map((c) => (
              <div key={c.id} style={{ display: 'flex', gap: 8, alignItems: 'center', margin: '6px 0' }}>
                <button type="button" className="btn btn-secondary" style={{ flex: 1, textAlign: 'left' }} onClick={() => openConversation(c)}>{c.title || 'Conversation'}</button>
                <button type="button" className="btn btn-secondary" style={{ width: 'auto' }} onClick={() => removeConversation(c)}>Delete {c.title || 'conversation'}</button>
              </div>
            ))}
          </div>
        </Sheet>
      )}
      {confirmWithdraw && (
        <Sheet title="Withdraw consent?" onClose={() => setConfirmWithdraw(false)}>
          <div style={{ padding: '0 16px 16px' }}>
            <p>All your conversations with AgriBot are deleted, and you will be asked to accept the notice again before you use it.</p>
            <button className="btn btn-primary" type="button" onClick={withdraw}>Delete and withdraw</button>
            <button className="btn btn-secondary" type="button" onClick={() => setConfirmWithdraw(false)}>Keep my conversations</button>
          </div>
        </Sheet>
      )}
    </div>
  );
};
