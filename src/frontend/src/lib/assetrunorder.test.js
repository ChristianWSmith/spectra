// assetrunorder unit tests: the run state's order. Snapshots of one CS2 read can
// reach the page out of order (Wails starts a goroutine per event), so an older
// progress snapshot may arrive after the closing one. The gate must keep the
// closing state. Run: node --test src/lib/assetrunorder.test.js
import test from 'node:test';
import assert from 'node:assert/strict';

import { createRunOrder, isOlder } from './assetrunorder.js';

const snap = (run, seq, active, extra = {}) => ({
  run,
  seq,
  active,
  fraction: seq / 10,
  items: [{ id: 'map:de_dust2', state: active ? 'running' : 'done' }],
  ...extra,
});

test('isOlder orders by run first, then by seq', () => {
  assert.equal(isOlder(snap(1, 9, true), snap(2, 1, true)), true, 'an earlier run is older whatever its seq');
  assert.equal(isOlder(snap(2, 1, true), snap(1, 9, true)), false);
  assert.equal(isOlder(snap(2, 3, true), snap(2, 4, true)), true);
  assert.equal(isOlder(snap(2, 4, true), snap(2, 4, true)), false, 'an equal snapshot is not older');
});

test('an older progress snapshot overtaken by the closing one is dropped', () => {
  const order = createRunOrder();
  const closing = snap(7, 12, false);
  const progress = snap(7, 11, true);
  assert.equal(order.accept(closing), closing);
  assert.equal(order.accept(progress), null, 'the older active snapshot must not reopen the run');
  assert.equal(order.newest().active, false, 'the closing state is still the newest');
});

test('an older snapshot of a previous run is dropped after a new run started', () => {
  const order = createRunOrder();
  order.accept(snap(3, 5, false));
  assert.equal(order.accept(snap(2, 40, true)), null);
  const first = snap(4, 1, true);
  assert.equal(order.accept(first), first, 'a later run is accepted from its first snapshot');
});

test('equal snapshots are accepted, so a repeated delivery is harmless', () => {
  const order = createRunOrder();
  const s = snap(5, 2, true);
  assert.equal(order.accept(s), s);
  assert.equal(order.accept(s), s);
});

test('a run that ended without its closing event is closed by settle, and its late progress stays dropped', () => {
  const order = createRunOrder();
  order.accept(snap(9, 3, true, { items: [{ id: 'map:a', state: 'running' }, { id: 'map:b', state: 'queued' }] }));
  const closed = order.closeNewest();
  assert.equal(closed.active, false, 'the run reads closed');
  assert.deepEqual(
    closed.items.map((it) => it.state),
    ['running', 'skipped'],
    'queued rows that never started read skipped',
  );
  assert.equal(order.accept(snap(9, 4, true)), null, 'a late progress snapshot of the closed run is dropped');
  const closing = snap(9, 5, false);
  assert.equal(order.accept(closing), closing, "the run's own closing snapshot still lands");
});

test('settle with no active run changes nothing', () => {
  const order = createRunOrder();
  assert.equal(order.closeNewest(), null);
  order.accept(snap(1, 2, false));
  assert.equal(order.closeNewest(), null, 'an already closed run is not closed again');
});

test('null snapshots are ignored', () => {
  const order = createRunOrder();
  assert.equal(order.accept(null), null);
  assert.equal(order.newest(), null);
});
