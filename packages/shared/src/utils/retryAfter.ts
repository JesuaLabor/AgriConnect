/** "about 1 minute", "about 2 hours" from a Retry-After value in seconds; '' when it is not a usable number. */
export const retryAfterText = (seconds: number): string => {
  if (!Number.isFinite(seconds) || seconds <= 0) return '';
  if (seconds < 60) return 'less than a minute';
  const minutes = Math.ceil(seconds / 60);
  if (minutes < 60) return `about ${minutes} minute${minutes === 1 ? '' : 's'}`;
  const hours = Math.round(seconds / 3600);
  return `about ${hours} hour${hours === 1 ? '' : 's'}`;
};

/** The server's reason for a refused request; on 429 with a Retry-After header, "Try again in about X." is added. */
export const withRetryHint = (reason: string, status?: number, retryAfter?: unknown): string => {
  if (status !== 429 || reason === '') return reason;
  const wait = retryAfterText(Number(retryAfter));
  const sentence = /[.!?]$/.test(reason) ? reason : `${reason}.`;
  return wait ? `${sentence} Try again in ${wait}.` : reason;
};
