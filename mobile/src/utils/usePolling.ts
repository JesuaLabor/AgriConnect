import { useEffect, useRef } from 'react';

/** Runs `fn` every `ms` while the page is visible (and once when it becomes visible again). */
export function usePolling(fn: () => void, ms: number): void {
  const latest = useRef(fn);
  latest.current = fn;
  useEffect(() => {
    let timer: ReturnType<typeof setInterval> | undefined;
    const start = () => { stop(); timer = setInterval(() => latest.current(), ms); };
    const stop = () => { if (timer) clearInterval(timer); timer = undefined; };
    const onVisible = () => { if (document.hidden) stop(); else { latest.current(); start(); } };
    if (!document.hidden) start();
    document.addEventListener('visibilitychange', onVisible);
    return () => { stop(); document.removeEventListener('visibilitychange', onVisible); };
  }, [ms]);
}
