// The green "online" dot. Screens that draw an avatar ask `useOnline(userId)`; this module batches every id on screen into one request
// (at most 50 per call) to GET /api/presence, repeats it about every 30 s while the page is visible, and tells the avatars that changed.
// A failed call keeps the last answer. Nothing is stored in the browser.
import { useEffect, useSyncExternalStore } from 'react';
import { apiClient } from '../api';

const watching = new Map<string, number>(); // user id -> how many avatars show it
let online = new Set<string>();
const listeners = new Set<() => void>();
let stopPoll: (() => void) | null = null;

// Its own timer, not utils/polling: that one waits 8 times longer while the event stream is up, and presence has no event (the stream being up is exactly
// when people are online). Every 30 s while the page is visible, and once when it becomes visible again.
function startPolling(): () => void {
  const tick = () => { if (document.visibilityState === 'visible') void refresh(); };
  const timer = window.setInterval(tick, 30_000);
  document.addEventListener('visibilitychange', tick);
  return () => { window.clearInterval(timer); document.removeEventListener('visibilitychange', tick); };
}
let queued: number | undefined;

async function refresh(): Promise<void> {
  const ids = [...watching.keys()];
  if (!ids.length) return;
  const next = new Set<string>();
  try {
    for (let i = 0; i < ids.length; i += 50) {
      const res = await apiClient.get<{ online: string[] }>('/api/presence', { params: { ids: ids.slice(i, i + 50).join(',') } });
      for (const id of res.data.online ?? []) next.add(id);
    }
  } catch {
    return; // keep what we knew; the next poll tries again
  }
  if (next.size === online.size && [...next].every((id) => online.has(id))) return;
  online = next;
  listeners.forEach((l) => l());
}

function watch(id: string): () => void {
  watching.set(id, (watching.get(id) ?? 0) + 1);
  if (!stopPoll) stopPoll = startPolling();
  window.clearTimeout(queued);
  queued = window.setTimeout(() => void refresh(), 60); // many avatars appear together: one request
  return () => {
    const n = (watching.get(id) ?? 1) - 1;
    if (n > 0) watching.set(id, n);
    else watching.delete(id);
    if (!watching.size && stopPoll) {
      stopPoll();
      stopPoll = null;
      window.clearTimeout(queued);
      if (online.size) {
        online = new Set();
        listeners.forEach((l) => l());
      }
    }
  };
}

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => listeners.delete(l);
};

/** True while that person has the app open. Pass undefined to ask about nobody. */
export function useOnline(userId?: string): boolean {
  useEffect(() => (userId ? watch(userId) : undefined), [userId]);
  return useSyncExternalStore(subscribe, () => (userId ? online.has(userId) : false));
}

/** For tests: forget everything. */
export function resetPresence(): void {
  watching.clear();
  online = new Set();
  stopPoll?.();
  stopPoll = null;
}
