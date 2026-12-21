import test from 'node:test';
import assert from 'node:assert/strict';
import { activeTab, moreFor, tabsFor } from '../src/utils/tabs.ts';

test('each role gets at most five tabs, and only buyers get crop orders and the market', () => {
  for (const r of ['farmer', 'buyer', 'supplier', 'lgu_staff', 'tenant_admin', 'super_admin']) assert.ok(tabsFor(r).length <= 5, r);
  assert.deepEqual(tabsFor('farmer').map((t) => t.label), ['Home', 'Market', 'Orders', 'Chat', 'More']);
  assert.equal(tabsFor('supplier').find((t) => t.label === 'Orders')?.path, '/supply/orders');
  assert.ok(!tabsFor('lgu_staff').some((t) => t.path === '/marketplace' || t.path === '/more'));
});

test('farmer-only screens appear only for farmers; suppliers are not offered buying', () => {
  const farmer = moreFor('farmer').map((i) => i.path);
  for (const p of ['/programs', '/farms', '/financial']) assert.ok(farmer.includes(p));
  for (const r of ['buyer', 'supplier']) for (const p of ['/programs', '/farms', '/financial']) assert.ok(!moreFor(r).some((i) => i.path === p), `${r} ${p}`);
  assert.ok(!moreFor('supplier').some((i) => i.path === '/supply/orders'));
});

test('the current tab follows sub-screens', () => {
  assert.equal(activeTab('/community', 'farmer'), '/more');
  assert.equal(activeTab('/people/abc', 'farmer'), '/more');
  assert.equal(activeTab('/orders/produce/1', 'farmer'), '/produce/orders');
  assert.equal(activeTab('/orders/supply/1', 'farmer'), '/more');
  assert.equal(activeTab('/supply/orders', 'farmer'), '/more');
  assert.equal(activeTab('/supply/orders', 'supplier'), '/supply/orders');
  assert.equal(activeTab('/store/9', 'supplier'), '/more');
  assert.equal(activeTab('/supply/manage', 'supplier'), '/supply/manage');
  assert.equal(activeTab('/supply', 'supplier'), '/more');
  assert.equal(activeTab('/market/5', 'buyer'), '/marketplace');
  assert.equal(activeTab('/community', 'lgu_staff'), '/community');
  assert.equal(activeTab('/farms/new', 'farmer'), '/more');
});
