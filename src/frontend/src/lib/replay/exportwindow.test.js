// exportwindow — the two-window export's protocol: the route hash, the mirror of
// the job store (export-window side) and the first-window awaiter with every
// failure path. The bridge is a fake (open/close/emit/on), so no binding loads.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  exportWindowHash,
  readExportWindowRequest,
  isExportWindowHash,
  snapshotOf,
  mirrorExportJob,
  awaitExportWindowJob,
  EVENT_JOB,
  EVENT_CANCEL,
  EVENT_WINDOW_CLOSED,
} from './exportwindow.js';

const SETTINGS = { fps: 60, resolution: 'fhd', interval: { startRound: 1, endRound: 2 } };
const DEST = '/home/u/clips/out.mp4';

// A fake store with the svelte/store contract.
function fakeStore(initial) {
  let value = initial;
  const subs = new Set();
  return {
    subscribe(fn) {
      subs.add(fn);
      fn(value);
      return () => subs.delete(fn);
    },
    set(next) {
      value = next;
      for (const fn of subs) fn(value);
    },
    get value() {
      return value;
    },
  };
}

// A fake bridge: records emits and closes, and lets a test deliver events.
function fakeIO() {
  const handlers = new Map();
  const relay = new Map(); // the Go relay: latest published snapshot per job
  const cancels = new Set(); // job ids with a cancel requested through the relay
  const io = {
    emits: [],
    closes: 0,
    closeSelfCalls: 0,
    relayFail: null, // set to an Error to make every relay call reject
    publish(snap) {
      if (io.relayFail) return Promise.reject(io.relayFail);
      const prev = relay.get(snap.jobId);
      if (!prev || snap.seq > prev.seq) relay.set(snap.jobId, snap);
      return Promise.resolve();
    },
    read(jobId) {
      if (io.relayFail) return Promise.reject(io.relayFail);
      return Promise.resolve(relay.get(jobId) || {});
    },
    requestCancel(jobId) {
      if (io.relayFail) return Promise.reject(io.relayFail);
      cancels.add(jobId);
      return Promise.resolve();
    },
    cancelRequested(jobId) {
      if (io.relayFail) return Promise.reject(io.relayFail);
      return Promise.resolve(cancels.has(jobId));
    },
    emit(name, data) {
      io.emits.push({ name, data });
      return Promise.resolve();
    },
    on(name, cb) {
      if (!handlers.has(name)) handlers.set(name, new Set());
      handlers.get(name).add(cb);
      return () => handlers.get(name).delete(cb);
    },
    close() {
      io.closes += 1;
      return Promise.resolve();
    },
    closeSelf() {
      io.closeSelfCalls += 1;
      return Promise.resolve();
    },
    deliver(name, data) {
      for (const cb of handlers.get(name) || []) cb(data);
    },
    listeners(name) {
      return (handlers.get(name) || new Set()).size;
    },
  };
  return io;
}

test('exportWindowHash round-trips through readExportWindowRequest', () => {
  const hash = exportWindowHash({ replayId: 4, jobId: 'j-1', settings: SETTINGS, dest: DEST, tickSpan: { startTick: 9354, endTick: 11154 } });
  assert.ok(hash.startsWith('#/replay/4?exportwin=1&req='), hash);
  assert.equal(isExportWindowHash(hash), true);
  const req = readExportWindowRequest(hash, { isDestination: (d) => d.endsWith('.mp4') });
  assert.deepEqual(req, {
    replayId: '4',
    jobId: 'j-1',
    settings: SETTINGS,
    dest: DEST,
    tickSpan: { startTick: 9354, endTick: 11154 },
  });
});

test('a destination with spaces, ampersands and unicode survives the hash', () => {
  const dest = '/home/u/Video & clips/Ärger 1.mp4';
  const req = readExportWindowRequest(exportWindowHash({ replayId: '7', jobId: 'j', settings: SETTINGS, dest }));
  assert.equal(req.dest, dest);
});

