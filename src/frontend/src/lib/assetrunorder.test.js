// assetrunorder unit tests: the run state's order. Snapshots of one CS2 read can
// reach the page out of order (Wails starts a goroutine per event), so an older
// progress snapshot may arrive after the closing one. The gate must keep the
// closing state. Run: node --test src/lib/assetrunorder.test.js
import test from 'node:test';
import assert from 'node:assert/strict';

import { createRunOrder, createRunPoller, isOlder, runOpensCS2Screen } from './assetrunorder.js';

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

// createRunPoller: the page's poll of the run state. The timers are injected, so each test fires
// the scheduled tick itself (the fake timer): no real waiting.
function fakeTimers() {
  let nextId = 1;
  const pending = new Map();
  return {
    schedule(fn, ms) {
      const id = nextId++;
      pending.set(id, { fn, ms });
      return id;
    },
    cancel(id) {
      pending.delete(id);
    },
    count() {
      return pending.size;
    },
    fireOne() {
      const [id, { fn }] = pending.entries().next().value;
      pending.delete(id);
      return fn();
    },
  };
}
const flush = () => new Promise((r) => setImmediate(r));

test('the poll reads at once when started, then one read per scheduled tick, at the interval', async () => {
  const timers = fakeTimers();
  const reads = [];
  const answers = [];
  const poll = createRunPoller({
    read: async () => {
      reads.push(1);
      return reads.length;
    },
    onAnswer: (v) => answers.push(v),
    schedule: timers.schedule,
    cancel: timers.cancel,
    interval: 500,
  });
  poll.start();
  await flush();
  assert.equal(reads.length, 1, 'the first read starts with the poll');
  assert.deepEqual(answers, [1]);
  assert.equal(timers.count(), 1, 'the next read is scheduled after the answer');
  await timers.fireOne();
  assert.equal(reads.length, 2);
  poll.stop();
});

test('one request at a time: a start while a read is in flight starts nothing new', async () => {
  const timers = fakeTimers();
  let resolveRead;
  let reads = 0;
  const poll = createRunPoller({
    read: () => {
      reads += 1;
      return new Promise((r) => {
        resolveRead = r;
      });
    },
    onAnswer: () => {},
    schedule: timers.schedule,
    cancel: timers.cancel,
  });
  poll.start();
  poll.stop();
  poll.start();
  await flush();
  assert.equal(reads, 1, 'a second read is not sent while the first is in flight');
  resolveRead('x');
  await flush();
  assert.equal(timers.count(), 1, 'the answer schedules exactly one next read');
  poll.stop();
});

test('stop cancels the scheduled read and no read follows', async () => {
  const timers = fakeTimers();
  let reads = 0;
  const poll = createRunPoller({
    read: async () => {
      reads += 1;
    },
    onAnswer: () => {},
    schedule: timers.schedule,
    cancel: timers.cancel,
  });
  poll.start();
  await flush();
  assert.equal(timers.count(), 1);
  poll.stop();
  assert.equal(timers.count(), 0, 'the pending tick is cancelled');
  assert.equal(poll.isActive(), false);
  assert.equal(reads, 1);
});

test('no polling while idle: a poll that was never started reads nothing and schedules nothing', async () => {
  const timers = fakeTimers();
  let reads = 0;
  createRunPoller({
    read: async () => {
      reads += 1;
    },
    onAnswer: () => {},
    schedule: timers.schedule,
    cancel: timers.cancel,
  });
  await flush();
  assert.equal(reads, 0);
  assert.equal(timers.count(), 0);
});

test('a failed read is skipped, never thrown, and the next read is scheduled anyway', async () => {
  const timers = fakeTimers();
  const answers = [];
  let calls = 0;
  const poll = createRunPoller({
    read: async () => {
      calls += 1;
      if (calls === 1) throw new Error('bridge busy');
      return 'ok';
    },
    onAnswer: (v) => answers.push(v),
    schedule: timers.schedule,
    cancel: timers.cancel,
  });
  poll.start();
  await flush();
  assert.deepEqual(answers, [], 'a failed read gives no answer');
  assert.equal(timers.count(), 1, 'the retry is scheduled');
  await timers.fireOne();
  assert.deepEqual(answers, ['ok']);
  poll.stop();
});

test('an answer that stops the poll schedules nothing more', async () => {
  const timers = fakeTimers();
  let poll;
  poll = createRunPoller({
    read: async () => null,
    onAnswer: () => poll.stop(),
    schedule: timers.schedule,
    cancel: timers.cancel,
  });
  poll.start();
  await flush();
  assert.equal(timers.count(), 0);
});

// runOpensCS2Screen: a read or a render opens the CS2 data screen; an export or an import from the
// Settings card never does (the run's kind comes from Go on every snapshot).
test('only a read or a render opens the CS2 data screen', () => {
  assert.equal(runOpensCS2Screen({ kind: 'read', active: true }), true);
  assert.equal(runOpensCS2Screen({ kind: 'render', active: true }), true);
  assert.equal(runOpensCS2Screen({ kind: 'export', active: true }), false);
  assert.equal(runOpensCS2Screen({ kind: 'import', active: true }), false);
  assert.equal(runOpensCS2Screen(null), false);
});
