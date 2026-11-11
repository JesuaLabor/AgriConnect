// One server-sent event stream per tab or phone (SCALING_PLAN.md phase 2). The server says only THAT something changed ("notification" with a
// kind such as chat_message or order_status, "read" when the person read something in another tab, "resync" after a gap); screens then fetch
// what they show through the ordinary calls. The stream is opened with fetch (EventSource cannot send the Authorization header), is closed
// when the tab has been hidden for a minute, and reconnects with backoff. While it is up the slow safety polls in utils/polling.ts stretch.
import { setStreamUp } from './polling';

export interface ServerEvent {
  type: string; // 'notification' | 'read' | 'resync'
  kind?: string; // for a notification: its type (chat_message, order_status, payment_status, ...)
}

const handlers = new Set<(e: ServerEvent) => void>();

/** Listens to every event; returns the function that stops listening. */
export function onServerEvent(fn: (e: ServerEvent) => void): () => void {
  handlers.add(fn);
  return () => { handlers.delete(fn); };
}

const emit = (e: ServerEvent) => handlers.forEach((fn) => { try { fn(e); } catch { /* one listener's fault must not stop the others */ } });

export interface StreamOptions {
  base: string; // the API address
  getToken: () => string | null;
  refresh: () => Promise<{ token: string }>; // the shared silent refresh
}

const isHidden = (): boolean => document.visibilityState === 'hidden'; // a function: TypeScript would otherwise narrow the property across awaits

const HIDDEN_CLOSE_MS = 60_000;
const BLOCKED_WAIT_MS = 60_000; // 429 (too many streams) or 403 (the account must finish something first): ask again much later

const sleep = (ms: number, signal: { stopped: boolean }) => new Promise<void>((resolve) => {
  const t = window.setTimeout(resolve, ms);
  const poll = window.setInterval(() => { if (signal.stopped) { clearTimeout(t); clearInterval(poll); resolve(); } }, 500);
  window.setTimeout(() => clearInterval(poll), ms + 50);
});

/** Opens the stream and keeps it open (while the tab is visible) until the returned function is called. */
export function startServerEvents(opts: StreamOptions): () => void {
  const state = { stopped: false };
  let ctrl: AbortController | null = null;
  let hiddenTimer: number | undefined;
  let wake: (() => void) | null = null;
  let failures = 0;

  const onVisibility = () => {
    if (isHidden()) {
      hiddenTimer = window.setTimeout(() => ctrl?.abort(), HIDDEN_CLOSE_MS); // an idle background tab does not need a live connection
    } else {
      clearTimeout(hiddenTimer);
      wake?.();
    }
  };
  document.addEventListener('visibilitychange', onVisibility);

  const connect = async (signal: AbortSignal): Promise<'ended' | 'blocked'> => {
    const open = (token: string | null) => fetch(`${opts.base}/api/events`, {
      headers: { Accept: 'text/event-stream', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
      credentials: 'omit',
      signal,
    });
    let res = await open(opts.getToken());
    if (res.status === 401 && (res.headers.get('www-authenticate') ?? '').includes('invalid_token')) {
      res = await open((await opts.refresh()).token);
    }
    if (res.status === 429 || res.status === 403) return 'blocked';
    if (!res.ok || !res.body) throw new Error(`event stream answered ${res.status}`);
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    for (;;) {
      const { value, done } = await reader.read();
      if (done) return 'ended';
      buffer += decoder.decode(value, { stream: true });
      let cut: number;
      while ((cut = buffer.indexOf('\n\n')) >= 0) {
        const block = buffer.slice(0, cut);
        buffer = buffer.slice(cut + 2);
        let name = '';
        let data = '';
        for (const line of block.split('\n')) {
          if (line.startsWith('event:')) name = line.slice(6).trim();
          else if (line.startsWith('data:')) data += line.slice(5).trim();
        }
        if (!name) continue; // a heartbeat comment
        if (name === 'ready') {
          failures = 0;
          setStreamUp(true);
          emit({ type: 'resync' }); // whatever happened while the stream was down is fetched now
          continue;
        }
        try {
          const parsed = JSON.parse(data || '{}') as ServerEvent;
          emit({ type: name, kind: parsed.kind });
        } catch { /* a damaged event is skipped */ }
      }
    }
  };

  void (async () => {
    while (!state.stopped) {
      if (isHidden()) {
        await new Promise<void>((resolve) => { wake = resolve; });
        wake = null;
        continue;
      }
      ctrl = new AbortController();
      let wait = 1000;
      try {
        if ((await connect(ctrl.signal)) === 'blocked') wait = BLOCKED_WAIT_MS;
      } catch {
        failures += 1;
        wait = Math.min(30_000, 1000 * 2 ** Math.min(failures, 5));
      }
      setStreamUp(false);
      if (state.stopped) break;
      if (isHidden()) continue; // closed on purpose: wait for the tab to come back
      await sleep(wait * (0.8 + Math.random() * 0.4), state);
    }
  })();

  return () => {
    state.stopped = true;
    clearTimeout(hiddenTimer);
    document.removeEventListener('visibilitychange', onVisibility);
    ctrl?.abort();
    wake?.();
    setStreamUp(false);
  };
}
