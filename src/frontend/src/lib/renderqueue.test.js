// renderqueue.test.js — the high-res render queue (renderqueue.js). The maps waiting at once go to the backend in
// ONE call (the budget decides how many draw at once); each map ends when its own row ends, and a failed map
// does not stop or fail the others; maps requested during a batch form the next one; a map can be taken out
// while it waits (also in the backend, when it has not started); and the queue works when no run event ever
// arrives. Run: node --test src/lib/renderqueue.test.js (from frontend/)
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRenderQueue } from './renderqueue.js';

// A fake backend: each batch call waits for the test to resolve it, so the test sees the queue between two
// batches. emitRun(snap) is the run-event stream; `silent` drops every event. cancelAnswer(name) is the
// backend's answer to a cancel (true = it was still waiting).
function harness({ silent = false, cancelAnswer = () => true } = {}) {
  const calls = [];
  const pending = [];
  const runSubs = new Set();
  const cancels = [];
  const log = { holds: 0, releases: 0, settled: [], afterMap: [] };
  const deps = {
    renderBatch(names, dir) {
      calls.push({ names: [...names], dir });
      return new Promise((resolve, reject) => pending.push({ names, resolve, reject }));
    },
    cancelMap(name) {
      cancels.push(name);
      return Promise.resolve(cancelAnswer(name));
    },
    holdRun() {
      log.holds += 1;
      return () => {
        log.releases += 1;
      };
    },
    onRun(cb) {
      runSubs.add(cb);
      return () => runSubs.delete(cb);
    },
    settle(final) {
      log.settled.push(final);
      return Promise.resolve();
    },
    errText: (e) => String((e && e.message) || e),
    afterMap(name) {
      log.afterMap.push(name);
    },
  };
  const q = createRenderQueue(deps);
  const emitRun = (snap) => {
    if (silent) return;
    for (const cb of [...runSubs]) cb(snap);
  };
  const tick = () => new Promise((r) => setImmediate(r));
  return { q, calls, pending, log, cancels, emitRun, tick };
}

// rows(...) builds a run snapshot from [name, state, error?] triples.
const rows = (...list) => ({
  active: true,
  items: list.map(([name, state, error = '']) => ({ kind: 'map', name, state, error })),
});

test('all the maps waiting at once go to the backend in ONE call, in order, with the CS2 folder', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2', 'de_mirage', 'de_inferno'], '/cs2');
  await h.tick();
  assert.equal(h.calls.length, 1, 'one RenderMaps call for the whole batch, not one per map');
  assert.deepEqual(h.calls[0], { names: ['de_dust2', 'de_mirage', 'de_inferno'], dir: '/cs2' });
  assert.equal(h.q.busy, true);
  h.pending.shift().resolve({ error: '', run: null });
  await done;
  assert.equal(h.calls.length, 1);
  assert.equal(h.q.busy, false);
  assert.deepEqual(h.log.afterMap, ['de_dust2', 'de_mirage', 'de_inferno'], 'each map ends once');
  assert.equal(h.log.holds, 1, 'the run poll is held once per batch');
  assert.equal(h.log.releases, 1);
});

test('each map ends when its own row ends, while the batch still runs', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2', 'de_mirage'], '/cs2');
  await h.tick();
  h.emitRun(rows(['de_dust2', 'running'], ['de_mirage', 'running']));
  assert.deepEqual(h.q.state().running, ['de_dust2', 'de_mirage']);
  h.emitRun(rows(['de_dust2', 'done'], ['de_mirage', 'running']));
  assert.deepEqual(h.log.afterMap, ['de_dust2'], 'the finished map ends before the batch does');
  assert.equal(h.q.state().busy, true);
  assert.deepEqual(h.q.state().running, ['de_mirage']);
  h.pending.shift().resolve({ error: '', run: rows(['de_dust2', 'done'], ['de_mirage', 'done']) });
  await done;
  assert.deepEqual(h.log.afterMap, ['de_dust2', 'de_mirage'], 'no map ends twice');
});

