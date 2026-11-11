import { useEffect, useRef } from 'react';
import { pollWhileVisible } from './polling';

/** Runs `fn` about every `ms` while the page is visible (and once when it becomes visible again); see utils/polling.ts for jitter and backoff. */
export function usePolling(fn: () => void, ms: number): void {
  const latest = useRef(fn);
  latest.current = fn;
  useEffect(() => pollWhileVisible(() => latest.current(), ms, true), [ms]);
}
