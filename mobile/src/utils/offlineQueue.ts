/** What a failed save means: no answer at all (offline, timeout) may be queued and retried; any answer from the server is a decision. */
export const isNoAnswer = (err: unknown): boolean => {
  const e = err as { response?: { status?: number }; code?: string };
  return !e?.response || e.response.status === 408;
};

/** For an item already queued: a refusal (4xx other than sign-in problems 401/403, timeouts and rate limits) will never succeed, so it is dropped. 5xx, 408, 425, 429 and no answer stay queued. */
export const isRefusal = (err: unknown): boolean => {
  const s = (err as { response?: { status?: number } })?.response?.status;
  return !!s && s >= 400 && s < 500 && ![401, 403, 408, 425, 429].includes(s);
};

export const refusalText = (err: unknown): string => (err as { response?: { data?: { error?: string } } })?.response?.data?.error || 'the server refused it';
