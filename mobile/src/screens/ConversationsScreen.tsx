import React, { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { chatApi, type Conversation } from '../api/chat';
import { loadCached } from '../db/apiCache';
import { CacheNote } from '../components/CacheNote';
import { useAuth } from '../contexts/AuthContext';
import { Spinner } from '../components/Spinner';
import { Icon } from '../components/Icon';
import { Avatar, ago } from '../components/community/Sheet';
import { usePolling } from '../utils/usePolling';
import { useServerEvents, isChatEvent } from '../utils/useServerEvents';

export const ConversationsScreen: React.FC = () => {
  const { user } = useAuth();
  const [list, setList] = useState<Conversation[]>([]);
  const [state, setState] = useState<'loading' | 'ok' | 'failed'>('loading');
  const [savedAt, setSavedAt] = useState<number | null>(null);
  const load = () => loadCached('conversations', chatApi.list).then((r) => { setList(r.data); setSavedAt(r.savedAt); setState('ok'); }).catch(() => setState((s) => (s === 'ok' ? s : 'failed')));
  useEffect(() => { load(); }, []);
  usePolling(load, 15000);
  useServerEvents((e) => { if (isChatEvent(e)) load(); });

  return (
    <div>
      <div className="top-bar"><span style={{ width: 40 }} /><div className="top-bar-title">Messages</div><span style={{ width: 40 }} /></div>
      <CacheNote savedAt={savedAt} />
      <div className="scroll-content">
        {state === 'loading' && <Spinner />}
        {state === 'failed' && <div className="error-box">Could not load your messages. Check your connection.</div>}
        {state === 'ok' && list.length === 0 && (
          <div className="empty-card"><div className="empty-icon"><Icon name="comment" /></div><div className="empty-title">No messages yet</div><div className="empty-desc">Start a chat from a crop, a seller or an order.</div></div>
        )}
        {list.map((c) => {
          const other = c.participants.find((p) => p.userId !== user?.id) ?? c.participants[0];
          const unread = c.unreadCounts?.[user?.id ?? ''] || 0;
          return (
            <Link key={c.id} to={`/messages/${c.id}`} className="listing-card" style={{ display: 'flex', gap: 10, alignItems: 'center', textDecoration: 'none', color: 'inherit' }}>
              <Avatar name={other?.name || '?'} photoUrl={other?.photoUrl} />
              <div style={{ flex: 1, minWidth: 0 }}>
                {unread > 0 && <span className="sr-only">{unread} unread. </span>}
                <div className="quick-title">{other?.name}{other?.position ? `, ${other.position}` : ''}</div>
                {c.context?.title && <div className="empty-desc">About: {c.context.title}</div>}
                <div className="empty-desc" style={{ whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis', fontWeight: unread ? 700 : 400 }}>{c.lastMessage?.content ?? 'No messages yet'}</div>
              </div>
              <div className="empty-desc" aria-hidden="true">{c.lastMessage ? ago(c.lastMessage.createdAt) : ''}{unread ? ` · ${unread}` : ''}</div>
            </Link>
          );
        })}
      </div>
    </div>
  );
};
