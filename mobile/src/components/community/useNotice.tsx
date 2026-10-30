import { useCallback, useEffect, useState } from 'react';

/** A short message shown at the top of a screen (role="status"), gone after a few seconds. */
export const useNotice = () => {
  const [message, setMessage] = useState('');
  useEffect(() => {
    if (!message) return;
    const t = setTimeout(() => setMessage(''), 4000);
    return () => clearTimeout(t);
  }, [message]);
  const show = useCallback((m: string) => setMessage(m), []);
  const node = message ? <div className="notice-bar" role="status">{message}</div> : null;
  return { show, node };
};
