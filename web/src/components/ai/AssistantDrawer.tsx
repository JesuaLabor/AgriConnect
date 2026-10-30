import React, { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useNavigate } from 'react-router-dom';
import { aiApi, streamChat } from '../../api/ai';
import { useToast } from '../../contexts/ToastContext';
import type { AiAction, AiConversation, AiMessage, AiStatus } from '../../types/ai';
import { ConfirmActionCard } from './ConfirmActionCard';
import { AGRIBOT_PAGES, storeInviteDraft, storeProgramDraft } from '../../utils/agribot';
import { GUIDES, startGuide } from '../../utils/guides';
import { Icon } from '../Icon';
import { Markdown } from './Markdown';
import { AI_STATUS_CHANGED } from './useAiStatus';

import { CloseButton } from '../CloseButton';
const SUGGESTIONS_BASIC = ['How do I invite a farmer?', 'How do I record market prices?', 'What does the audit trail record?'];
const SUGGESTIONS_TOOLS = ['Who is waiting for approval?', 'How did our prices move this month?', 'What happened in the audit trail this week?'];
const SUGGESTIONS_MEMBER = ['What programs are open now?', 'What are the latest crop prices?', 'How do I sell my produce?'];
const SUGGESTIONS_MEMBER_BASIC = ['How do I sell my produce?', 'How do I follow a crop price?', 'How do I join a government program?'];

interface Turn extends AiMessage {
  pending?: boolean;
  failed?: boolean;
}

