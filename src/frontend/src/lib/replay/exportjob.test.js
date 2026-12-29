// exportjob — the one live "Export video" job: its store states, failure, cancel
// and progress. The job runs the real runVideoExport and runExport; only the save
// dialog, the session transport, the scene, the canvas and the MP4 sink are
// fakes (the same wiring exportHost.test.js uses).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

// exportjob reaches exportHost.js, which reaches sfx.js and services.js (the Wails
// runtime and bindings), so the same module-hook stubs exportHost.test.js uses are
// installed before the dynamic imports.
const stub = (name) => new URL(`../../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const { readRunningRefusal, startVideoExportJob, cancelVideoExport, applyExportProgress, dismissExportJob, exportJob, runInExportWindow, exitExportWindow, cancelJobAtFrame, watchRelayCancel, holdForAnalysis, activeJobs } =
  await import('./exportjob.js');
const { createAnalysisGate } = await import('./analysisGate.js');
const { defaultExportSettings } = await import('./exportSettings.js');
const { readExportWindowRequest, EVENT_JOB, EVENT_CANCEL, EVENT_WINDOW_CLOSED, EVENT_PROGRESS } = await import('./exportwindow.js');
const { exportVideo } = await import('../strings/export.js');

const TICK_RATE = 64;
// Round 1 is ticks 0..127: the default interval at 1x is 60 frames at 30 fps.
const FIXTURE_ROUNDS = [
  { number: 1, startTick: 0, freezeEndTick: 0, endTick: 100 },
  { number: 2, startTick: 128, freezeEndTick: 0, endTick: 200 },
];
const FIXTURE_TICKS = [0, 64, 128, 192, 256];
const FRAME_COUNT = 120; // the default is FHD at 60 fps: 2 s of replay

function settings(over = {}) {
  const s = defaultExportSettings({ rounds: FIXTURE_ROUNDS });
  return { ...s, interval: { startRound: 1, endRound: 1 }, skipFreeze: false, ...over };
}

function replayFixture() {
  return {
    matchId: 'm1',
    tickRate: TICK_RATE,
    data: { ticks: FIXTURE_TICKS },
    players: [],
    rounds: FIXTURE_ROUNDS,
    viewInputs: { rounds: [], world: null, pack: null },
    cueInputs: {},
    getBuffer: () => undefined,
    prepareAudio: async () => ({ sounds: {} }),
    fetchVoicePCM: null,
    theme: null,
  };
}

// The transport records every call; finish can be made to refuse.
function fakeTransport(log, { failFinish = false } = {}) {
  let n = 0;
  return {
    start: async () => {
      log.push('start');
      n += 1;
      return `sess-${n}`;
    },
    chunk: async (id, index) => {
      log.push(`chunk:${index}`);
    },
    finish: async (id, dest) => {
      log.push('finish');
      if (failFinish) throw new Error('finish refused');
      return { path: dest, bytes: 3 };
    },
    cancel: async (id) => {
      log.push(`cancel:${id}`);
    },
  };
}

// The scene's renderer records each frame tick. hooks.onRender(n) runs after the
// n-th renderFrame call (1-based) and may throw, cancel, or report progress.
function fakeScene({ throwAtRender = -1, onRender = null } = {}) {
  const renders = [];
  const renderer = {
    prepareFrame() {
      return { tilesReady: Promise.resolve() };
    },
    renderFrame(tick) {
      renders.push(tick);
      if (renders.length === throwAtRender) throw new Error('render exploded');
      if (onRender) onRender(renders.length);
    },
    worldToScreen: (x, y) => ({ x, y }),
    playerPosAt: () => null,
    postPaint: null,
    setPostPaint(fn) {
      renderer.postPaint = fn;
    },
    setFeedFloor() {},
    setChatFloor() {},
  };
  const scene = {
    engine: { setFollow: () => {} },
    start: () => ({ renderer, bullets: [] }),
    destroy() {},
  };
  return { renders, makeScene: () => scene };
}

// Every video frame yields 3 bytes, so the driver streams chunks.
function fakeSinkFactory() {
  return async ({ onData }) => ({
    submitVideo: async (canvas, tsUs, key, signal) => {
      if (signal && signal.aborted) throw Object.assign(new Error('aborted'), { name: 'AbortError' });
      onData(new Uint8Array([1, 2, 3]));
    },
    submitAudio: async () => {},
    flush: async () => {},
    close: () => {},
  });
}

// The job's arguments (startVideoExportJob takes these minus signal, onProgress
// and onSession, which the job wires itself).
function jobArgs(log, { scene = {}, transportOpts = {}, chooseDest = async () => '/tmp/out.mp4' } = {}) {
  const sc = fakeScene(scene);
  return {
    args: {
      settings: settings(),
      replay: replayFixture(),
      chooseDest,
      transport: fakeTransport(log, transportOpts),
      makeScene: sc.makeScene,
      createCanvas: () => ({ width: 0, height: 0 }),
      sinkFactory: fakeSinkFactory(),
    },
    renders: sc.renders,
  };
}

// The store's current value (the store's subscribe calls back at once).
function state() {
  let value;
  exportJob.subscribe((s) => {
    value = s;
  })();
  return value;
}

// The distinct status values the store moves through while fn runs.
function statusTrail() {
  const seen = [state().status];
  const unsub = exportJob.subscribe((s) => {
    if (seen.at(-1) !== s.status) seen.push(s.status);
  });
  return { seen, stop: unsub };
}

test('a job moves saving, rendering, finishing and done on success (the store has no queued state)', async () => {
  dismissExportJob();
  const log = [];
  const { args } = jobArgs(log);
  const trail = statusTrail();
  const job = startVideoExportJob(args);
  const out = await job.promise;
  trail.stop();
  assert.equal(out.state, 'done');
  assert.deepEqual(trail.seen, ['idle', 'saving', 'rendering', 'finishing', 'done']);
  assert.equal(state().status, 'done');
  assert.equal(state().id, 'sess-1');
  assert.equal(state().dest, '/tmp/out.mp4');
  assert.equal(log.filter((e) => e === 'finish').length, 1);
});

test('a job whose render throws moves to error with the message, and the promise resolves with the error', async () => {
  dismissExportJob();
  const log = [];
  const { args } = jobArgs(log, { scene: { throwAtRender: 3 } });
  const job = startVideoExportJob(args);
  const out = await job.promise;
  assert.equal(out.state, 'error');
  assert.equal(out.error.message, 'render exploded');
  assert.equal(state().status, 'error');
  assert.equal(state().error, 'render exploded');
  // The session is cancelled by the driver, never finished.
  assert.ok(log.includes('cancel:sess-1'), log.join(' '));
  assert.ok(!log.includes('finish'));
  // Must-fail: if the job's .catch branch were dropped, the promise would reject
  // and the store would stay on 'rendering' (this await would throw first).
});

test('cancel() on a running job moves it to cancelled and stops further frames', async () => {
  dismissExportJob();
  const log = [];
  let job = null;
  const { args, renders } = jobArgs(log, {
    scene: {
      // Cancel from the 5th frame's render: the next abort check stops the loop.
      onRender: (n) => {
        if (n === 5) job.cancel();
      },
    },
  });
  job = startVideoExportJob(args);
  const out = await job.promise;
  assert.equal(out.state, 'cancelled');
  assert.equal(state().status, 'cancelled');
  // Stops further progress: 5 frames rendered out of 60, progress stopped at frame 4
  // (frame 5's progress report never fires, its submit was aborted).
  assert.equal(renders.length, 5);
  assert.equal(state().frame, 4);
  assert.ok(log.includes('cancel:sess-1'), log.join(' '));
  assert.ok(!log.includes('finish'));
  // Must-fail: a cancel that only sets the status without aborting would render all
  // 60 frames (renders.length check fails). A cancel that wrote 'done' over
  // 'cancelled' would fail the status check.
});

test('cancel() after done is a no-op: the state stays done', async () => {
  dismissExportJob();
  const log = [];
  const { args } = jobArgs(log);
  const trail = statusTrail();
  const job = startVideoExportJob(args);
  const out = await job.promise;
  assert.equal(out.state, 'done');
  job.cancel();
  cancelVideoExport();
  trail.stop();
  assert.equal(state().status, 'done');
  assert.ok(!trail.seen.includes('cancelling'), trail.seen.join(' > '));
  assert.ok(!trail.seen.includes('cancelled'), trail.seen.join(' > '));
  // Must-fail: if cancelVideoExport lost its live guard, a finished job would be
  // patched to 'cancelling' and its dead controller aborted, so the status would
  // not stay 'done' (both checks above fail).
});

test('a progress update is reflected in the job state: frame and count per frame, and session bytes and chunks', async () => {
  dismissExportJob();
  const log = [];
  const snapshots = [];
  const { args } = jobArgs(log, {
    scene: {
      onRender: (n) => {
        if (n !== 10) return;
        // The 9th frame's progress has fired; the store shows it while frame 10 renders.
        snapshots.push({ frame: state().frame, frameCount: state().frameCount, status: state().status });
        // A report for the live session applies; one for another session is ignored.
        applyExportProgress({ id: state().id, jobId: state().jobId, state: 'active', bytes: 4096, chunks: 7, final: false });
        applyExportProgress({ id: 'other-session', jobId: 'other-job', state: 'active', bytes: 1, chunks: 1, final: false });
        snapshots.push({ bytes: state().bytes, chunks: state().chunks });
      },
    },
  });
  const job = startVideoExportJob(args);
  const out = await job.promise;
  assert.equal(out.state, 'done');
  assert.deepEqual(snapshots[0], { frame: 9, frameCount: FRAME_COUNT, status: 'rendering' });
  assert.deepEqual(snapshots[1], { bytes: 4096, chunks: 7 });
  assert.equal(state().frame, FRAME_COUNT);
  assert.equal(state().frameCount, FRAME_COUNT);
  // Must-fail: if the job dropped its onProgress wiring, frame would stay 0 and the
  // first snapshot check fails. If applyExportProgress ignored the session id, the
  // 'other-session' report would overwrite bytes and the second snapshot fails.
});

// A bridge fake for the two-window paths: records the opened route, the emits and
// the closes, and lets a test deliver the other window's events.
function fakeBridge({ openError = null } = {}) {
  const handlers = new Map();
  const b = {
    hashes: [],
    emits: [],
    closes: 0,
    closeSelfCalls: 0,
    published: [], // snapshots the export window published to the relay
    cancelAsked: false, // the relay's cancel request for the job
    cancelRequests: [],
    publish: async (snap) => {
      b.published.push(snap);
    },
    read: async () => ({}),
    requestCancel: async (jobId) => {
      b.cancelRequests.push(jobId);
    },
    cancelRequested: async () => b.cancelAsked,
    open: async (hash) => {
      b.hashes.push(hash);
      if (openError) throw openError;
    },
    close: async () => {
      b.closes += 1;
    },
    closeSelf: async () => {
      b.closeSelfCalls += 1;
    },
    emit: (name, data) => {
      b.emits.push({ name, data });
      return Promise.resolve();
    },
    on: (name, cb) => {
      if (!handlers.has(name)) handlers.set(name, new Set());
      handlers.get(name).add(cb);
      return () => handlers.get(name).delete(cb);
    },
    deliver: (name, data) => {
      for (const cb of handlers.get(name) || []) cb(data);
    },
  };
  return b;
}

// Waits for the job's promise and one more macrotask, so the window close that
// follows the promise has run.
async function settled(promise) {
  const out = await promise;
  await new Promise((r) => setTimeout(r, 0));
  return out;
}

test('the export window cannot open: the job runs in this window, says so, and finishes done', async () => {
  const log = [];
  const { args } = jobArgs(log);
  const bridge = fakeBridge({ openError: new Error('no display') });
  const job = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings() });
  const out = await settled(job.promise);
  assert.equal(out.state, 'done', 'the fallback export finishes');
  assert.equal(bridge.hashes.length, 1, 'the window was attempted once');
  assert.equal(state().status, 'done');
  assert.equal(state().note, exportVideo.jobFallback, 'the panel says the export runs in this window');
  assert.ok(log.includes('start') && log.includes('finish'), 'the export really ran here');
  assert.equal(bridge.emits.length, 0, 'no job events were sent to a window that never opened');
});

test('a read runs: the export window refuses and the export does not fall back to this window', async () => {
  const log = [];
  const { args } = jobArgs(log);
  const refusal = new Error('export-read-running: Counter-Strike 2 data is being read. Wait until it is done before you export a video');
  const bridge = fakeBridge({ openError: refusal });
  const job = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings() });
  const out = await settled(job.promise);
  assert.equal(out.state, 'error', 'the job ends with the refusal');
  assert.equal(state().status, 'error');
  assert.equal(state().error, exportVideo.readRunning, 'the reason is shown in the job');
  assert.equal(log.includes('start'), false, 'no session was started');
  assert.equal(state().note, '', 'no local fallback note');
});

test('readRunningRefusal recognises the code, not the sentence', () => {
  assert.equal(readRunningRefusal(new Error('export-read-running: x')), true);
  assert.equal(readRunningRefusal(new Error('Counter-Strike 2 data is being read.')), false);
  assert.equal(readRunningRefusal(new Error('no display')), false);
  assert.equal(readRunningRefusal('export-read-running: x'), true);
});

test('the export window runs the job: the first window shows its snapshots and resolves done, and leaves the window open', async () => {
  const { args } = jobArgs([]);
  const bridge = fakeBridge();
  const job = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  // The save dialog answered and the route opened, so the window knows the job.
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(bridge.hashes.length, 1);
  const req = readExportWindowRequest(bridge.hashes[0], { isDestination: () => true });
  assert.equal(req.replayId, 'm1');
  assert.equal(req.dest, '/tmp/out.mp4');
  assert.equal(state().jobId, req.jobId, 'the store carries the job id both windows share');
  assert.equal(state().note, '', 'no fallback notice on the window path');
  bridge.deliver(EVENT_JOB, { jobId: req.jobId, status: 'rendering', id: 'sess-9', frame: 4, frameCount: 10, bytes: 7, chunks: 2 });
  assert.equal(state().status, 'rendering');
  assert.equal(state().frame, 4);
  bridge.deliver(EVENT_JOB, { jobId: req.jobId, status: 'done', id: 'sess-9', bytes: 7, chunks: 2 });
  const out = await settled(job.promise);
  assert.equal(out.state, 'done');
  assert.deepEqual(out.result, { bytes: 7, chunks: 2 });
  assert.equal(state().status, 'done');
  assert.equal(bridge.closes, 0, 'the first window leaves the export window open: it shows the result');
});

test('Cancel on the window job sends the cancel to the window and the panel shows cancelling until the window reports', async () => {
  const { args } = jobArgs([]);
  const bridge = fakeBridge();
  const job = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  await new Promise((r) => setTimeout(r, 0));
  const req = readExportWindowRequest(bridge.hashes[0], { isDestination: () => true });
  bridge.deliver(EVENT_JOB, { jobId: req.jobId, status: 'rendering', id: 'sess-9', frame: 1, frameCount: 10 });
  cancelVideoExport();
  assert.equal(state().status, 'cancelling');
  assert.deepEqual(bridge.emits.filter((e) => e.name === EVENT_CANCEL), [{ name: EVENT_CANCEL, data: { jobId: req.jobId } }]);
  bridge.deliver(EVENT_JOB, { jobId: req.jobId, status: 'cancelled', id: 'sess-9' });
  const out = await settled(job.promise);
  assert.equal(out.state, 'cancelled');
  assert.equal(state().status, 'cancelled');
});

// Exports run in parallel: a second window job starts while the first runs, each
// with its own window and job id, and the first is not disturbed. Must-fail: a
// second startVideoExportJob that throws "already running" fails this test.
test('a second export while the window job runs starts too, and the first is not disturbed', async () => {
  const { args } = jobArgs([]);
  const bridge = fakeBridge();
  const first = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  const second = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(bridge.hashes.length, 2, 'each job opens its own window');
  const [a, b] = bridge.hashes.map((h) => readExportWindowRequest(h, { isDestination: () => true }).jobId);
  assert.notEqual(a, b);
  bridge.deliver(EVENT_JOB, { jobId: a, status: 'rendering', id: 'sess-a', frame: 1, frameCount: 10 });
  bridge.deliver(EVENT_JOB, { jobId: b, status: 'error', error: 'stopped for the test' });
  const outB = await settled(second.promise);
  assert.equal(outB.state, 'error');
  bridge.deliver(EVENT_JOB, { jobId: a, status: 'done', id: 'sess-a', bytes: 3, chunks: 1 });
  const outA = await settled(first.promise);
  assert.equal(outA.state, 'done', 'the first job finished on its own, undisturbed by the second');
});

// A job waiting for a budget token reads 'queued' and shows it; the active report
// that follows moves it to rendering. Other jobs' reports do not move it.
test('a queued export reads queued from the Go report, then rendering when its token is granted', async () => {
  const { args } = jobArgs([]);
  const bridge = fakeBridge();
  const job = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  await new Promise((r) => setTimeout(r, 0));
  const req = readExportWindowRequest(bridge.hashes[0], { isDestination: () => true });
  bridge.deliver(EVENT_JOB, { jobId: req.jobId, status: 'saving', id: '' });
  applyExportProgress({ id: 'sess-q', jobId: 'other-job', state: 'queued', bytes: 0, chunks: 0 });
  assert.notEqual(state().status, 'queued', 'a report for another job must not apply');
  applyExportProgress({ id: 'sess-q', jobId: req.jobId, state: 'queued', bytes: 0, chunks: 0 });
  assert.equal(state().status, 'queued');
  assert.match(exportVideo.jobQueued, /free export slot/);
  applyExportProgress({ id: 'sess-q', jobId: req.jobId, state: 'active', bytes: 0, chunks: 0 });
  assert.equal(state().status, 'rendering');
  bridge.deliver(EVENT_JOB, { jobId: req.jobId, status: 'cancelled', id: 'sess-q' });
  await settled(job.promise);
});

test('a window that closes under a started job fails it, with the window-closed message', async () => {
  const { args } = jobArgs([]);
  const bridge = fakeBridge();
  const job = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  await new Promise((r) => setTimeout(r, 0));
  const req = readExportWindowRequest(bridge.hashes[0], { isDestination: () => true });
  bridge.deliver(EVENT_JOB, { jobId: req.jobId, status: 'rendering', id: 's', frame: 1, frameCount: 9 });
  bridge.deliver(EVENT_WINDOW_CLOSED, { jobId: req.jobId });
  const out = await settled(job.promise);
  assert.equal(out.state, 'error');
  assert.match(state().error, /closed before the export finished/);
});

test('a window that closes before it reports a start (the confirmed exit while it loads) ends the job cancelled, not failed', async () => {
  const { args } = jobArgs([]);
  const bridge = fakeBridge();
  const job = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  await new Promise((r) => setTimeout(r, 0));
  const early = readExportWindowRequest(bridge.hashes[0], { isDestination: () => true });
  bridge.deliver(EVENT_WINDOW_CLOSED, { jobId: early.jobId });
  const out = await settled(job.promise);
  assert.equal(out.state, 'cancelled');
  assert.equal(state().status, 'cancelled');
  assert.equal(state().error, '');
});

test('the export window runs the job it was given: it mirrors progress, stays open with the result, and obeys the first window Cancel', async () => {
  const log = [];
  const { args } = jobArgs(log);
  const bridge = fakeBridge();
  const job = runInExportWindow(args, { jobId: 'job-42', dest: '/tmp/out.mp4', io: bridge });
  const out = await settled(job.promise);
  assert.equal(out.state, 'done');
  const finals = bridge.emits.filter((e) => e.name === EVENT_JOB && e.data.status === 'done');
  assert.equal(finals.length, 1, 'the final report reaches the first window once');
  assert.equal(finals[0].data.jobId, 'job-42');
  assert.equal(bridge.closeSelfCalls, 0, 'the export window does not close itself: its panel shows the result');
});

test('a Cancel from the first window stops the export in the export window, which stays open with the cancelled result', async () => {
  const log = [];
  const { args, renders } = jobArgs(log, {
    scene: {
      onRender: (n) => {
        if (n === 2) bridgeRef.deliver(EVENT_CANCEL, { jobId: 'job-7' });
      },
    },
  });
  const bridgeRef = fakeBridge();
  const job = runInExportWindow(args, { jobId: 'job-7', dest: '/tmp/out.mp4', io: bridgeRef });
  const out = await settled(job.promise);
  assert.equal(out.state, 'cancelled');
  assert.equal(renders.length < FRAME_COUNT, true, 'the frame loop stopped early');
  assert.ok(log.some((e) => e.startsWith('cancel:')), 'the session was cancelled');
  assert.equal(bridgeRef.closeSelfCalls, 0);
  const cancelled = bridgeRef.emits.filter((e) => e.name === EVENT_JOB && e.data.status === 'cancelled');
  assert.equal(cancelled.length, 1, 'the cancelled report reaches the first window');
});

test('the export window takes the Go progress events for its session, so the first window sees the bytes written', async () => {
  const { args } = jobArgs([], {
    scene: {
      onRender: (n) => {
        // The Go side reports the session's bytes; the session is 'sess-1' (jobArgs' transport).
        if (n === 2) bridge.deliver(EVENT_PROGRESS, { id: 'sess-1', jobId: 'job-bytes', state: 'active', bytes: 777, chunks: 2, final: false });
      },
    },
  });
  const bridge = fakeBridge();
  const job = runInExportWindow(args, { jobId: 'job-bytes', dest: '/tmp/out.mp4', io: bridge });
  const out = await settled(job.promise);
  assert.equal(out.state, 'done');
  const final = bridge.emits.find((e) => e.name === EVENT_JOB && e.data.status === 'done');
  assert.equal(final.data.bytes, 777, 'the final report carries the bytes the Go side reported');
});

test('a Cancel for another job is ignored by the export window', async () => {
  const { args } = jobArgs([]);
  const bridge = fakeBridge();
  const job = runInExportWindow(args, { jobId: 'mine', dest: '/tmp/out.mp4', io: bridge });
  bridge.deliver(EVENT_CANCEL, { jobId: 'someone-else' });
  const out = await settled(job.promise);
  assert.equal(out.state, 'done');
});

test('cancelJobAtFrame cancels the local job once it has rendered the given frame count (the probe cancel check)', async () => {
  const log = [];
  const { args, renders } = jobArgs(log);
  const off = cancelJobAtFrame(3);
  const job = startVideoExportJob(args);
  const out = await job.promise;
  off();
  assert.equal(out.state, 'cancelled');
  assert.equal(renders.length, 3, 'the frame loop stopped at the requested frame');
  assert.equal(state().status, 'cancelled');
});

// watchRelayCancel: the export window's poll of the relay. The cancel is seen on a
// later poll, and only once, and stopping the poll ends it.
test('watchRelayCancel calls onCancel once when the relay carries a cancel request, and stops when told', async () => {
  const bridge = fakeBridge();
  let calls = 0;
  const stop = watchRelayCancel(bridge, 'job-r', () => {
    calls += 1;
  }, 10);
  await new Promise((r) => setTimeout(r, 35));
  assert.equal(calls, 0, 'no cancel is requested yet');
  bridge.cancelAsked = true;
  await new Promise((r) => setTimeout(r, 60));
  assert.equal(calls, 1, 'the request is seen once');
  stop();
});

test('holdForAnalysis on a settled gate resolves true at once and leaves the job idle', async () => {
  dismissExportJob();
  const gate = createAnalysisGate({ timeoutMs: 5000, warn: () => {} });
  gate.settle();
  assert.equal(await holdForAnalysis(gate), true);
  assert.equal(state().status, 'idle');
});

test('holdForAnalysis shows waiting while the gate is unsettled, then starts when it settles', async () => {
  dismissExportJob();
  const gate = createAnalysisGate({ timeoutMs: 5000, warn: () => {} });
  const trail = statusTrail();
  const held = holdForAnalysis(gate);
  assert.equal(state().status, 'waiting');
  gate.settle();
  assert.equal(await held, true);
  trail.stop();
  assert.deepEqual(trail.seen, ['idle', 'waiting', 'idle']);
  assert.equal(state().status, 'idle');
  // The job is no longer live, so an export can start.
  const log = [];
  const job = startVideoExportJob(jobArgs(log).args);
  assert.equal((await job.promise).state, 'done');
});

test('Cancel during the analysis wait stops it: nothing starts and the job goes idle', async () => {
  dismissExportJob();
  const gate = createAnalysisGate({ timeoutMs: 5000, warn: () => assert.fail('no warning expected') });
  const log = [];
  const held = holdForAnalysis(gate);
  assert.equal(state().status, 'waiting');
  cancelVideoExport();
  assert.equal(await held, false);
  assert.equal(state().status, 'idle');
  // No export ran: the frame loop never saw a start, and a new job can begin.
  assert.deepEqual(log, []);
  const job = startVideoExportJob(jobArgs(log).args);
  assert.equal((await job.promise).state, 'done');
});

// The analysis wait does not refuse while another job runs: both proceed, and each
// is cancelled on its own controller. Must-fail: a hold that throws "already running".
test('holdForAnalysis does not refuse while another job runs', async () => {
  dismissExportJob();
  const log = [];
  const job = startVideoExportJob(jobArgs(log).args);
  const gate = createAnalysisGate({ timeoutMs: 5000, warn: () => {} });
  const held = holdForAnalysis(gate);
  cancelVideoExport();
  assert.equal(await held, false);
  await job.promise;
});

test('the export window waits for the analysis gate, shows waiting, then runs the job', async () => {
  const log = [];
  const { args } = jobArgs(log);
  const bridge = fakeBridge();
  const gate = createAnalysisGate({ timeoutMs: 5000, warn: () => {} });
  const job = runInExportWindow(args, { jobId: 'job-w', dest: '/tmp/out.mp4', io: bridge, gate });
  await new Promise((r) => setTimeout(r, 0));
  assert.ok(bridge.published.some((snap) => snap.status === 'waiting' && snap.jobId === 'job-w'), 'the wait reaches the first window');
  assert.equal(state().dest, '/tmp/out.mp4', 'the panel keeps the output path during the wait');
  assert.equal(log.length, 0, 'nothing renders while the analysis settles');
  gate.settle();
  const out = await settled(job.promise);
  assert.equal(out.state, 'done');
  assert.equal(bridge.closeSelfCalls, 0);
});

test('closing the export window during the analysis wait cancels it: nothing renders, the job ends cancelled', async () => {
  const log = [];
  const { args } = jobArgs(log);
  const bridge = fakeBridge();
  const gate = createAnalysisGate({ timeoutMs: 5000, warn: () => {} });
  const job = runInExportWindow(args, { jobId: 'job-x', dest: '/tmp/out.mp4', io: bridge, gate });
  await new Promise((r) => setTimeout(r, 0));
  await exitExportWindow(bridge);
  const out = await settled(job.promise);
  assert.equal(out.state, 'cancelled');
  assert.equal(log.length, 0, 'no export ran');
  assert.equal(bridge.closes, 1, 'the window closes once the cancelled report has left');
  assert.ok(bridge.published.some((snap) => snap.status === 'cancelled' && snap.jobId === 'job-x'));
});

test('exitExportWindow closes at once when no job runs, and after the report when a job is cancelled', async () => {
  dismissExportJob();
  const bridge = fakeBridge();
  await exitExportWindow(bridge);
  assert.equal(bridge.closes, 1, 'no job: closes without a question');
  const { args } = jobArgs([]);
  const gate = createAnalysisGate({ timeoutMs: 5000, warn: () => {} });
  const running = runInExportWindow(args, { jobId: 'job-e', dest: '/tmp/out.mp4', io: bridge, gate });
  await new Promise((r) => setTimeout(r, 0));
  await exitExportWindow(bridge);
  assert.equal(bridge.closes, 2);
  assert.equal((await settled(running.promise)).state, 'cancelled');
});

// A report that never settles (a hung job) must not keep the window open: the exit
// closes it once the bounded wait has passed.
test('exitExportWindow closes the window after a bounded wait when the job report never settles', async () => {
  dismissExportJob();
  const { args } = jobArgs([]);
  const bridge = fakeBridge();
  const gate = createAnalysisGate({ timeoutMs: 400, warn: () => {} });
  const running = runInExportWindow(args, { jobId: 'job-hung', dest: '/tmp/out.mp4', io: bridge, gate });
  await new Promise((r) => setTimeout(r, 0));
  const started = Date.now();
  await exitExportWindow(bridge, '', { waitMs: 30 });
  assert.equal(bridge.closes, 1, 'the window closes without waiting for the hung report');
  assert.ok(Date.now() - started < 300, 'the wait is bounded');
  await settled(running.promise);
});

// Two jobs in the export windows run at once: a window closing under one job ends
// only that job. The other keeps rendering and finishes on its own reports.
test('two window jobs run at once: a window closed under one leaves the other running to done', async () => {
  const { args } = jobArgs([]);
  const bridge = fakeBridge();
  const a = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  const b = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  await new Promise((r) => setTimeout(r, 0));
  const [ja, jb] = bridge.hashes.map((h) => readExportWindowRequest(h, { isDestination: () => true }).jobId);
  bridge.deliver(EVENT_JOB, { jobId: ja, status: 'rendering', id: 'sess-a', frame: 1, frameCount: 10 });
  bridge.deliver(EVENT_JOB, { jobId: jb, status: 'rendering', id: 'sess-b', frame: 1, frameCount: 10 });
  bridge.deliver(EVENT_WINDOW_CLOSED, { jobId: jb });
  const outB = await settled(b.promise);
  assert.equal(outB.state, 'error', 'the closed window ends its own job, failed (it had started)');
  bridge.deliver(EVENT_JOB, { jobId: ja, status: 'rendering', id: 'sess-a', frame: 5, frameCount: 10 });
  bridge.deliver(EVENT_JOB, { jobId: ja, status: 'done', id: 'sess-a', bytes: 3, chunks: 1 });
  const outA = await settled(a.promise);
  assert.equal(outA.state, 'done', 'the other window job is not affected by the close');
});

// Progress is keyed by job id: a report for a live job other than the one the panel
// shows must not move the shown job's status or bytes.
test('progress reports for another live job do not move the job the panel shows', async () => {
  const { args } = jobArgs([]);
  const bridge = fakeBridge();
  const a = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  const b = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  await new Promise((r) => setTimeout(r, 0));
  const [ja, jb] = bridge.hashes.map((h) => readExportWindowRequest(h, { isDestination: () => true }).jobId);
  bridge.deliver(EVENT_JOB, { jobId: jb, status: 'rendering', id: 'sess-b', frame: 2, frameCount: 10, bytes: 0 });
  const before = state();
  assert.equal(before.jobId, jb, 'the panel shows the most recently started job');
  applyExportProgress({ id: 'sess-a', jobId: ja, state: 'queued', bytes: 777, chunks: 9 });
  applyExportProgress({ id: 'sess-a', jobId: ja, state: 'active', bytes: 888, chunks: 9 });
  assert.equal(state().jobId, jb);
  assert.equal(state().status, 'rendering', 'a queued report for another job does not queue the shown job');
  assert.equal(state().bytes, before.bytes, 'the bytes stay the shown job\'s own');
  bridge.deliver(EVENT_JOB, { jobId: ja, status: 'cancelled', id: 'sess-a' });
  bridge.deliver(EVENT_JOB, { jobId: jb, status: 'cancelled', id: 'sess-b' });
  await settled(a.promise);
  await settled(b.promise);
});

// A job that is cancelled before its window reported a start releases its claim: the
// live set empties and the next export starts (no 'already running' refusal).
test('a job cancelled before its window started is released: the live set empties and the next export runs', async () => {
  dismissExportJob();
  const { args } = jobArgs([]);
  const bridge = fakeBridge();
  const first = startVideoExportJob(args, { exportWindow: bridge, replayId: 'm1', settings: settings(), startTimeoutMs: 5000 });
  await new Promise((r) => setTimeout(r, 0));
  const req = readExportWindowRequest(bridge.hashes[0], { isDestination: () => true });
  let ids = null;
  const unsub = activeJobs.subscribe((v) => (ids = v));
  assert.deepEqual(ids, [req.jobId], 'the waiting job holds its claim');
  bridge.deliver(EVENT_WINDOW_CLOSED, { jobId: req.jobId });
  assert.equal((await settled(first.promise)).state, 'cancelled');
  assert.deepEqual(ids, [], 'the cancelled job released its claim');
  unsub();
  const log = [];
  const next = startVideoExportJob(jobArgs(log).args);
  const out = await next.promise;
  assert.equal(out.state, 'done', 'the next export starts: no already-running refusal');
  assert.equal(state().status, 'done');
});
