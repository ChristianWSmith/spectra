// exportjob — the one live "Export video" job: its store states, failure, cancel
// and progress. The job runs the real runVideoExport and runExport; only the save
// dialog, the session transport, the scene, the canvas and the WebM/MP4 sink are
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

const { startVideoExportJob, cancelVideoExport, applyExportProgress, dismissExportJob, exportJob } =
  await import('./exportjob.js');
const { defaultExportSettings } = await import('./exportSettings.js');

const TICK_RATE = 64;
// Round 1 is ticks 0..127: the default interval at 1x is 60 frames at 30 fps.
const FIXTURE_ROUNDS = [
  { number: 1, startTick: 0, freezeEndTick: 0, endTick: 100 },
  { number: 2, startTick: 128, freezeEndTick: 0, endTick: 200 },
];
const FIXTURE_TICKS = [0, 64, 128, 192, 256];
const FRAME_COUNT = 60;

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
        applyExportProgress({ id: state().id, state: 'running', bytes: 4096, chunks: 7, final: false });
        applyExportProgress({ id: 'other-session', state: 'running', bytes: 1, chunks: 1, final: false });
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