/** The assistant: a panel on the right (a sheet on phones). It answers as it is written and shows which lookups it used. */
export const AssistantDrawer: React.FC<{ onClose: () => void; status: AiStatus }> = ({ onClose, status }) => {
  const supportsTools = status.supportsTools;
  const member = !!status.member;
  const { error: toastError, success } = useToast();
  const navigate = useNavigate();
  const [needsConsent, setNeedsConsent] = useState(!!status.needsConsent);
  const [confirmWithdraw, setConfirmWithdraw] = useState(false);
  const [turns, setTurns] = useState<Turn[]>([]);
  const [conversationId, setConversationId] = useState<string | undefined>();
  const [history, setHistory] = useState<AiConversation[] | null>(null);
  const [showHistory, setShowHistory] = useState(false);
  const guides = (status.guides ?? []).filter((g) => GUIDES[g.id]);
  const [showGuides, setShowGuides] = useState(false);
  const [input, setInput] = useState('');
  const [busy, setBusy] = useState(false);
  const abort = useRef<AbortController | null>(null);
  const endRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    inputRef.current?.focus();
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('keydown', onKey);
      abort.current?.abort(); // closing the panel stops the answer, and the tokens
    };
  }, [onClose]);

  useEffect(() => {
    endRef.current?.scrollIntoView({ block: 'end' });
  }, [turns]);

  const loadHistory = useCallback(async () => {
    try {
      setHistory(await aiApi.conversations());
    } catch {
      setHistory([]);
    }
  }, []);

  const send = async (text: string) => {
    const message = text.trim();
    if (!message || busy) return;
    setInput('');
    setShowHistory(false);
    setBusy(true);
    setTurns((t) => [...t, { role: 'user', text: message }, { role: 'assistant', text: '', tools: [], pending: true }]);
    const ctl = new AbortController();
    abort.current = ctl;
    const patch = (fn: (a: Turn) => Turn) => setTurns((t) => t.map((x, i) => (i === t.length - 1 ? fn(x) : x)));
    try {
      await streamChat({ conversationId, message }, (e) => {
        if (e.type === 'conversation') setConversationId(e.id);
        else if (e.type === 'delta') patch((a) => ({ ...a, text: a.text + e.text }));
        else if (e.type === 'tool') patch((a) => ({ ...a, tools: [...(a.tools ?? []), e.label] }));
        else if (e.type === 'action') patch((a) => ({ ...a, actions: [...(a.actions ?? []), e.action] }));
        else if (e.type === 'error') patch((a) => ({ ...a, text: a.text || e.message, failed: true, pending: false }));
        else if (e.type === 'done') patch((a) => ({ ...a, pending: false }));
      }, ctl.signal);
      patch((a) => ({ ...a, pending: false }));
    } catch (err: any) {
      if (err?.message?.includes('accept the notice')) {
        setNeedsConsent(true);
        setTurns((t) => t.slice(0, -2));
      } else if (err?.name !== 'AbortError') patch((a) => ({ ...a, text: a.text || err?.message || 'The assistant could not answer.', failed: true, pending: false }));
    } finally {
      setBusy(false);
      abort.current = null;
    }
  };

  const open = async (c: AiConversation) => {
    try {
      const msgs = await aiApi.messages(c.id);
      setTurns(msgs.map((m) => ({ ...m })));
      setConversationId(c.id);
      setShowHistory(false);
    } catch {
      setTurns([{ role: 'assistant', text: 'That conversation could not be opened.', failed: true }]);
    }
  };

  const fresh = () => {
    abort.current?.abort();
    setTurns([]);
    setConversationId(undefined);
    setShowHistory(false);
    setBusy(false);
    inputRef.current?.focus();
  };

  const removeCurrent = async (id: string) => {
    try {
      await aiApi.remove(id);
    } catch {
      /* already gone */
    }
    if (id === conversationId) fresh();
    loadHistory();
  };

  /** A button only navigates (and hands a draft to the form): it never saves anything. */
  const run = (a: AiAction) => {
    if (a.type === 'open_page') {
      const path = a.page ? AGRIBOT_PAGES[a.page] : undefined;
      if (!path) return;
      navigate(path);
    } else if (a.type === 'prepare_program' && a.draft) {
      storeProgramDraft(a.draft);
      navigate('/programs/manage');
    } else if (a.type === 'start_guide' && a.guide) {
      if (!startGuide(a.guide)) return;
      onClose(); // the panel would cover what the guide points at
      return;
    } else if (a.type === 'prepare_invite' && a.invite) {
      storeInviteDraft(a.invite);
      navigate('/team');
    } else {
      return;
    }
    if (window.matchMedia('(max-width: 768px)').matches) onClose(); // on a phone the panel would cover the page
  };

  const accept = async () => {
    try {
      await aiApi.acceptConsent();
      setNeedsConsent(false);
      window.dispatchEvent(new Event(AI_STATUS_CHANGED));
    } catch {
      toastError('Could not continue', 'Please try again.');
    }
  };

  const withdraw = async () => {
    try {
      await aiApi.withdrawConsent();
      success('Done', 'Your conversations were deleted and your consent withdrawn.');
      window.dispatchEvent(new Event(AI_STATUS_CHANGED));
      onClose();
    } catch {
      toastError('Could not do that', 'Please try again.');
    }
  };

  const suggestions = member ? (supportsTools ? SUGGESTIONS_MEMBER : SUGGESTIONS_MEMBER_BASIC) : supportsTools ? SUGGESTIONS_TOOLS : SUGGESTIONS_BASIC;

  // In the page body, not in the header: the header is its own stacking context, which would put the phone's bottom bar above the panel.
  return createPortal(
    <aside className="ai-drawer" role="complementary" aria-label="AgriBot">
      <style>{`
        .ai-drawer { position: fixed; top: 0; right: 0; bottom: 0; width: min(440px, 100vw); z-index: 10001; display: flex; flex-direction: column; background: var(--color-surface, #FFFFFF); color: var(--color-text, #0F172A); border-left: 1.5px solid var(--color-border, #E2E8F0); box-shadow: -10px 0 30px rgba(0,0,0,0.15); }
        .ai-drawer a { color: #15803D; }
        .ai-bubble-user { align-self: flex-end; background: #166534; color: #FFFFFF; border-radius: 14px 14px 4px 14px; padding: 9px 13px; max-width: 88%; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 14px; }
        .ai-bubble-bot { align-self: flex-start; background: var(--color-bg, #F1F5F9); border-radius: 14px 14px 14px 4px; padding: 9px 13px; max-width: 94%; font-size: 14px; }
        .ai-chip { display: inline-block; font-size: 11px; font-weight: 700; padding: 2px 8px; border-radius: 12px; background: rgba(22,101,52,0.12); color: #166534; margin: 0 4px 4px 0; }
        .ai-sugg { text-align: left; border: 1.5px solid var(--color-border, #E2E8F0); background: transparent; color: inherit; border-radius: 12px; padding: 9px 12px; font-size: 13px; cursor: pointer; }
        .ai-sugg:hover, .ai-sugg:focus-visible { border-color: #16A34A; outline: none; }
        @media (max-width: 640px) { .ai-drawer { top: 8vh; width: 100vw; border-left: none; border-radius: 18px 18px 0 0; border-top: 1.5px solid var(--color-border, #E2E8F0); } }
        @media (prefers-reduced-motion: no-preference) { .ai-cursor { animation: ai-blink 1s steps(2) infinite; } @keyframes ai-blink { 50% { opacity: 0; } } }
      `}</style>

      <header style={{ display: 'flex', alignItems: 'center', gap: 8, padding: '12px 14px', borderBottom: '1px solid var(--color-border, #E2E8F0)' }}>
        <Icon name="sparkles" />
        <strong style={{ flex: 1, fontSize: 15 }}>AgriBot</strong>
        {guides.length > 0 && <button type="button" className="btn btn-secondary" style={{ padding: '4px 10px', fontSize: 12 }} onClick={() => { setShowGuides((v) => !v); setShowHistory(false); }} aria-expanded={showGuides}>Guides</button>}
        <button type="button" className="btn btn-secondary" style={{ padding: '4px 10px', fontSize: 12 }} onClick={() => { setShowHistory((v) => !v); setShowGuides(false); if (!history) loadHistory(); }} aria-expanded={showHistory}>History</button>
        <button type="button" className="btn btn-secondary" style={{ padding: '4px 10px', fontSize: 12 }} onClick={fresh}>New chat</button>
        <CloseButton onClick={onClose} label="Close AgriBot" size="sm" />
      </header>

      {needsConsent ? (
        <div style={{ flex: 1, overflowY: 'auto', padding: 18, display: 'flex', flexDirection: 'column', gap: 12 }}>
          <p style={{ margin: 0, fontSize: 16, fontWeight: 800 }}>Before you start</p>
          <p style={{ margin: 0, fontSize: 14, lineHeight: 1.6 }}>{status.notice}</p>
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <button type="button" className="btn btn-primary" onClick={accept}>I understand, continue</button>
            <button type="button" className="btn btn-secondary" onClick={onClose}>Not now</button>
          </div>
        </div>
      ) : (
      <>
      {showGuides && (
        <div style={{ maxHeight: '45%', overflowY: 'auto', borderBottom: '1px solid var(--color-border, #E2E8F0)', padding: 10 }}>
          <p style={{ margin: '0 0 8px', fontSize: 12, color: 'var(--color-text-secondary, #64748B)' }}>Step-by-step guides. They highlight the real buttons on screen; you do every click yourself.</p>
          <div style={{ display: 'grid', gap: 6 }}>
            {guides.map((g) => <button key={g.id} type="button" className="ai-sugg" onClick={() => { startGuide(g.id); onClose(); }}>{g.title}</button>)}
          </div>
        </div>
      )}

      {showHistory && (
        <div style={{ maxHeight: '38%', overflowY: 'auto', borderBottom: '1px solid var(--color-border, #E2E8F0)', padding: 8 }}>
          {history === null ? <p style={{ margin: 6, fontSize: 13 }}>Loading…</p> : history.length === 0 ? <p style={{ margin: 6, fontSize: 13, color: 'var(--color-text-secondary, #64748B)' }}>No earlier conversations.</p> : (
            <ul style={{ listStyle: 'none', margin: 0, padding: 0, display: 'grid', gap: 4 }}>
              {history.map((c) => (
                <li key={c.id} style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                  <button type="button" className="ai-sugg" style={{ flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} onClick={() => open(c)}>{c.title}</button>
                  <button type="button" onClick={() => removeCurrent(c.id)} aria-label={`Delete the conversation ${c.title}`} style={{ border: 'none', background: 'transparent', cursor: 'pointer', color: '#B91C1C' }}><Icon name="trash" /></button>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}

      <div role="log" aria-live="polite" aria-label="Conversation" style={{ flex: 1, overflowY: 'auto', padding: 14, display: 'flex', flexDirection: 'column', gap: 10 }}>
        {turns.length === 0 && (
          <div>
            <p style={{ margin: '0 0 6px', fontSize: 14, fontWeight: 700 }}>Hello! I’m AgriBot. Ask me about AgriConnect.</p>
            <p style={{ margin: '0 0 12px', fontSize: 13, color: 'var(--color-text-secondary, #64748B)', lineHeight: 1.5 }}>
              {member
                ? `${supportsTools ? 'I can explain how AgriConnect works and tell you about your municipality’s open programs and market prices. ' : 'I can explain how AgriConnect works. '}I know nothing about you or your account, and I cannot change anything. Please do not type personal details. Check important things with your municipal agriculture office.`
                : `${supportsTools ? 'I can explain how things work and look up your municipality’s own figures, within what you are allowed to see. ' : 'I can explain how the platform works. '}I cannot change anything, and I do not see farmers’, buyers’ or suppliers’ personal details. Check important numbers in the app.`}
            </p>
            <div style={{ display: 'grid', gap: 6 }}>{suggestions.map((s) => <button key={s} type="button" className="ai-sugg" onClick={() => send(s)}>{s}</button>)}</div>
            {guides.length > 0 && (
              <button type="button" onClick={() => setShowGuides(true)} style={{ marginTop: 12, border: 'none', background: 'transparent', color: '#15803D', textDecoration: 'underline', cursor: 'pointer', fontSize: 13, padding: 0 }}>Show me step by step ({guides.length} guides)</button>
            )}
          </div>
        )}
        {turns.map((t, i) =>
          t.role === 'user' ? (
            <div key={i} className="ai-bubble-user">{t.text}</div>
          ) : (
            <div key={i} className="ai-bubble-bot" style={t.failed ? { border: '1px solid #FECACA', background: '#FEF2F2', color: '#991B1B' } : undefined}>
              {(t.tools ?? []).length > 0 && <div style={{ marginBottom: 4 }}>{Array.from(new Set(t.tools)).map((l) => <span key={l} className="ai-chip">{l}</span>)}</div>}
              {t.text ? <Markdown text={t.text} /> : t.pending ? <span role="status">Thinking…</span> : null}
              {t.pending && t.text && <span className="ai-cursor" aria-hidden="true">▍</span>}
              {(t.actions ?? []).length > 0 && (
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginTop: 8 }}>
                  {(t.actions ?? []).map((a, k) => (
                    a.type === 'confirm_action' ? (
                      <div key={k} style={{ flexBasis: '100%' }}><ConfirmActionCard action={a} onDone={() => { if (window.matchMedia('(max-width: 768px)').matches) onClose(); }} /></div>
                    ) : a.type === 'prepare_invite' && !a.invite ? (
                      <button key={k} type="button" className="btn btn-secondary" style={{ padding: '6px 12px', fontSize: 13 }} disabled title="Invitation details are not kept, so this button cannot be used again">Invitation form (no longer available)</button>
                    ) : (
                      <button key={k} type="button" className="btn btn-primary" style={{ padding: '6px 12px', fontSize: 13 }} onClick={() => run(a)}>{a.label}</button>
                    )
                  ))}
                </div>
              )}
            </div>
          ),
        )}
        <div ref={endRef} />
      </div>

      <form onSubmit={(e) => { e.preventDefault(); send(input); }} style={{ display: 'flex', gap: 8, padding: 12, borderTop: '1px solid var(--color-border, #E2E8F0)', alignItems: 'flex-end' }}>
        <textarea
          ref={inputRef}
          className="form-input"
          aria-label="Your message"
          placeholder="Ask a question…"
          value={input}
          rows={2}
          maxLength={member ? 1000 : 4000}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); send(input); } }}
          style={{ flex: 1, resize: 'none', fontSize: 14 }}
        />
        {busy ? (
          <button type="button" className="btn btn-secondary" onClick={() => abort.current?.abort()}>Stop</button>
        ) : (
          <button type="submit" className="btn btn-primary" disabled={!input.trim()}>Send</button>
        )}
      </form>
      {member && (
        <div style={{ padding: '0 12px 12px', fontSize: 12, color: 'var(--color-text-secondary, #64748B)' }}>
          {!confirmWithdraw ? (
            <button type="button" onClick={() => setConfirmWithdraw(true)} style={{ border: 'none', background: 'transparent', color: 'inherit', textDecoration: 'underline', cursor: 'pointer', fontSize: 12, padding: 0 }}>Delete my conversations and withdraw my consent</button>
          ) : (
            <span role="alert">Delete everything you asked and stop using the assistant?{' '}
              <button type="button" className="btn btn-primary" style={{ padding: '2px 10px', fontSize: 12 }} onClick={withdraw}>Yes, delete</button>{' '}
              <button type="button" className="btn btn-secondary" style={{ padding: '2px 10px', fontSize: 12 }} onClick={() => setConfirmWithdraw(false)}>Keep</button>
            </span>
          )}
        </div>
      )}
      </>
      )}
    </aside>,
    document.body,
  );
};
