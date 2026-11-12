import test from 'node:test';
import assert from 'node:assert/strict';
import { addDays, addYears, comingUp, dayKey, daysBetween, gridRange, groupByDay, monthGrid, relativeLabel, shiftMonth, statusOf, parseKey, longDay } from '../src/components/calendar/calendarUtils.ts';

const TODAY = { y: 2026, m: 10, d: 12 }; // Thursday 12 Nov 2026
const act = (date: string, done = false, title = 't') => ({ id: title + date, farmerId: 'f', kind: 'other', title, date: `${date}T00:00:00Z`, done, createdAt: '', updatedAt: '' }) as never;

test('a month grid is whole weeks, Sunday first, with every day of the month once', () => {
  for (let y = 2024; y <= 2028; y++) {
    for (let m = 0; m < 12; m++) {
      const grid = monthGrid(y, m);
      const days = new Date(y, m + 1, 0).getDate();
      assert.ok(grid.length >= 4 && grid.length <= 6, `${y}-${m} has ${grid.length} weeks`);
      for (const week of grid) assert.equal(week.length, 7);
      assert.equal(new Date(grid[0][0].y, grid[0][0].m, grid[0][0].d).getDay(), 0, 'starts on a Sunday');
      const inMonth = grid.flat().filter((c) => c.inMonth);
      assert.equal(inMonth.length, days);
      assert.deepEqual(inMonth.map((c) => c.d), Array.from({ length: days }, (_, i) => i + 1));
      const keys = grid.flat().map((c) => c.key);
      assert.equal(new Set(keys).size, keys.length, 'no day twice');
    }
  }
});

test('known months: February 2026 fits 4 weeks, August 2026 needs 6, leap February 2028 has 29 days', () => {
  assert.equal(monthGrid(2026, 1).length, 4); // 1 Feb 2026 is a Sunday, 28 days
  assert.equal(monthGrid(2026, 7).length, 6); // 1 Aug 2026 is a Saturday, 31 days
  assert.equal(monthGrid(2026, 10).length, 5);
  assert.equal(monthGrid(2028, 1).flat().filter((c) => c.inMonth).length, 29);
  assert.deepEqual(gridRange(2026, 10), { startDate: '2026-11-01', endDate: '2026-12-05' });
  assert.deepEqual(gridRange(2026, 7), { startDate: '2026-07-26', endDate: '2026-09-05' });
});

test('days are counted in whole days, across month ends, leap days and daylight saving', () => {
  assert.equal(daysBetween({ y: 2026, m: 10, d: 12 }, { y: 2026, m: 10, d: 15 }), 3);
  assert.equal(daysBetween({ y: 2026, m: 0, d: 31 }, { y: 2026, m: 1, d: 1 }), 1);
  assert.equal(daysBetween({ y: 2028, m: 1, d: 28 }, { y: 2028, m: 2, d: 1 }), 2); // 29 February exists in 2028
  assert.equal(daysBetween({ y: 2026, m: 2, d: 7 }, { y: 2026, m: 2, d: 9 }), 2); // a US daylight saving change
  assert.equal(daysBetween({ y: 2026, m: 11, d: 31 }, { y: 2027, m: 0, d: 1 }), 1);
  assert.deepEqual(parseKey(dayKey({ y: 2026, m: 4, d: 9 })), { y: 2026, m: 4, d: 9 });
  assert.equal(longDay({ y: 2026, m: 10, d: 12 }), 'Thursday, November 12');
});

test('status and labels come from the date and the done flag, never invented', () => {
  assert.equal(statusOf(act('2026-11-12'), TODAY), 'today');
  assert.equal(statusOf(act('2026-11-13'), TODAY), 'upcoming');
  assert.equal(statusOf(act('2026-11-11'), TODAY), 'overdue');
  assert.equal(statusOf(act('2026-11-11', true), TODAY), 'done');
  assert.equal(relativeLabel(act('2026-11-12'), TODAY), 'Today');
  assert.equal(relativeLabel(act('2026-11-13'), TODAY), 'Tomorrow');
  assert.equal(relativeLabel(act('2026-11-15'), TODAY), 'In 3 days');
  assert.equal(relativeLabel(act('2026-11-10'), TODAY), '2 days overdue');
  assert.equal(relativeLabel(act('2026-11-11'), TODAY), 'Yesterday, overdue');
  assert.equal(relativeLabel(act('2027-03-02'), TODAY), 'Mar 2, 2027');
  assert.equal(relativeLabel(act('2026-11-10', true), TODAY), 'Nov 10, 2026'); // a finished one is not "overdue"
});

test('grouping by day and the coming-up list', () => {
  const list = [act('2026-11-20', false, 'b'), act('2026-11-13', false, 'a'), act('2026-11-20', false, 'c'), act('2026-11-01', true, 'old')];
  const groups = groupByDay(list);
  assert.deepEqual(groups.map((g) => [g.key, g.items.map((i) => i.title)]), [['2026-11-01', ['old']], ['2026-11-13', ['a']], ['2026-11-20', ['b', 'c']]]);
  assert.deepEqual(comingUp(list, TODAY, 2).map((a) => a.title), ['a', 'b']);
  assert.deepEqual(comingUp([act('2026-11-12', true, 'x'), act('2026-11-12', false, 'today')], TODAY, 3).map((a) => a.title), ['today']);
});

test('moving between months wraps the year', () => {
  assert.deepEqual(shiftMonth(2026, 11, 1), { y: 2027, m: 0 });
  assert.deepEqual(shiftMonth(2026, 0, -1), { y: 2025, m: 11 });
  assert.deepEqual(shiftMonth(2026, 5, -17), { y: 2025, m: 0 });
});

test('adding years and days handles 29 February and month ends like the server', () => {
  assert.deepEqual(addYears({ y: 2028, m: 1, d: 29 }, -2), { y: 2026, m: 2, d: 1 }); // no 29 February in 2026
  assert.deepEqual(addYears({ y: 2026, m: 10, d: 12 }, 3), { y: 2029, m: 10, d: 12 });
  assert.deepEqual(addDays({ y: 2026, m: 11, d: 31 }, 1), { y: 2027, m: 0, d: 1 });
  assert.deepEqual(addDays({ y: 2026, m: 2, d: 1 }, -1), { y: 2026, m: 1, d: 28 });
  assert.deepEqual(addDays({ y: 2028, m: 2, d: 1 }, -1), { y: 2028, m: 1, d: 29 });
});
