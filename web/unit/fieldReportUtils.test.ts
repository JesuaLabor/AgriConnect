import test from 'node:test';
import assert from 'node:assert/strict';
import { chartPoints, dayText, reportCsv, sharesText } from '../src/components/field/reportUtils.ts';

const base = { areaHa: 1.2, from: '2026-01-01', to: '2026-12-31', pixelMeters: 20, scenesFound: 3, scenesRead: 3, scenesUsed: 2, scenesCloudy: 1, scenesFailed: 0, reviewed: false, note: '', disclaimer: 'A pilot, "estimate"' };
const obs = [{ date: '2026-01-01', cloud: 0, clearPct: 100, ndvi: 0.2, waterPct: 0, barePct: 60, pixels: 9 }, { date: '2026-12-31', cloud: 0, clearPct: 90, ndvi: 0.8, waterPct: 0, barePct: 0, pixels: 9 }];

test('a day is shown without the time zone moving it', () => {
  const t = dayText('2026-03-12'); // the exact order of the words depends on the locale data
  assert.ok(t.includes('Mar') && t.includes('12') && t.includes('2026'), t);
  assert.equal(dayText('2026-12-31').includes('31'), true); // late in the day UTC must not roll to the next day
  assert.equal(dayText('nonsense'), 'nonsense');
});

test('the CSV has a byte-order mark, quotes cells and never starts a cell with a formula character', () => {
  const csv = reportCsv({ ...base, observations: obs, analysis: { outline: { status: 'ok', pixels: 16 }, crop: { crop: 'rice', name: 'Rice', confidence: 'medium', reasons: [] }, health: { status: 'good', basis: '=SUM(A1)' }, watch: { status: 'none', message: '-1+1' }, rotation: { note: '' } } });
  assert.ok(csv.startsWith('﻿'));
  assert.ok(csv.includes("'=SUM(A1)") && csv.includes("'-1+1"));
  assert.ok(csv.includes('"A pilot, ""estimate"""'));
  assert.ok(csv.includes('2026-01-01,0.2,100,0,60'));
});

test('a report with no analysis still exports', () => {
  assert.ok(reportCsv({ ...base, observations: [], analysis: null }).includes('not read'));
});

test('chart points sit inside the box and run left to right with the dates', () => {
  const [a, b] = chartPoints({ ...base, observations: obs, analysis: null }, 600, 200);
  assert.ok(a.x < b.x && a.y > b.y);
  assert.ok(a.x >= 28 && b.x <= 572 && a.y <= 172 && b.y >= 28);
});

test('shares text lists the crops by pixel share, largest first, and is empty for a whole-field reading', () => {
  const a = { outline: { status: 'ok', pixels: 16 }, pixels: { verdict: 'field', cells: 100, readable: 90, shares: { corn: 0.3, rice: 0.7 } }, crop: { crop: 'rice', name: 'Rice', confidence: 'medium', reasons: [] }, health: { status: 'good', basis: '' }, watch: { status: 'none', message: '' }, rotation: { note: '' } } as unknown as Parameters<typeof sharesText>[0];
  assert.equal(sharesText(a), 'Rice 70%, Corn-like 30%');
  assert.equal(sharesText({ ...a!, pixels: undefined }), '');
  assert.equal(sharesText(null), '');
});