test('a map that fails does not stop or fail the others; its reason stays on its row', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2', 'de_mirage', 'de_inferno'], '/cs2');
  await h.tick();
  h.emitRun(rows(['de_dust2', 'failed', 'The render could not be written.'], ['de_mirage', 'running']));
  assert.deepEqual(h.q.state().failed, { de_dust2: 'The render could not be written.' });
  assert.deepEqual(h.q.state().running, ['de_mirage']);
  h.emitRun(rows(['de_dust2', 'failed', 'The render could not be written.'], ['de_mirage', 'done'], ['de_inferno', 'running']));
  h.pending.shift().resolve({
    error: 'The renders could not be made: de_dust2: The render could not be written.',
    run: rows(['de_dust2', 'failed', 'The render could not be written.'], ['de_mirage', 'done'], ['de_inferno', 'done']),
  });
  await done;
  assert.deepEqual(h.q.state().failed, { de_dust2: 'The render could not be written.' });
  assert.deepEqual(h.log.afterMap, ['de_dust2', 'de_mirage', 'de_inferno']);
});

test('with no run rows at all, the call answer ends every map: its failed rows keep their reason', async () => {
  const h = harness({ silent: true });
  const done = h.q.queue(['de_dust2', 'de_mirage'], '/cs2');
  await h.tick();
  h.pending.shift().resolve({ error: 'x', run: rows(['de_dust2', 'failed', 'cannot write'], ['de_mirage', 'done']) });
  await done;
  assert.deepEqual(h.q.state().failed, { de_dust2: 'cannot write' });
  assert.deepEqual(h.log.afterMap, ['de_dust2', 'de_mirage']);
  assert.equal(h.log.settled[0].items.length, 2, 'the call answer is settled as the final run');
});

test('a call that rejects fails every map that did not end, with its text; the queue goes on', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2', 'de_mirage'], '/cs2');
  await h.tick();
  h.pending.shift().reject(new Error('refused'));
  await done;
  assert.equal(h.q.state().failed.de_dust2, 'refused');
  assert.equal(h.q.state().failed.de_mirage, 'refused');
  assert.equal(h.q.busy, false);
});

test('a refused call (for example a bad name) fails its maps with the refusal', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2'], '/cs2');
  await h.tick();
  h.pending.shift().resolve({ error: 'Nothing was rendered.', run: null });
  await done;
  assert.deepEqual(h.q.state().failed, { de_dust2: 'Nothing was rendered.' });
});

test('maps requested during a batch form the next batch, and say so in the waiting list', async () => {
  const h = harness();
  const first = h.q.queue(['de_dust2', 'de_mirage'], '/cs2');
  await h.tick();
  h.emitRun(rows(['de_dust2', 'running'], ['de_mirage', 'running']));
  h.q.queue(['de_nuke'], '/cs2');
  assert.deepEqual(h.q.state().waiting, ['de_nuke'], 'it waits for the batch under way');
  assert.equal(h.calls.length, 1);
  h.pending.shift().resolve({ error: '', run: null });
  await h.tick();
  assert.equal(h.calls.length, 2, 'the next batch is one more call');
  assert.deepEqual(h.calls[1].names, ['de_nuke']);
  h.pending.shift().resolve({ error: '', run: null });
  await first;
  assert.equal(h.q.busy, false);
});

test('a map waiting for the next batch can be taken out; the batch never renders it', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2'], '/cs2');
  await h.tick();
  h.emitRun(rows(['de_dust2', 'running']));
  h.q.queue(['de_mirage', 'de_inferno'], '/cs2');
  assert.equal(h.q.remove('de_mirage'), true);
  assert.deepEqual(h.q.state().waiting, ['de_inferno']);
  h.pending.shift().resolve({ error: '', run: null });
  await h.tick();
  assert.deepEqual(h.calls[1].names, ['de_inferno']);
  h.pending.shift().resolve({ error: '', run: null });
  await done;
});

