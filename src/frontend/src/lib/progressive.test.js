// progressive.test.js — the slot primitive: pending until settled, declared dependencies, failure as a value,
// currency gating, and per-item fan-out. Controllable deferreds stand in for the reads.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { progressive } from './progressive.js';

// deferred is a promise the test settles by hand.
function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

// flush lets queued promise callbacks run.
const flush = () => new Promise((r) => setTimeout(r, 0));

test('a slot is pending until its fetch resolves, then value', async () => {
  const d = deferred();
  const reads = progressive();
  const slot = reads.add('match', () => d.promise);
  assert.equal(slot.state, 'pending');
  assert.equal(slot.value, null);
  d.resolve({ id: 7 });
  await flush();
  assert.equal(slot.state, 'value');
  assert.deepEqual(slot.value, { id: 7 });
});

test('a null value is nodata, and a custom nodata predicate decides it', async () => {
  const reads = progressive();
  const a = reads.add('a', () => Promise.resolve(null));
  const b = reads.add('b', () => Promise.resolve(0), { nodata: (v) => v === 0 });
  await flush();
  assert.equal(a.state, 'nodata');
  assert.equal(b.state, 'nodata');
});

test('a child with after does not fetch until the parent is value, and receives the parent value', async () => {
  const parent = deferred();
  const reads = progressive();
  const p = reads.add('catalog', () => parent.promise);
  let childFetches = 0;
  let seen;
  const c = reads.add(
    'seed',
    (v) => {
      childFetches++;
      seen = v;
      return Promise.resolve('read:' + v.n);
    },
    { after: p },
  );
  await flush();
  assert.equal(childFetches, 0, 'no fetch while the parent is pending');
  assert.equal(c.state, 'pending');
  parent.resolve({ n: 3 });
  await flush();
  assert.equal(childFetches, 1);
  assert.deepEqual(seen, { n: 3 });
  assert.equal(c.state, 'value');
  assert.equal(c.value, 'read:3');
});

test('a failed parent makes the child failed with the same error, and the child never fetches', async () => {
  const parent = deferred();
  const reads = progressive({ errText: (e) => 'E:' + e.message });
  const p = reads.add('catalog', () => parent.promise);
  let childFetches = 0;
  let childFailure = null;
  const c = reads.add(
    'seed',
    () => {
      childFetches++;
      return Promise.resolve(1);
    },
    { after: p, fail: (err) => (childFailure = err) },
  );
  parent.reject(new Error('down'));
  await flush();
  assert.equal(p.state, 'failed');
  assert.equal(p.error, 'E:down');
  assert.equal(c.state, 'failed');
  assert.equal(c.error, 'E:down', 'the child carries the parent error');
  assert.equal(childFailure, 'E:down');
  assert.equal(childFetches, 0);
});

test('a failure is a value: a rejected read never throws out of the set', async () => {
  const reads = progressive();
  const s = reads.add('x', () => {
    throw new Error('sync boom');
  });
  await flush();
  assert.equal(s.state, 'failed');
  assert.equal(s.error, 'sync boom');
});

test('a stale apply after the view is no longer current is dropped', async () => {
  let current = true;
  const d = deferred();
  const reads = progressive({ isCurrent: () => current });
  let applied = null;
  let failed = null;
  const slot = reads.add('match', () => d.promise, {
    apply: (v) => (applied = v),
    fail: (e) => (failed = e),
  });
  current = false; // the inputs changed: this load is no longer current
  d.resolve('late');
  await flush();
  assert.equal(slot.state, 'pending', 'a stale result never settles the slot');
  assert.equal(applied, null);
  assert.equal(failed, null);
});

test('a stale failure is dropped too', async () => {
  let current = true;
  const d = deferred();
  const reads = progressive({ isCurrent: () => current });
  let failed = null;
  const slot = reads.add('match', () => d.promise, { fail: (e) => (failed = e) });
  current = false;
  d.reject(new Error('late'));
  await flush();
  assert.equal(slot.state, 'pending');
  assert.equal(failed, null);
});