test('readExportWindowRequest returns null for anything that is not a valid export request', () => {
  const ok = exportWindowHash({ replayId: 4, jobId: 'j', settings: SETTINGS, dest: DEST });
  assert.equal(readExportWindowRequest('#/replay/4?probe=1'), null, 'not an export-window route');
  assert.equal(readExportWindowRequest('#/replay/4?exportwin=1&req=%7Bnot-json'), null, 'bad JSON');
  assert.equal(readExportWindowRequest('#/replay/4?exportwin=1'), null, 'no request');
  assert.equal(readExportWindowRequest(ok, { isDestination: () => false }), null, 'destination refused');
  const noJob = '#/replay/4?exportwin=1&req=' + encodeURIComponent(JSON.stringify({ replayId: '4', settings: SETTINGS, dest: DEST }));
  assert.equal(readExportWindowRequest(noJob), null, 'no job id');
  const noSettings = '#/replay/4?exportwin=1&req=' + encodeURIComponent(JSON.stringify({ replayId: '4', jobId: 'j', dest: DEST }));
  assert.equal(readExportWindowRequest(noSettings), null, 'no settings');
  const noReplay = '#/replay/4?exportwin=1&req=' + encodeURIComponent(JSON.stringify({ jobId: 'j', settings: SETTINGS, dest: DEST }));
  assert.equal(readExportWindowRequest(noReplay), null, 'no replay id');
});

test('isExportWindowHash is true only for the exportwin=1 route parameter', () => {
  assert.equal(isExportWindowHash('#/replay/4?exportwin=1&req=x'), true);
  assert.equal(isExportWindowHash('#/replay/4?exportwin=0'), false);
  assert.equal(isExportWindowHash('#/replay/4'), false);
  assert.equal(isExportWindowHash(''), false);
});

test('snapshotOf carries the job fields the first window needs and defaults the rest', () => {
  assert.deepEqual(snapshotOf({ jobId: 'j', status: 'rendering', id: 's', frame: 3, frameCount: 9, bytes: 4, chunks: 2, dest: DEST, error: '' }), {
    jobId: 'j',
    status: 'rendering',
    id: 's',
    frame: 3,
    frameCount: 9,
    bytes: 4,
    chunks: 2,
    dest: DEST,
    error: '',
    notice: '',
  });
  assert.equal(snapshotOf({ status: 'saving' }).frame, 0);
});

test('mirrorExportJob sends every status change and a final state, throttles progress, and ignores other jobs', () => {
  const store = fakeStore({ status: 'idle', jobId: '' });
  const sent = [];
  let t = 0;
  const m = mirrorExportJob(store, { jobId: 'j', emit: (name, data) => sent.push({ name, data }), gapMs: 100, now: () => t });
  store.set({ status: 'saving', jobId: 'j', frame: 0, frameCount: 0 }); // status change: sent
  t = 10;
  store.set({ status: 'saving', jobId: 'j', frame: 0, frameCount: 0 }); // same status, inside the gap: dropped
  t = 20;
  store.set({ status: 'rendering', jobId: 'j', frame: 1, frameCount: 9 }); // status change: sent
  t = 40;
  store.set({ status: 'rendering', jobId: 'j', frame: 2, frameCount: 9 }); // progress inside the gap: dropped
  t = 150;
  store.set({ status: 'rendering', jobId: 'j', frame: 3, frameCount: 9 }); // progress after the gap: sent
  store.set({ status: 'rendering', jobId: 'other', frame: 9, frameCount: 9 }); // another job: ignored
  t = 151;
  store.set({ status: 'done', jobId: 'j', frame: 9, frameCount: 9, bytes: 5, chunks: 2 }); // final: always sent
  assert.deepEqual(
    sent.map((e) => [e.name, e.data.status, e.data.frame]),
    [
      [EVENT_JOB, 'saving', 0],
      [EVENT_JOB, 'rendering', 1],
      [EVENT_JOB, 'rendering', 3],
      [EVENT_JOB, 'done', 9],
    ],
  );
  m.off();
  store.set({ status: 'cancelled', jobId: 'j' });
  assert.equal(sent.length, 4, 'off() stops the mirror');
});

