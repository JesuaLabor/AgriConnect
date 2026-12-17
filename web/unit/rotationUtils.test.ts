import test from 'node:test';
import assert from 'node:assert/strict';
import { GOALS, MAX_GOALS, levelRows, levelWord, monthName, monthOf, monthsLabel, rankLabel, stripCells, toggleGoal, whenLabel, yearOfIndex } from '../src/components/rotation/rotationUtils.ts';

const step = (startIdx: number, months: number, plantMonth: number, harvestMonth: number) => ({ crop: 'c', name: 'C', startIdx, months, plantMonth, harvestMonth });

test('goals: toggling adds, removes, and never goes past three', () => {
  assert.deepEqual(toggleGoal([], 'save_water'), ['save_water']);
  assert.deepEqual(toggleGoal(['save_water', 'earn_more'], 'save_water'), ['earn_more']);
  const three = toggleGoal(toggleGoal(toggleGoal([], 'save_water'), 'earn_more'), 'build_soil');
  assert.equal(three.length, MAX_GOALS);
  assert.deepEqual(toggleGoal(three, 'save_labor'), three, 'a fourth goal is ignored');
  assert.deepEqual(toggleGoal(three, 'earn_more'), ['save_water', 'build_soil'], 'a chosen goal can still be removed when three are chosen');
});

test('goals: the order you tap is the order of importance', () => {
  const g = toggleGoal(toggleGoal([], 'earn_more'), 'save_water');
  assert.equal(rankLabel(g, 'earn_more'), '1st');
  assert.equal(rankLabel(g, 'save_water'), '2nd');
  assert.equal(rankLabel(g, 'build_soil'), '');
  assert.equal(rankLabel(['a', 'b', 'c'] as never, 'c' as never), '3rd');
});

test('the five goals match the server goal keys', () => {
  assert.deepEqual(GOALS.map((g) => g.key).sort(), ['build_soil', 'earn_more', 'lower_risk', 'save_labor', 'save_water']);
});

test('month names wrap and the month of a date is 1 to 12', () => {
  assert.equal(monthName(1), 'January');
  assert.equal(monthName(12), 'December');
  assert.equal(monthName(13), 'January');
  assert.equal(monthName(0), 'December');
  assert.equal(monthOf(new Date(2026, 0, 31)), 1);
  assert.equal(monthOf(new Date(2026, 11, 1)), 12);
});

test('level words are plain words and a bad level has none', () => {
  assert.deepEqual([1, 2, 3].map(levelWord), ['Low', 'Medium', 'High']);
  assert.equal(levelWord(0), '');
  assert.equal(levelWord(4), '');
});

test('level rows: low is the good end for water, work and risk; high for soil and income', () => {
  const rows = levelRows({ waterUse: 1, soilHealth: 3, climateRisk: 3, labor: 2, income: 1 });
  const by = Object.fromEntries(rows.map((r) => [r.key, r]));
  assert.equal(by.waterUse.favourable, true);
  assert.equal(by.soilHealth.favourable, true);
  assert.equal(by.climateRisk.favourable, false, 'high risk is not favourable');
  assert.equal(by.labor.favourable, false);
  assert.equal(by.income.favourable, false, 'low income is not favourable');
  assert.equal(rows.length, 5);
  assert.equal(by.waterUse.word, 'Low');
});

test('the strip marks the months each crop is in the ground and leaves the rest resting', () => {
  const cells = stripCells([step(1, 4, 7, 10), step(6, 3, 12, 2)]);
  assert.deepEqual(cells, [-1, 0, 0, 0, 0, -1, 1, 1, 1, -1, -1, -1]);
  assert.equal(cells.length, 12);
  assert.deepEqual(stripCells([]), Array(12).fill(-1));
  assert.equal(stripCells([step(10, 5, 1, 1)]).filter((c) => c === 0).length, 2, 'a step running past month 12 is cut, not wrapped');
});

test('a plan that starts late in the year runs into the next one', () => {
  assert.equal(yearOfIndex(2026, 11, 0), 2026);
  assert.equal(yearOfIndex(2026, 11, 1), 2026);
  assert.equal(yearOfIndex(2026, 11, 2), 2027);
  assert.equal(yearOfIndex(2026, 1, 11), 2026);
  assert.equal(yearOfIndex(2026, 12, 1), 2027);
  assert.equal(whenLabel(step(1, 4, 12, 3), 2026, 11), 'Plant December 2026, harvest March 2027');
  assert.equal(whenLabel(step(0, 3, 6, 8), 2026, 6), 'Plant June 2026, harvest August 2026');
});

test('month counts are singular for one', () => {
  assert.equal(monthsLabel(1), '1 month');
  assert.equal(monthsLabel(4), '4 months');
});
