import test from 'node:test';
import assert from 'node:assert/strict';
import { amountProblem, dayLabel, entryDay, percentChange, periodRanges, pesos, topExpenseCategory, categoryLabel } from '../src/components/finance/financeUtils.ts';

const NOW = new Date(2026, 10, 12, 15, 0, 0); // 12 Nov 2026, local

test('pesos always shows two decimals and a minus sign for a loss', () => {
  assert.equal(pesos(0), '₱0.00');
  assert.equal(pesos(8750.5), '₱8,750.50');
  assert.equal(pesos(-4750), '-₱4,750.00');
  assert.equal(pesos(0.1 + 0.2), '₱0.30');
  assert.equal(pesos(NaN), '₱0.00');
});

test('period ranges follow the calendar, including January and leap years', () => {
  assert.deepEqual(periodRanges('month', NOW).current, { startDate: '2026-11-01', endDate: '2026-11-30' });
  assert.deepEqual(periodRanges('month', NOW).previous, { startDate: '2026-10-01', endDate: '2026-10-12' }); // the same days, not all of October
  assert.deepEqual(periodRanges('last-month', NOW).current, { startDate: '2026-10-01', endDate: '2026-10-31' });
  assert.deepEqual(periodRanges('year', NOW).current, { startDate: '2026-01-01', endDate: '2026-12-31' });
  assert.deepEqual(periodRanges('all', NOW), { current: {}, previous: null, previousName: '' });
  const jan = new Date(2027, 0, 15);
  assert.deepEqual(periodRanges('month', jan).previous, { startDate: '2026-12-01', endDate: '2026-12-15' });
  assert.deepEqual(periodRanges('year', NOW).previous, { startDate: '2025-01-01', endDate: '2025-11-12' });
  assert.deepEqual(periodRanges('month', new Date(2028, 2, 31)).previous, { startDate: '2028-02-01', endDate: '2028-02-29' }); // 31 March against a 29-day February
  assert.deepEqual(periodRanges('last-month', jan).current, { startDate: '2026-12-01', endDate: '2026-12-31' });
  assert.deepEqual(periodRanges('month', new Date(2027, 2, 31)).previous, { startDate: '2027-02-01', endDate: '2027-02-28' });
});

test('a record date is read as the day the farmer chose, in any time zone', () => {
  assert.deepEqual(entryDay('2026-11-12T00:00:00Z'), { y: 2026, m: 10, d: 12 });
  assert.equal(dayLabel('2026-11-12T00:00:00Z', NOW), 'Today');
  assert.equal(dayLabel('2026-11-11T00:00:00Z', NOW), 'Yesterday');
  assert.match(dayLabel('2026-08-29T00:00:00Z', NOW), /Aug 29, 2026/);
});

test('percent change only compares with something real', () => {
  assert.equal(percentChange(150, 100), 50);
  assert.equal(percentChange(50, 100), -50);
  assert.equal(percentChange(10, 0), null);
  assert.equal(percentChange(0, 0), null);
});

test('the amount typed is checked before it is sent', () => {
  assert.equal(amountProblem('8,750.50'), '');
  assert.equal(amountProblem('2500'), '');
  assert.equal(amountProblem('2,500'), '');
  assert.equal(amountProblem('1,234,567.89'), '');
  assert.match(amountProblem('2,50'), /commas only for thousands/); // not 250
  assert.match(amountProblem('1,00'), /commas only for thousands/);
  assert.match(amountProblem('12,34,567'), /commas only for thousands/);
  assert.match(amountProblem(''), /Enter the amount/);
  assert.match(amountProblem('0'), /more than zero/);
  assert.match(amountProblem('12.345'), /2 decimals/);
  assert.match(amountProblem('-5'), /numbers only/i);
  assert.match(amountProblem('1e5'), /numbers only/i);
  assert.match(amountProblem('100000001'), /too large/);
});

test('the top spending category and unknown categories', () => {
  const e = (type: string, category: string, amount: number) => ({ type, category, amount }) as never;
  assert.deepEqual(topExpenseCategory([e('expense', 'seeds', 100), e('expense', 'labor', 300), e('income', 'produce_sale', 9999)]), { label: 'Labor', amount: 300 });
  assert.equal(topExpenseCategory([e('income', 'produce_sale', 5)]), null);
  assert.equal(categoryLabel('Harvest Sale'), 'Other');
});