test('mirrorExportJob flush resolves after the last emit, even when an emit rejects', async () => {
  const store = fakeStore({ status: 'idle', jobId: '' });
  const m = mirrorExportJob(store, { jobId: 'j', emit: () => Promise.reject(new Error('bridge down')) });
  store.set({ status: 'done', jobId: 'j' });
  await m.flush();
  m.off();
});

// --- first-window awaiter ----------------------------------------------------

function awaiterHarness({ startTimeoutMs = 1000 } = {}) {
  const io = fakeIO();
  const controller = new AbortController();
  const store = fakeStore({ status: 'saving', jobId: 'j' });
  const patch = (p) => store.set({ ...store.value, ...p });
  let sessionId = '';
  const promise = awaitExportWindowJob({
    jobId: 'j',
    controller,
    io,
    patch,
    onSession: (id) => {
      sessionId = id;
    },
    startTimeoutMs,
  });
  return { io, controller, store, promise, session: () => sessionId };
}

test('the first window resolves done with the window final report, and leaves the window open for its result', async () => {
  const h = awaiterHarness();
  h.io.deliver(EVENT_JOB, { jobId: 'other', status: 'rendering' }); // another job: ignored
  h.io.deliver(EVENT_JOB, { jobId: 'j', status: 'rendering', id: 'sess-1', frame: 5, frameCount: 10, bytes: 9, chunks: 3, dest: DEST });
  assert.equal(h.session(), 'sess-1');
  assert.equal(h.store.value.status, 'rendering');
  assert.equal(h.store.value.frame, 5);
  h.io.deliver(EVENT_JOB, { jobId: 'j', status: 'done', id: 'sess-1', bytes: 11, chunks: 4 });
  const out = await h.promise;
  assert.equal(out.state, 'done');
  assert.deepEqual(out.result, { bytes: 11, chunks: 4 });
  assert.equal(h.store.value.status, 'done');
  assert.equal(h.io.closes, 0, 'the window stays open after its own final report: it shows the result');
  assert.equal(h.io.listeners(EVENT_JOB), 0, 'listeners are released');
  assert.equal(h.io.listeners(EVENT_WINDOW_CLOSED), 0);
});

test('a window that reports an error resolves error with its message', async () => {
  const h = awaiterHarness();
  h.io.deliver(EVENT_JOB, { jobId: 'j', status: 'error', error: 'render exploded' });
  const out = await h.promise;
  assert.equal(out.state, 'error');
  assert.equal(out.error.message, 'render exploded');
  assert.equal(h.store.value.status, 'error');
  assert.equal(h.store.value.error, 'render exploded');
});

test('a window that never reports a start fails the job after the timeout, and tells the window to stop', async () => {
  const h = awaiterHarness({ startTimeoutMs: 20 });
  const out = await h.promise;
  assert.equal(out.state, 'error');
  assert.match(out.error.message, /did not start/);
  assert.ok(h.io.emits.some((e) => e.name === EVENT_CANCEL && e.data.jobId === 'j'));
  assert.equal(h.io.closes, 1);
});

test('a window that closes before its final report fails the job', async () => {
  const h = awaiterHarness();
  h.io.deliver(EVENT_JOB, { jobId: 'j', status: 'rendering', id: 's', frame: 2, frameCount: 9 });
  h.io.deliver(EVENT_WINDOW_CLOSED, { jobId: 'j' });
  const out = await h.promise;
  assert.equal(out.state, 'error');
  assert.match(out.error.message, /closed before the export finished/);
  assert.equal(h.store.value.status, 'error');
});

test('a window that closes before it reported a start ends the job cancelled: no export ran', async () => {
  const h = awaiterHarness();
  h.io.deliver(EVENT_WINDOW_CLOSED, { jobId: 'j' });
  const out = await h.promise;
  assert.equal(out.state, 'cancelled');
  assert.equal(h.store.value.status, 'cancelled');
  assert.equal(h.store.value.error || '', '');
});

test('Cancel before the window reported a start closes the window and ends cancelled, with no cancel event', async () => {
  const h = awaiterHarness();
  h.controller.abort();
  const out = await h.promise;
  assert.equal(out.state, 'cancelled');
  assert.equal(h.store.value.status, 'cancelled');
  assert.equal(h.io.emits.filter((e) => e.name === EVENT_CANCEL).length, 0);
  assert.equal(h.io.closes, 1);
});