test('a per-item fan-out resolves each item independently', async () => {
  const ds = new Map([
    ['r1', deferred()],
    ['r2', deferred()],
    ['r3', deferred()],
  ]);
  const reads = progressive();
  const applied = [];
  const slots = reads.each(
    ['r1', 'r2', 'r3'],
    (k) => k,
    (k) => ds.get(k).promise,
    { apply: (v, slot) => applied.push(slot.name + '=' + v) },
  );
  assert.deepEqual(
    slots.map((s) => s.state),
    ['pending', 'pending', 'pending'],
  );
  ds.get('r2').resolve(20);
  await flush();
  assert.equal(slots[1].state, 'value');
  assert.equal(slots[0].state, 'pending', 'an unrelated item is not blocked');
  assert.equal(slots[2].state, 'pending');
  ds.get('r3').reject(new Error('bad round'));
  await flush();
  assert.equal(slots[2].state, 'failed');
  assert.equal(slots[2].error, 'bad round');
  assert.equal(slots[0].state, 'pending');
  ds.get('r1').resolve(10);
  await flush();
  assert.equal(slots[0].state, 'value');
  assert.deepEqual(applied, ['r2=20', 'r1=10'], 'each item applies in the order it settles');
});

test('a fan-out with after starts each item when the shared parent is value', async () => {
  const parent = deferred();
  const reads = progressive();
  const p = reads.add('catalog', () => parent.promise);
  const fetched = [];
  const slots = reads.each(
    ['a', 'b'],
    (k) => k,
    (k, catalog) => {
      fetched.push(k + ':' + catalog.length);
      return Promise.resolve(k.toUpperCase());
    },
    { after: p },
  );
  await flush();
  assert.deepEqual(fetched, []);
  parent.resolve([1, 2, 3]);
  await flush();
  assert.deepEqual(fetched, ['a:3', 'b:3']);
  assert.deepEqual(
    slots.map((s) => s.value),
    ['A', 'B'],
  );
});

test('a duplicate slot name is an error, not a silent overwrite', () => {
  const reads = progressive();
  reads.add('x', () => Promise.resolve(1));
  assert.throws(() => reads.add('x', () => Promise.resolve(2)), /already defined/);
});

import { onceReporter } from './progressive.js';
test('onceReporter reports only the first failure, and none once the panel is no longer current', () => {
  const calls = [];
  const spectra = { report: (e) => calls.push(e) };
  const report = onceReporter(spectra, () => true);
  report('m', { cause: 'a' });
  report('m', { cause: 'b' });
  assert.deepEqual(calls, ['a']);
  const stale = [];
  const late = onceReporter({ report: (e) => stale.push(e) }, () => false);
  late('m', { cause: 'c' });
  assert.deepEqual(stale, []);
});

test('onSettle sees every terminal transition, including the paths that skip apply', async () => {
  // A failed slot with no fail handler, a nodata value and a child settled by its parent's failure:
  // none of them calls apply on every path, so a gate that re-checks must hang off onSettle.
  const seen = [];
  const reads = progressive({ onSettle: (slot) => seen.push(`${slot.name}:${slot.state}`) });
  const bad = deferred();
  const ok = reads.add('ok', () => Promise.resolve(3));
  const failing = reads.add('failing', () => bad.promise);
  reads.add('afterFail', () => Promise.resolve(1), { after: failing });
  const nil = reads.add('nil', () => Promise.resolve(null));
  bad.reject(new Error('boom'));
  await flush();
  assert.equal(ok.state, 'value');
  assert.equal(nil.state, 'nodata');
  assert.equal(failing.state, 'failed');
  assert.deepEqual(seen.sort(), ['afterFail:failed', 'failing:failed', 'nil:nodata', 'ok:value']);
});

test('onSettle runs after the slot apply, and not for a superseded (non-current) result', async () => {
  const order = [];
  let current = true;
  const reads = progressive({
    isCurrent: () => current,
    onSettle: (slot) => order.push(`settle ${slot.name}`),
  });
  reads.add('a', () => Promise.resolve(1), { apply: () => order.push('apply a') });
  const late = deferred();
  reads.add('b', () => late.promise, { apply: () => order.push('apply b') });
  await flush();
  current = false;
  late.resolve(2);
  await flush();
  assert.deepEqual(order, ['apply a', 'settle a']);
});
