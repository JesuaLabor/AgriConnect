// Timers for the places that still poll the server (the bell, chat, orders). Three rules keep many open tabs from hitting the API in
// lockstep or while it is struggling (SCALING_PLAN.md 1.5): the delay has random jitter, nothing runs while the tab is hidden, and every
// failed call (no answer, 429, 5xx) doubles the delay up to 8 times until a call succeeds again. The event stream (utils/serverEvents.ts) makes these polls a slow safety net while it is up.

let slowdown = 1;
let streamUp = false;

/** Told by the event stream: while it is open a poll is only a safety net, so it waits much longer. */
export function setStreamUp(up: boolean): void {
  streamUp = up;
}

/** Told by the API client after every call: ok = the server answered normally. */
export function noteApiResult(ok: boolean): void {
  slowdown = ok ? 1 : Math.min(slowdown * 2, 8);
}

/** The delay to wait: `ms` stretched by the current slowdown (and 8 times while the event stream is up), with 20 % jitter either way. */
export function pollDelay(ms: number): number {
  return ms * slowdown * (streamUp ? 8 : 1) * (0.8 + Math.random() * 0.4);
}

/**
 * Calls `fn` about every `ms` while the page is visible and returns a function that stops it. With `refreshOnShow` it also calls `fn`
 * once when the tab becomes visible again (leave it off where the caller already refreshes on focus).
 */
export function pollWhileVisible(fn: () => void, ms: number, refreshOnShow = false): () => void {
  let timer: number | undefined;
  let stopped = false;
  const schedule = () => {
    if (!stopped) timer = window.setTimeout(tick, pollDelay(ms));
  };
  const tick = () => {
    if (stopped) return;
    if (document.visibilityState === 'visible') fn();
    schedule();
  };
  const onShow = () => {
    if (!stopped && document.visibilityState === 'visible') fn();
  };
  if (refreshOnShow) document.addEventListener('visibilitychange', onShow);
  schedule();
  return () => {
    stopped = true;
    if (timer !== undefined) window.clearTimeout(timer);
    if (refreshOnShow) document.removeEventListener('visibilitychange', onShow);
  };
}