test('a map of the running batch that has not started is cancelled in the backend and never shows as failed', async () => {
  const h = harness({ cancelAnswer: () => true });
  const done = h.q.queue(['de_dust2', 'de_mirage'], '/cs2');
  await h.tick();
  h.emitRun(rows(['de_dust2', 'running'], ['de_mirage', 'queued']));
  assert.deepEqual(h.q.state().waiting, ['de_mirage']);
  assert.equal(h.q.remove('de_mirage'), true);
  assert.deepEqual(h.q.state().waiting, [], 'it leaves the waiting list at once');
  await h.tick();
  assert.deepEqual(h.cancels, ['de_mirage']);
  // The backend cancels it: its row ends failed with the cancel text, which the queue does not show.
  h.emitRun(rows(['de_dust2', 'running'], ['de_mirage', 'failed', 'The render was cancelled.']));
  assert.equal(h.q.state().failed.de_mirage, undefined);
  h.pending.shift().resolve({ error: '', run: rows(['de_dust2', 'done'], ['de_mirage', 'failed', 'The render was cancelled.']) });
  await done;
  assert.equal(h.q.state().failed.de_mirage, undefined);
  assert.deepEqual(h.log.afterMap, ['de_mirage', 'de_dust2'], 'each map ends when its own row ends: the cancelled one first');
});

test('a map the backend had already started is not taken out: it shows as running again', async () => {
  const h = harness({ cancelAnswer: () => false });
  const done = h.q.queue(['de_dust2'], '/cs2');
  await h.tick();
  h.emitRun(rows(['de_dust2', 'queued']));
  assert.equal(h.q.remove('de_dust2'), true, 'it was still queued in the backend: the cancel goes out');
  await h.tick();
  assert.equal(h.q.state().running.length, 0);
  h.emitRun(rows(['de_dust2', 'running']));
  assert.deepEqual(h.q.state().running, ['de_dust2'], 'the backend had started it, so it shows as running again');
  assert.equal(h.q.remove('de_dust2'), false, 'a running map cannot be taken out');
  h.pending.shift().resolve({ error: '', run: null });
  await done;
});

test('a map already in the batch is not queued twice; a failed map queued again is rendered again', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2', 'de_mirage'], '/cs2');
  await h.tick();
  h.emitRun(rows(['de_dust2', 'running'], ['de_mirage', 'running']));
  h.q.queue(['de_dust2', 'de_mirage', 'de_nuke'], '/cs2');
  assert.equal(h.calls.length, 1, 'the batch maps are not sent again');
  assert.deepEqual(h.q.state().waiting, ['de_nuke'], 'only the new map waits for the next batch');
  h.pending.shift().resolve({ error: '', run: rows(['de_dust2', 'failed', 'no'], ['de_mirage', 'done']) });
  await h.tick();
  assert.equal(h.q.state().failed.de_dust2, 'no');
  h.pending.shift().resolve({ error: '', run: null }); // the next batch: de_nuke
  await done;
  const again = h.q.queue(['de_dust2'], '/cs2');
  assert.equal(h.q.state().failed.de_dust2, undefined, 'queued again, the old failure is cleared');
  await h.tick();
  assert.deepEqual(h.calls.at(-1).names, ['de_dust2']);
  h.pending.shift().resolve({ error: '', run: null });
  await again;
});

test('subscribers get the state at once and after each change; off stops them', async () => {
  const h = harness();
  const seen = [];
  const off = h.q.subscribe((s) => seen.push(s));
  assert.equal(seen.length, 1);
  assert.equal(seen[0].busy, false);
  const done = h.q.queue(['de_dust2'], '/cs2');
  await h.tick();
  assert.equal(seen.at(-1).busy, true);
  off();
  const n = seen.length;
  h.pending.shift().resolve({ error: '', run: null });
  await done;
  assert.equal(seen.length, n, 'no call after off');
});
