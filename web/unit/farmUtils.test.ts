import test from 'node:test';
import assert from 'node:assert/strict';
import { CHECK_LABEL, STATUS_LABEL, farmActions, flaggedCount, parseCrops, statusTone, textProblem, visitProblem } from '../../packages/shared/src/utils/farmUtils.ts';

test('crops are split on commas, trimmed, deduplicated in any case and capitalised', () => {
  assert.deepEqual(parseCrops(' rice, Corn ,RICE,, banana '), ['Rice', 'Corn', 'Banana']);
  assert.deepEqual(parseCrops(''), []);
  assert.deepEqual(parseCrops(' , , '), []);
});

test('the name and crop rules match the server', () => {
  assert.match(textProblem('  ', ''), /name/);
  assert.match(textProblem('x'.repeat(81), ''), /80/);
  assert.equal(textProblem('x'.repeat(80), 'rice'), '');
  assert.match(textProblem('a', 'a,b,c,d,e,f'), /at most 5/);
  assert.equal(textProblem('a', 'a,b,c,d,e'), '');
  assert.match(textProblem('a', 'c'.repeat(41)), /40/);
  assert.equal(textProblem('a', 'rice,Rice,RICE,x,y,z,w'), '', 'repeats count once, so this is 5 crops');
});

test('what a farmer may do follows the status', () => {
  assert.deepEqual(farmActions({ status: 'draft' }), { edit: true, send: true, remove: true, locked: false });
  assert.deepEqual(farmActions({ status: 'rejected' }), { edit: true, send: true, remove: true, locked: false });
  assert.deepEqual(farmActions({ status: 'verified' }), { edit: true, send: false, remove: false, locked: false });
  assert.deepEqual(farmActions({ status: 'submitted' }), { edit: false, send: false, remove: false, locked: true });
});

test('every status has a label and a tone, every check a label', () => {
  for (const s of ['draft', 'submitted', 'verified', 'rejected'] as const) {
    assert.ok(STATUS_LABEL[s]);
    assert.ok(statusTone(s));
  }
  assert.equal(STATUS_LABEL.submitted, 'Sent for checking');
  assert.equal(Object.keys(CHECK_LABEL).length, 5);
});

test('flagged checks are counted', () => {
  const c = (result: 'ok' | 'flag' | 'unavailable') => ({ key: 'overlap', result, message: '' }) as never;
  assert.equal(flaggedCount([c('ok'), c('flag'), c('flag'), c('unavailable')]), 2);
});

test('a visit day cannot be in the future or nonsense', () => {
  const now = new Date('2026-12-15T10:00:00');
  assert.equal(visitProblem('', now), '');
  assert.equal(visitProblem('2026-12-15', now), '');
  assert.equal(visitProblem('2026-12-16', now), '');
  assert.match(visitProblem('2026-12-20', now), /future/);
  assert.match(visitProblem('1999-01-01', now), /real/);
  assert.match(visitProblem('abc', now), /real/);
});
