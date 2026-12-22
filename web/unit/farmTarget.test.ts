import test from 'node:test';
import assert from 'node:assert/strict';
import { daysWaiting, medianVsTarget, oldestFirst, pastTargetLabel, targetProblem } from '../src/utils/farmTarget.ts';
import { howToSeen, markHowToSeen } from '../src/components/farms/howTo.ts';

const NOW = Date.parse('2026-12-22T12:00:00Z');

test('days waiting counts whole days and tolerates missing dates', () => {
  assert.equal(daysWaiting('2026-12-15T12:00:00Z', NOW), 7);
  assert.equal(daysWaiting('2026-12-22T01:00:00Z', NOW), 0);
  assert.equal(daysWaiting(undefined, NOW), null);
  assert.equal(daysWaiting('nope', NOW), null);
  assert.equal(daysWaiting('2027-01-01T00:00:00Z', NOW), 0);
});

test('the marker shows only past the target', () => {
  assert.equal(pastTargetLabel(7, 5), 'Waiting 7 days, target 5');
  assert.equal(pastTargetLabel(6, 5), 'Waiting 6 days, target 5');
  assert.equal(pastTargetLabel(5, 5), null);
  assert.equal(pastTargetLabel(null, 5), null);
  assert.equal(pastTargetLabel(9, undefined), null);
});

test('oldest first, undated last, input untouched', () => {
  const f = (id: string, submittedAt?: string) => ({ id, submittedAt }) as never;
  const input = [f('b', '2026-12-10T00:00:00Z'), f('x'), f('a', '2026-12-01T00:00:00Z')];
  assert.deepEqual(oldestFirst(input).map((x: { id: string }) => x.id), ['a', 'b', 'x']);
  assert.equal((input[0] as { id: string }).id, 'b');
});

test('median against the target and the target rule', () => {
  assert.equal(medianVsTarget(48, 5), 'within the 5-day target');
  assert.equal(medianVsTarget(130, 5), 'over the 5-day target');
  assert.equal(medianVsTarget(null, 5), null);
  assert.equal(targetProblem('5'), '');
  for (const bad of ['', '0', '31', '2.5', 'x']) assert.notEqual(targetProblem(bad), '', bad);
});

test('the walkthrough is remembered, and a broken store does not throw', () => {
  const m = new Map<string, string>();
  const store = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
  assert.equal(howToSeen(store), false);
  markHowToSeen(store);
  assert.equal(howToSeen(store), true);
  const broken = { getItem: () => { throw new Error('blocked'); }, setItem: () => { throw new Error('blocked'); } };
  assert.equal(howToSeen(broken), false);
  assert.doesNotThrow(() => markHowToSeen(broken));
});
