import test from 'node:test';
import assert from 'node:assert/strict';
import { AxiosError } from 'axios';
import { isTransientRefreshFailure, needsRenewal, retryAfterMs, retryTransient, tokenExpiresAt } from '../src/utils/sessionRefresh.ts';

const fail = (status?: number, headers: Record<string, string> = {}) => {
  const e = new AxiosError('x');
  if (status !== undefined) (e as { response?: unknown }).response = { status, headers, data: {}, statusText: '', config: {} };
  return e;
};
const token = (exp: number) => `h.${Buffer.from(JSON.stringify({ exp })).toString('base64url')}.s`;

test('only a real refusal ends the session; a missing answer, a busy or starting server and a limit do not', () => {
  for (const s of [undefined, 408, 425, 429, 500, 502, 503, 504]) assert.equal(isTransientRefreshFailure(fail(s)), true, String(s));
  for (const s of [400, 401, 403, 404]) assert.equal(isTransientRefreshFailure(fail(s)), false, String(s));
  assert.equal(isTransientRefreshFailure(new Error('no session')), false); // the Android app without a stored token
});

test('a temporary failure is tried again after the waits, a final one is not, and it gives up after the last wait', async () => {
  const waits: number[] = [];
  const sleep = async (ms: number) => { waits.push(ms); };
  let calls = 0;
  const result = await retryTransient(async () => { if (++calls < 3) throw fail(503); return 'ok'; }, { sleep });
  assert.equal(result, 'ok');
  assert.deepEqual(waits, [1500, 4000]);

  let finalCalls = 0;
  await assert.rejects(retryTransient(async () => { finalCalls++; throw fail(401); }, { sleep }));
  assert.equal(finalCalls, 1); // a 401 is an answer: no second try

  let tries = 0;
  await assert.rejects(retryTransient(async () => { tries++; throw fail(undefined); }, { sleep }));
  assert.equal(tries, 3); // the first try and two more, then the error goes to the caller
});

test('Retry-After is honoured up to eight seconds', async () => {
  assert.equal(retryAfterMs(fail(429, { 'retry-after': '3' })), 3000);
  assert.equal(retryAfterMs(fail(429, { 'retry-after': '120' })), 8000);
  assert.equal(retryAfterMs(fail(503)), 0);
  const waits: number[] = [];
  let n = 0;
  await retryTransient(async () => { if (++n < 2) throw fail(429, { 'retry-after': '5' }); return 1; }, { sleep: async (ms) => { waits.push(ms); } });
  assert.deepEqual(waits, [5000]); // the longer of the server's wish and the planned wait
});

test('the token is renewed when it is missing or about to stop working', () => {
  const now = 1_700_000_000_000;
  assert.equal(tokenExpiresAt(token(1_700_000_600)), 1_700_000_600_000);
  assert.equal(needsRenewal(null, now), true);
  assert.equal(needsRenewal(token(1_700_000_030), now), true); // 30 s left
  assert.equal(needsRenewal(token(1_700_000_600), now), false);
  assert.equal(needsRenewal('not-a-token', now), false); // unreadable: leave it to the server's answer
  assert.equal(tokenExpiresAt('a.b'), null);
});
