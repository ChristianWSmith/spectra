// renderqueue.test.js — pins for the high-res render queue (renderqueue.js): one RenderMaps call per
// map, one after the other, in order; a failed map does not stop the others; a waiting map can be
// taken out; the queue reads busy between two maps; and it works when no run event ever arrives.
// Run: node --test src/lib/renderqueue.test.js (from frontend/)
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRenderQueue } from './renderqueue.js';

// A fake backend: each render call waits for the test to resolve it, so the test sees the
// queue between two maps. events(snap) is the run-event stream; `silent` drops every event.
function harness({ silent = false } = {}) {
  const calls = [];
  const pending = [];
  const runSubs = new Set();
  const events = [];
  const log = { holds: 0, releases: 0, settled: [], afterMap: [] };
  const deps = {
    render(name, dir) {
      calls.push({ name, dir });
      return new Promise((resolve, reject) => pending.push({ name, resolve, reject }));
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
    events.push(snap);
    for (const cb of [...runSubs]) cb(snap);
  };
  const tick = () => new Promise((r) => setImmediate(r));
  return { q, calls, pending, log, emitRun, tick, events, runSubs };
}

test('one RenderMaps call per map, in the order they were queued, with the CS2 folder', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2', 'de_mirage'], '/cs2');
  await h.tick();
  assert.deepEqual(h.calls, [{ name: 'de_dust2', dir: '/cs2' }]);
  assert.equal(h.q.busy, true);
  await h.pending.shift().resolve({ error: '', run: null });
  await h.tick();
  assert.deepEqual(h.calls.map((c) => c.name), ['de_dust2', 'de_mirage']);
  assert.equal(h.calls[1].dir, '/cs2');
  h.pending.shift().resolve({ error: '', run: null });
  await done;
  assert.equal(h.q.busy, false);
  assert.deepEqual(h.log.afterMap, ['de_dust2', 'de_mirage']);
  assert.equal(h.log.holds, 2, 'the run poll is held once per map');
  assert.equal(h.log.releases, 2);
});

test('a map that fails does not stop the others; its reason stays on its row', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2', 'de_mirage', 'de_inferno'], '/cs2');
  await h.tick();
  h.pending.shift().resolve({ error: 'The render could not be written.', run: null });
  await h.tick();
  h.pending.shift().resolve({ error: '', run: null });
  await h.tick();
  h.pending.shift().resolve({ error: '', run: null });
  await done;
  assert.deepEqual(h.calls.map((c) => c.name), ['de_dust2', 'de_mirage', 'de_inferno']);
  assert.deepEqual(h.q.state().failed, { de_dust2: 'The render could not be written.' });
  assert.equal(h.q.busy, false);
});

test('a call that rejects is a failed map with its text, and the queue goes on', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2', 'de_mirage'], '/cs2');
  await h.tick();
  h.pending.shift().reject(new Error('refused'));
  await h.tick();
  h.pending.shift().resolve({ error: '', run: null });
  await done;
  assert.equal(h.q.state().failed.de_dust2, 'refused');
  assert.equal(h.calls.length, 2);
});

test('a waiting map can be taken out; the running one cannot', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2', 'de_mirage', 'de_inferno'], '/cs2');
  await h.tick();
  assert.equal(h.q.state().current, 'de_dust2');
  assert.equal(h.q.remove('de_dust2'), false, 'the running map is not waiting');
  assert.equal(h.q.remove('de_mirage'), true);
  assert.deepEqual(h.q.state().waiting, ['de_inferno']);
  h.pending.shift().resolve({ error: '', run: null });
  await h.tick();
  h.pending.shift().resolve({ error: '', run: null });
  await done;
  assert.deepEqual(h.calls.map((c) => c.name), ['de_dust2', 'de_inferno'], 'the removed map is never rendered');
});

test('the queue stays busy between two maps and a map is not queued twice', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2', 'de_mirage'], '/cs2');
  await h.tick();
  h.q.queue(['de_dust2', 'de_mirage', 'de_nuke'], '/cs2');
  assert.deepEqual(h.q.state().waiting, ['de_mirage', 'de_nuke'], 'the running and waiting maps are not added again');
  h.pending.shift().resolve({ error: '', run: null });
  await h.tick();
  assert.equal(h.q.busy, true, 'the lock holds between two maps');
  assert.equal(h.q.state().current, 'de_mirage');
  h.pending.shift().resolve({ error: '', run: null });
  await h.tick();
  h.pending.shift().resolve({ error: '', run: null });
  await done;
  assert.equal(h.q.busy, false);
  assert.equal(h.q.state().current, null);
});

test('a failed map queued again is rendered again', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2'], '/cs2');
  await h.tick();
  h.pending.shift().resolve({ error: 'no', run: null });
  await done;
  assert.ok(h.q.state().failed.de_dust2);
  const again = h.q.queue(['de_dust2'], '/cs2');
  assert.equal(h.q.state().failed.de_dust2, undefined, 'queued again, the old failure is cleared');
  await h.tick();
  h.pending.shift().resolve({ error: '', run: null });
  await again;
  assert.equal(h.calls.length, 2);
});

test('with no run event at all, the map ends when its call answers and the final run is settled', async () => {
  const h = harness({ silent: true });
  const finalRun = { active: false, items: [{ kind: 'map', name: 'de_dust2', state: 'done' }] };
  const done = h.q.queue(['de_dust2', 'de_mirage'], '/cs2');
  await h.tick();
  assert.equal(h.q.state().run, null, 'no event: no run snapshot is shown');
  assert.equal(h.q.state().current, 'de_dust2');
  h.pending.shift().resolve({ error: '', run: finalRun });
  await h.tick();
  assert.deepEqual(h.log.settled[0], finalRun, 'the call answer is the final run');
  assert.equal(h.q.state().current, 'de_mirage', 'the next map starts without any event');
  h.pending.shift().resolve({ error: '', run: null });
  await done;
  assert.equal(h.q.busy, false);
  assert.equal(h.log.releases, 2, 'every hold is released');
});

test('run snapshots are kept while a map renders and cleared when it ends', async () => {
  const h = harness();
  const done = h.q.queue(['de_dust2', 'de_mirage'], '/cs2');
  await h.tick();
  h.emitRun({ active: true, items: [{ kind: 'map', name: 'de_dust2', state: 'running', step: 'drawing', fraction: 0.4 }] });
  assert.equal(h.q.state().run.items[0].name, 'de_dust2');
  h.pending.shift().resolve({ error: '', run: null });
  await h.tick();
  assert.equal(h.q.state().run, null, 'a finished map\'s snapshot is not kept for the next one');
  h.emitRun({ active: true, items: [{ kind: 'map', name: 'de_mirage', state: 'running', fraction: 0.1 }] });
  assert.equal(h.q.state().run.items[0].name, 'de_mirage');
  h.pending.shift().resolve({ error: '', run: null });
  await done;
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
  assert.equal(seen.at(-1).current, 'de_dust2');
  off();
  const n = seen.length;
  h.pending.shift().resolve({ error: '', run: null });
  await done;
  assert.equal(seen.length, n, 'no call after off');
});