test('Cancel after the window started sends the cancel event and resolves on the window cancelled report', async () => {
  const h = awaiterHarness();
  h.io.deliver(EVENT_JOB, { jobId: 'j', status: 'rendering', id: 's', frame: 1, frameCount: 9 });
  h.controller.abort();
  assert.equal(h.store.value.status, 'cancelling');
  assert.deepEqual(h.io.emits.filter((e) => e.name === EVENT_CANCEL), [{ name: EVENT_CANCEL, data: { jobId: 'j' } }]);
  // A rendering snapshot after the Cancel keeps the cancelling status.
  h.io.deliver(EVENT_JOB, { jobId: 'j', status: 'rendering', id: 's', frame: 2, frameCount: 9 });
  assert.equal(h.store.value.status, 'cancelling');
  h.io.deliver(EVENT_JOB, { jobId: 'j', status: 'cancelled', id: 's' });
  const out = await h.promise;
  assert.equal(out.state, 'cancelled');
  assert.equal(h.store.value.status, 'cancelled');
});

test('the window closing after a Cancel ends the job cancelled, not failed', async () => {
  const h = awaiterHarness();
  h.io.deliver(EVENT_JOB, { jobId: 'j', status: 'rendering', id: 's', frame: 1, frameCount: 9 });
  h.controller.abort();
  h.io.deliver(EVENT_WINDOW_CLOSED, { jobId: 'j' });
  const out = await h.promise;
  assert.equal(out.state, 'cancelled');
});

test('a settled job ignores later reports and events', async () => {
  const h = awaiterHarness();
  h.io.deliver(EVENT_JOB, { jobId: 'j', status: 'done', bytes: 1, chunks: 1 });
  const out = await h.promise;
  h.io.deliver(EVENT_JOB, { jobId: 'j', status: 'error', error: 'late' });
  h.io.deliver(EVENT_WINDOW_CLOSED, { jobId: 'j' });
  assert.equal(out.state, 'done');
  assert.equal(h.store.value.status, 'done');
  assert.equal(h.io.closes, 0, 'the window is not closed by the first window after its final report');
});

// --- the Go relay (calls, not events) ----------------------------------------

test('mirrorExportJob publishes every report in order with a rising seq, and flush rejects when a publish fails', async () => {
  const store = fakeStore({ status: 'idle', jobId: '' });
  const published = [];
  let t = 0;
  const m = mirrorExportJob(store, {
    jobId: 'j',
    emit: () => Promise.resolve(),
    publish: (snap) => {
      published.push(snap);
      return Promise.resolve();
    },
    gapMs: 100,
    now: () => t,
  });
  store.set({ status: 'saving', jobId: 'j' });
  t = 200;
  store.set({ status: 'rendering', jobId: 'j', frame: 1 });
  store.set({ status: 'done', jobId: 'j' });
  await m.flush();
  assert.deepEqual(
    published.map((s) => [s.seq, s.status]),
    [
      [1, 'saving'],
      [2, 'rendering'],
      [3, 'done'],
    ],
  );
  m.off();

  const store2 = fakeStore({ status: 'idle', jobId: '' });
  const m2 = mirrorExportJob(store2, {
    jobId: 'k',
    emit: () => Promise.resolve(),
    publish: () => Promise.reject(new Error('relay down')),
  });
  store2.set({ status: 'done', jobId: 'k' });
  await assert.rejects(m2.flush(), /relay down/, 'a failed publish is reported, not swallowed');
  m2.off();
});

test('the first window takes the job from the Go relay when no event arrives, and leaves the window open', async () => {
  const h = awaiterHarness({ startTimeoutMs: 5000 });
  h.io.publish({ seq: 1, jobId: 'j', status: 'rendering', id: 'sess-1', frame: 3, frameCount: 10, bytes: 0, chunks: 0, dest: DEST });
  h.io.publish({ seq: 2, jobId: 'j', status: 'done', id: 'sess-1', frame: 10, frameCount: 10, bytes: 46, chunks: 4, dest: DEST });
  const out = await h.promise;
  assert.equal(out.state, 'done');
  assert.equal(h.session(), 'sess-1');
  assert.equal(out.result.bytes, 46);
  assert.equal(h.io.closes, 0);
});

