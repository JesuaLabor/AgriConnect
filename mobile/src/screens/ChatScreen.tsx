import React, { useEffect, useRef, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { chatApi, type ChatMessage, type Conversation } from '../api/chat';
import { useAuth } from '../contexts/AuthContext';
import { useOffline } from '../contexts/OfflineContext';
import { Spinner } from '../components/Spinner';
import { ago } from '../components/community/Sheet';
import { usePolling } from '../utils/usePolling';
import { withRetryHint } from '../utils/retryAfter';
import { useServerEvents, isChatArrival } from '../utils/useServerEvents';

export const ChatScreen: React.FC = () => {
  const { id = '' } = useParams();
  const { user } = useAuth();
  const { isOnline } = useOffline();
  const navigate = useNavigate();
  const [conv, setConv] = useState<Conversation | null>(null);
  const [msgs, setMsgs] = useState<ChatMessage[]>([]);
  const [state, setState] = useState<'loading' | 'ok' | 'missing'>('loading');
  const [more, setMore] = useState(false);
  const [text, setText] = useState('');
  const [sending, setSending] = useState(false);
  const [err, setErr] = useState('');
  const bottom = useRef<HTMLDivElement>(null);
  const stick = useRef(true); // follow new messages unless the person scrolled up to read

  const merge = (a: ChatMessage[], b: ChatMessage[]) => {
    const seen = new Map(a.map((m) => [m.id, m]));
    b.forEach((m) => seen.set(m.id, m));
    return [...seen.values()].sort((x, y) => (x.createdAt < y.createdAt ? -1 : x.createdAt > y.createdAt ? 1 : 0));
  };

  const refresh = async () => {
    try {
      const page = await chatApi.messages(id);
      setMsgs((cur) => merge(cur, page));
      if (state === 'loading') setMore(page.length >= 30);
      setState('ok');
      if (page.some((m) => m.senderId !== user?.id && !m.isRead)) chatApi.markRead(id).catch(() => undefined);
    } catch (e: any) { if (e.response?.status === 404 || e.response?.status === 403) setState('missing'); }
  };

  useEffect(() => { chatApi.get(id).then(setConv).catch(() => setState('missing')); refresh(); }, [id]);
  usePolling(refresh, 10000);
  useServerEvents((e) => { if (isChatArrival(e)) refresh(); }); // not "read": refreshing marks messages read, which would send it again
  useEffect(() => { if (stick.current) bottom.current?.scrollIntoView?.({ block: 'end' }); }, [msgs.length]);

  const [earlierBusy, setEarlierBusy] = useState(false);
  const earlier = async () => {
    setEarlierBusy(true); setErr('');
    try {
      const page = await chatApi.messages(id, msgs[0]?.id);
      setMore(page.length >= 30);
      stick.current = false;
      setMsgs((cur) => merge(cur, page));
    } catch { setErr('Could not load earlier messages. Check your connection and try again.'); }
    finally { setEarlierBusy(false); }
  };

  const send = async (e: React.FormEvent) => {
    e.preventDefault();
    const content = text.trim();
    if (!content) return;
    setSending(true); setErr('');
    try { const m = await chatApi.send(id, content); stick.current = true; setMsgs((cur) => merge(cur, [m])); setText(''); }
    catch (er: any) { setErr(withRetryHint(er.response?.data?.error || '', er.response?.status, er.response?.headers?.['retry-after']) || 'Message not sent. Your text is still here: try again.'); } // nothing is queued offline
    finally { setSending(false); }
  };

  const other = conv?.participants.find((p) => p.userId !== user?.id);
  return (
    <div style={{ display: 'flex', flexDirection: 'column', minHeight: '100%' }}>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate('/messages')}><span aria-hidden="true">←</span> Messages</button>
        <div className="top-bar-title">{other?.name ?? 'Chat'}</div>
        <span style={{ width: 40 }} />
      </div>
      {conv?.context?.title && <div className="empty-desc" style={{ padding: '8px 16px' }}>About: {conv.context.title}</div>}
      <div className="scroll-content" style={{ flex: 1 }}>
        {state === 'loading' && <Spinner />}
        {state === 'missing' && <div className="empty-card"><div className="empty-title">Conversation not found</div></div>}
        {state === 'ok' && (
          <>
            {more && <button type="button" className="btn btn-secondary" disabled={earlierBusy} onClick={earlier}>Show earlier messages</button>}
            <div role="log" aria-label="Messages" aria-live="polite">
              {msgs.length === 0 && <div className="empty-desc">Say hello.</div>}
              {msgs.map((m) => {
                const mine = m.senderId === user?.id;
                return (
                  <div key={m.id} style={{ display: 'flex', justifyContent: mine ? 'flex-end' : 'flex-start', margin: '6px 0' }}>
                    <div style={{ maxWidth: '80%', padding: '8px 12px', borderRadius: 12, background: mine ? 'var(--green-700)' : 'var(--color-surface)', color: mine ? '#fff' : 'inherit', border: mine ? 'none' : '1px solid var(--color-border)' }}>
                      <span className="sr-only">{mine ? 'You' : m.senderName}: </span>{m.content}
                      <div style={{ fontSize: 10, opacity: 0.8 }}>{ago(m.createdAt)}</div>
                    </div>
                  </div>
                );
              })}
              <div ref={bottom} />
            </div>
          </>
        )}
      </div>
      {state === 'ok' && (
        <form onSubmit={send} style={{ padding: 12, display: 'flex', gap: 8, alignItems: 'flex-start' }}>
          <div style={{ flex: 1 }}>
            <label className="sr-only" htmlFor="chat-text">Message</label>
            <input id="chat-text" className="input" maxLength={2000} value={text} onChange={(e) => setText(e.target.value)} placeholder={isOnline ? 'Write a message' : 'Offline: connect to send'} disabled={!isOnline} />
            <div role="status" aria-live="polite">{err && <div className="error-box">{err}</div>}</div>
          </div>
          <button className="btn btn-primary" style={{ width: 'auto', marginTop: 0 }} type="submit" disabled={sending || !isOnline || !text.trim()}>{sending ? <Spinner size={18} /> : 'Send'}</button>
        </form>
      )}
    </div>
  );
};
