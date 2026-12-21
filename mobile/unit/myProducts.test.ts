import test from 'node:test';
import assert from 'node:assert/strict';
import { productProblem, stockSummary } from '../src/utils/myProducts.ts';

const ok = { name: 'Urea', category: 'fertilizer', price: '950', unit: 'bag', stock: '12', description: '' };

test('the product form refuses what the server refuses, and says why', () => {
  assert.equal(productProblem(ok), '');
  assert.equal(productProblem({ ...ok, stock: '0' }), '');
  assert.match(productProblem({ ...ok, name: '  ' }), /name/);
  for (const price of ['', '0', '-5', 'abc']) assert.match(productProblem({ ...ok, price }), /price/, price);
  assert.match(productProblem({ ...ok, unit: '' }), /unit/);
  for (const stock of ['', '-1', '2.5', 'x']) assert.match(productProblem({ ...ok, stock }), /stock/, stock);
});

test('the summary counts paused and low-stock products; a paused product is not counted as low', () => {
  assert.deepEqual(stockSummary([{ stockQuantity: 3 }, { stockQuantity: 50 }, { stockQuantity: 1, paused: true }]), { total: 3, live: 2, paused: 1, low: 1 });
});