test('a report read from the relay and the same report as an event apply once', async () => {
  const h = awaiterHarness({ startTimeoutMs: 5000 });
  const snap = { seq: 1, jobId: 'j', status: 'rendering', id: 'sess-1', frame: 4, frameCount: 10, bytes: 0, chunks: 0, dest: DEST };
  h.io.publish(snap);
  h.io.deliver(EVENT_JOB, snap);
  await new Promise((r) => setTimeout(r, 300)); // at least one relay read
  assert.equal(h.store.value.frame, 4);
  h.io.deliver(EVENT_JOB, { ...snap, seq: 1, frame: 99 }); // an old report arriving late is ignored
  assert.equal(h.store.value.frame, 4);
  h.io.publish({ seq: 2, jobId: 'j', status: 'cancelled', id: 'sess-1' });
  const out = await h.promise;
  assert.equal(out.state, 'cancelled');
});

test('a failed relay read fails the job; it is not retried forever', async () => {
  const h = awaiterHarness({ startTimeoutMs: 5000 });
  h.io.relayFail = new Error('relay gone');
  const out = await h.promise;
  assert.equal(out.state, 'error');
  assert.match(out.error.message, /could not be read: relay gone/);
});

test('a Cancel in the first window is requested through the relay as well as by event', async () => {
  const h = awaiterHarness({ startTimeoutMs: 5000 });
  h.io.deliver(EVENT_JOB, { seq: 1, jobId: 'j', status: 'rendering', id: 'sess-1', frame: 1 });
  h.controller.abort();
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(await h.io.cancelRequested('j'), true, 'the cancel reached the relay');
  h.io.publish({ seq: 2, jobId: 'j', status: 'cancelled', id: 'sess-1' });
  const out = await h.promise;
  assert.equal(out.state, 'cancelled');
});

test('a Cancel that cannot reach the export window through the relay fails the job', async () => {
  const h = awaiterHarness({ startTimeoutMs: 5000 });
  h.io.deliver(EVENT_JOB, { seq: 1, jobId: 'j', status: 'rendering', id: 'sess-1', frame: 1 });
  h.io.relayFail = new Error('no relay');
  h.controller.abort();
  const out = await h.promise;
  assert.equal(out.state, 'error');
  assert.match(out.error.message, /cancel did not reach the export window/);
});

// The export window's view: App.svelte shows ONLY the export progress there. The
// shell carries the export-window class, the rule hides every other child of the
// shell, and ExportProgress is mounted in both windows (the export window's own
// store is fed by runInExportWindow).
test('the export window view shows only the progress panel', async () => {
  const { readFileSync } = await import('node:fs');
  const { fileURLToPath } = await import('node:url');
  const src = readFileSync(fileURLToPath(new URL('../../App.svelte', import.meta.url)), 'utf8');
  assert.match(src, /<div class=\{\["shell", \{ "export-window": inExportWindow \}\]\}>/);
  assert.match(src, /:global\(\.shell\.export-window > \*:not\(\.export-job\)\) \{\s*visibility: hidden;/);
  assert.doesNotMatch(src, /\{#if !inExportWindow\}\s*<ExportProgress/);
  assert.match(src, /<ExportProgress \/>/);
});

test('the tiles note travels from the export window to the first window, with the done report', async () => {
  const h = awaiterHarness();
  const store = fakeStore({ status: 'idle', jobId: '' });
  mirrorExportJob(store, { jobId: 'j', emit: (name, data) => h.io.deliver(name, data), gapMs: 0 });
  const note = 'Some map tiles could not be read. Those areas are less sharp.';
  store.set({ status: 'done', jobId: 'j', bytes: 3, chunks: 1, notice: note });
  const out = await h.promise;
  assert.equal(out.state, 'done');
  assert.equal(out.notice, note, 'the first window receives the note with the done report');
  assert.equal(h.store.value.notice, note, 'and shows it in its job');
  assert.equal(h.store.value.status, 'done');
});
