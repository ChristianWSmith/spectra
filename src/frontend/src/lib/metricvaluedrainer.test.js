// Unit tests for the match value read drainer (metricvaluedrainer.js).
// Run: node --test src/lib/metricvaluedrainer.test.js   (from frontend/)
import test, { mock } from 'node:test';
import assert from 'node:assert/strict';

import { createMetricValueDrainer, LINGER_MS } from './metricvaluedrainer.js';

const ok = (metricId, values = [{ metricId, subjectKey: '', value: metricId }]) => ({ metricId, values, error: '' });
const failed = (metricId, error) => ({ metricId, values: [], error });

// A fetch that records every call and answers each one with a deferred the
// test resolves by hand (or instantly through `answer`).
function recordingFetch() {
  const calls = [];
  const fetchBatch = (matchID, metricIDs) => {
    let resolve, reject;
    const p = new Promise((res, rej) => {
      resolve = res;
      reject = rej;
    });
    calls.push({ matchID, metricIDs, resolve, reject, p });
    return p;
  };
  return { fetchBatch, calls };
}

const tick = () => new Promise((r) => setImmediate(r));

test('N reads queued in one tick make ONE backend call per match', async () => {
  const calls = [];
  const drainer = createMetricValueDrainer((matchID, ids) => {
    calls.push({ matchID, ids });
    return Promise.resolve(ids.map((id) => ok(id)));
  });
  const reads = [drainer.read(3, [1]), drainer.read(3, [2]), drainer.read(3, [1, 4]), drainer.read(3, [5])];
  const results = await Promise.all(reads);
  assert.equal(calls.length, 1, 'one batch for the same-tick reads');
  assert.equal(calls[0].matchID, 3);
  assert.deepEqual([...calls[0].ids].sort(), [1, 2, 4, 5], 'the union of the ids, each once');
  assert.deepEqual(results[2].map((r) => r.metricId), [1, 4], 'each caller gets its own ids in its order');
});

test('reads for different matches make one call each, in the same pass', async () => {
  const calls = [];
  const drainer = createMetricValueDrainer((matchID, ids) => {
    calls.push(matchID);
    return Promise.resolve(ids.map((id) => ok(id)));
  });
  await Promise.all([drainer.read(1, [7]), drainer.read(2, [7]), drainer.read(1, [8])]);
  assert.deepEqual(calls.sort(), [1, 2]);
});

test('streaming: a caller resolves when its match batch returns, before a slower match', async () => {
  const drainer = createMetricValueDrainer(async (matchID, ids) => {
    if (matchID === 1) await new Promise((r) => setTimeout(r, 30));
    return ids.map((id) => ok(id));
  });
  let slowDone = false;
  const slowP = drainer.read(1, [1]).then((r) => {
    slowDone = true;
    return r;
  });
  const fast = await drainer.read(2, [1]);
  assert.deepEqual(fast.map((r) => r.metricId), [1]);
  assert.equal(slowDone, false, 'the fast match resolved while the slow match batch was still in flight');
  await slowP;
  assert.equal(slowDone, true);
});

test('per-id error isolation: one failing metric rejects only its own caller', async () => {
  const drainer = createMetricValueDrainer((matchID, ids) =>
    Promise.resolve(ids.map((id) => (id === 2 ? failed(2, 'compute failed for metric 2') : ok(id)))),
  );
  const good = drainer.read(3, [1]);
  const bad = drainer.read(3, [2]);
  const mixed = drainer.read(3, [1, 2]);
  assert.deepEqual((await good).map((r) => r.metricId), [1]);
  await assert.rejects(bad, /compute failed for metric 2/);
  await assert.rejects(mixed, /compute failed for metric 2/);
});

test('a whole-call failure rejects every caller of that pass, and the drainer keeps working', async () => {
  let fail = true;
  const drainer = createMetricValueDrainer((matchID, ids) =>
    fail ? Promise.reject(new Error('ipc down')) : Promise.resolve(ids.map((id) => ok(id))),
  );
  const a = drainer.read(3, [1]);
  const b = drainer.read(3, [2]);
  await assert.rejects(a, /ipc down/);
  await assert.rejects(b, /ipc down/);
  fail = false;
  const c = await drainer.read(3, [9]);
  assert.deepEqual(c.map((r) => r.metricId), [9]);
});

test('exit race: a read enqueued while a pass is in flight joins the NEXT pass, nothing lost or stuck', async () => {
  const { fetchBatch, calls } = recordingFetch();
  const drainer = createMetricValueDrainer(fetchBatch);
  const first = drainer.read(3, [1]);
  await tick(); // the first pass is now in flight
  assert.equal(calls.length, 1);
  const second = drainer.read(3, [2]); // enqueued mid-pass
  calls[0].resolve([ok(1)]);
  assert.deepEqual((await first).map((r) => r.metricId), [1]);
  await tick();
  assert.equal(calls.length, 2, 'the mid-pass read got its own pass');
  assert.deepEqual(calls[1].metricIDs, [2]);
  calls[1].resolve([ok(2)]);
  assert.deepEqual((await second).map((r) => r.metricId), [2]);
});

test('exit race: a read arriving after the drainer decided to exit starts a fresh pass', async () => {
  const drainer = createMetricValueDrainer((matchID, ids) => Promise.resolve(ids.map((id) => ok(id))));
  await drainer.read(3, [1]);
  await tick(); // the loop reaches its empty check after the caller resolves
  assert.equal(drainer.state(), 'lingering');
  const again = await drainer.read(3, [2]);
  assert.deepEqual(again.map((r) => r.metricId), [2]);
});

test('linger: a read within LINGER_MS of empty joins without a new drainer', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const calls = [];
  const drainer = createMetricValueDrainer((matchID, ids) => {
    calls.push(ids);
    return Promise.resolve(ids.map((id) => ok(id)));
  });
  await drainer.read(3, [1]);
  await tick();
  assert.equal(drainer.state(), 'lingering', 'the drainer lingers after emptying');
  t.mock.timers.tick(LINGER_MS - 1);
  assert.equal(drainer.state(), 'lingering', 'still lingering just before the linger ends');
  const p = drainer.read(3, [2]);
  assert.equal(drainer.state(), 'running', 'the read revives the same drainer');
  await p;
  await tick();
  assert.equal(drainer.state(), 'lingering');
  assert.deepEqual(calls, [[1], [2]]);
  t.mock.timers.reset();
});

test('linger: after LINGER_MS idle the drainer is gone, and a later read starts a new one', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const drainer = createMetricValueDrainer((matchID, ids) => Promise.resolve(ids.map((id) => ok(id))));
  await drainer.read(3, [1]);
  await tick();
  assert.equal(drainer.state(), 'lingering');
  t.mock.timers.tick(LINGER_MS);
  assert.equal(drainer.state(), 'idle', 'no pending linger timer after the idle period');
  const r = await drainer.read(3, [4]);
  assert.deepEqual(r.map((x) => x.metricId), [4]);
  t.mock.timers.reset();
});

test('the lingering drainer does no work while idle: no fetch without reads', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let fetches = 0;
  const drainer = createMetricValueDrainer((matchID, ids) => {
    fetches++;
    return Promise.resolve(ids.map((id) => ok(id)));
  });
  await drainer.read(3, [1]);
  t.mock.timers.tick(LINGER_MS / 2);
  await tick();
  assert.equal(fetches, 1, 'no backend call while lingering with an empty queue');
  t.mock.timers.reset();
});

test('LINGER_MS is the one-second linger constant', () => {
  assert.equal(LINGER_MS, 1000);
});
