import React, { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { chatApi, type ChatContext } from '../api/chat';
import { useOffline } from '../contexts/OfflineContext';
import { Icon } from './Icon';

/** Opens (or continues) a chat with one person. The server decides who may: its refusal is shown as it is. */
export const MessageButton: React.FC<{ recipientId: string; context?: ChatContext; label?: string }> = ({ recipientId, context, label = 'Message' }) => {
  const navigate = useNavigate();
  const { isOnline } = useOffline();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const go = async () => {
    setBusy(true); setErr('');
    try { navigate(`/messages/${(await chatApi.open(recipientId, context)).id}`); }
    catch (e: any) { setErr(e.response?.data?.error || 'Could not open the chat.'); }
    finally { setBusy(false); }
  };
  return (
    <>
      <button type="button" className="btn btn-secondary" disabled={busy || !isOnline} onClick={go}><Icon name="comment" /> {label}</button>
      <div role="status" aria-live="polite">{err && <div className="error-box">{err}</div>}</div>
    </>
  );
};
