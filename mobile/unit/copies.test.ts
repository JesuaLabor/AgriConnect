import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

// mobile/ cannot import packages/shared, so some files are copies (first line names the source). They must not drift.
const body = (url: string, skip = 0) => readFileSync(new URL(url, import.meta.url), 'utf8').split('\n').slice(skip).join('\n');
for (const [mine, shared] of [
  ['../src/utils/fieldGeometry.ts', '../../packages/shared/src/utils/fieldGeometry.ts'],
  ['../src/utils/farmUtils.ts', '../../packages/shared/src/utils/farmUtils.ts'],
  ['../src/types/farm.ts', '../../packages/shared/src/types/farm.ts'],
  ['../src/types/program.ts', '../../packages/shared/src/types/program.ts'],
  ['../src/components/farms/mapConfig.ts', '../../web/src/components/field/mapConfig.ts'],
] as const) {
  test(`${mine} equals its source`, () => assert.equal(body(mine, 1), body(shared)));
}
