// Tests for lib/replay/exportDriver.js.
// Run: node --test src/lib/replay/exportDriver.test.js   (from frontend/)
//
// Fakes stand in for the renderer, the canvas, the transport (Go session), the
// audio source and the WebCodecs encoders. Nothing here touches the DOM, the
// bindings or the network.
import test from 'node:test';
import assert from 'node:assert/strict';

import { planExport, runExport, MAX_CHUNK_BYTES } from './exportDriver.js';
import { frameTick } from './exportPlan.js';
import { createExportClock } from './exportClock.js';

const TR = 64;
const BASE = { startTick: 0, endTick: 640, tickRate: TR, fps: 10, width: 320, height: 240 };

function fakeRenderer(log, { failAt = -1, onFrame = null } = {}) {
  let n = 0;
  return {
    prepareFrame() {
      return { tilesReady: Promise.resolve() };
    },
    renderFrame(tick) {
      if (n === failAt) throw new Error('render exploded');
      log.ticks.push(tick);
      if (onFrame) onFrame(n);
      n += 1;
    },
  };
}

function fakeTransport(log, { failChunkAt = -1 } = {}) {
  let id = 0;
  return {
    async start() {
      log.starts += 1;
      id += 1;
      return `s${id}`;
    },
    async chunk(sid, index, bytes) {
      if (index === failChunkAt) throw new Error('chunk refused');
      log.chunks.push({ sid, index, size: bytes.length });
    },
    async finish(sid, dest) {
      log.finishes.push({ sid, dest });
      return { path: dest, bytes: 1, chunks: log.chunks.length };
    },
    async cancel(sid) {
      log.cancels.push(sid);
    },
  };
}

// fakeSink — stands in for createMp4Sink. emitBytes: bytes per frame via onData.
function fakeSinkFactory(log, { emitBytes = 3, failVideoAt = -1, failFactory = null } = {}) {
  return async (opts) => {
    if (failFactory) throw failFactory;
    log.sinkOpts = opts;
    return {
      async submitVideo(source, timestampUs, keyFrame) {
        const k = log.videoSubmits.length;
        if (k === failVideoAt) throw new Error('encode exploded');
        log.videoSubmits.push({ timestampUs, keyFrame, source });
        if (emitBytes > 0) opts.onData(new Uint8Array(emitBytes).fill(k));
      },
      async submitAudio(planes, timestampUs) {
        log.audioSubmits.push({ timestampUs, samples: planes[0].length });
      },
      async flush() {
        log.flushes += 1;
      },
      close() {
        log.sinkClosed += 1;
      },
    };
  };
}

function newLog() {
  return {
    ticks: [],
    starts: 0,
    chunks: [],
    finishes: [],
    cancels: [],
    videoSubmits: [],
    audioSubmits: [],
    flushes: 0,
    sinkClosed: 0,
    sinkOpts: null,
  };
}

function makeScene(log, opts = {}) {
  const canvas = { id: 'canvas' };
  const plan = planExport(BASE);
  const clock = createExportClock(plan);
  return {
    scene: { renderer: fakeRenderer(log, opts), canvas, clock, audio: opts.audio || null },
    plan,
  };
}

test('planExport rejects missing settings and builds the expected schedule', () => {
  assert.throws(() => planExport(null), RangeError);
  const plan = planExport(BASE);
  // 640 ticks at 64 ticks/s is 10 s; at 10 fps that is 100 frames (6.4 ticks per frame).
  assert.equal(plan.frameCount, 100);
});

test('frames render in plan order, the clock advances, chunks stream in index order, finish moves the file', async () => {
  const log = newLog();
  const { scene, plan } = makeScene(log);
  const transport = fakeTransport(log);
  const out = await runExport({
    settings: BASE,
    scene,
    transport,
    dest: '/out/clip.mp4',
    sinkFactory: fakeSinkFactory(log),
  });

  assert.deepEqual(out.state, 'done');
  assert.deepEqual(log.ticks, Array.from(plan.ticks));
  assert.equal(log.videoSubmits.length, plan.frameCount);
  log.videoSubmits.forEach((s, i) => {
    assert.equal(s.timestampUs, Math.round((i * 1e6) / 10));
    assert.equal(s.keyFrame, i % 20 === 0, 'keyframe every 2 s at 10 fps');
    assert.equal(s.source, scene.canvas);
  });
  assert.equal(scene.clock.frameIndex(), plan.frameCount - 1);
  assert.deepEqual(
    log.chunks.map((c) => c.index),
    log.chunks.map((_, i) => i),
  );
  assert.equal(log.starts, 1);
  assert.equal(log.finishes.length, 1);
  assert.deepEqual(log.finishes[0], { sid: 's1', dest: '/out/clip.mp4' });
  assert.equal(log.cancels.length, 0);
  assert.equal(log.flushes, 1);
  assert.equal(log.sinkClosed, 1);
  assert.equal(log.sinkOpts.fps, 10);
  assert.equal(log.sinkOpts.width, 320);
});

test('onProgress reports every frame', async () => {
  const log = newLog();
  const { scene, plan } = makeScene(log);
  const seen = [];
  await runExport({
    settings: BASE,
    scene,
    transport: fakeTransport(log),
    dest: '/d.mp4',
    sinkFactory: fakeSinkFactory(log),
    onProgress: (p) => seen.push(p.frame),
  });
  assert.equal(seen.length, plan.frameCount);
  assert.equal(seen[seen.length - 1], plan.frameCount);
});

test('chunks larger than the cap are split in order', async () => {
  const log = newLog();
  const { scene } = makeScene(log);
  await runExport({
    settings: { ...BASE, endTick: 64 },
    scene,
    transport: fakeTransport(log),
    dest: '/d.mp4',
    sinkFactory: fakeSinkFactory(log, { emitBytes: MAX_CHUNK_BYTES + 10 }),
  });
  const sizes = log.chunks.map((c) => c.size);
  assert.ok(sizes.every((s) => s <= MAX_CHUNK_BYTES));
  assert.equal(sizes[0], MAX_CHUNK_BYTES);
  assert.deepEqual(
    log.chunks.map((c) => c.index),
    log.chunks.map((_, i) => i),
  );
});

test('a render error cancels the session, leaves no finish, and rejects with the error', async () => {
  const log = newLog();
  const { scene } = makeScene(log, { failAt: 4 });
  await assert.rejects(
    runExport({ settings: BASE, scene, transport: fakeTransport(log), dest: '/d.mp4', sinkFactory: fakeSinkFactory(log) }),
    /render exploded/,
  );
  assert.deepEqual(log.cancels, ['s1']);
  assert.equal(log.finishes.length, 0);
  assert.equal(log.sinkClosed, 1);
});

test('an encode error cancels the session and rejects', async () => {
  const log = newLog();
  const { scene } = makeScene(log);
  await assert.rejects(
    runExport({
      settings: BASE,
      scene,
      transport: fakeTransport(log),
      dest: '/d.mp4',
      sinkFactory: fakeSinkFactory(log, { failVideoAt: 2 }),
    }),
    /encode exploded/,
  );
  assert.deepEqual(log.cancels, ['s1']);
  assert.equal(log.finishes.length, 0);
});

test('a refused chunk cancels the session and rejects', async () => {
  const log = newLog();
  const { scene } = makeScene(log);
  await assert.rejects(
    runExport({
      settings: BASE,
      scene,
      transport: fakeTransport(log, { failChunkAt: 1 }),
      dest: '/d.mp4',
      sinkFactory: fakeSinkFactory(log),
    }),
    /chunk refused/,
  );
  assert.deepEqual(log.cancels, ['s1']);
  assert.equal(log.finishes.length, 0);
});

test('a failed finish cancels the session (never left open)', async () => {
  const log = newLog();
  const { scene } = makeScene(log);
  const transport = fakeTransport(log);
  transport.finish = async () => {
    throw new Error('rename failed');
  };
  await assert.rejects(
    runExport({ settings: BASE, scene, transport, dest: '/d.mp4', sinkFactory: fakeSinkFactory(log) }),
    /rename failed/,
  );
  assert.deepEqual(log.cancels, ['s1']);
});

test('an abort mid-run cancels the session and resolves cancelled, without rendering further', async () => {
  const log = newLog();
  const ctl = new AbortController();
  const { scene } = makeScene(log, {
    onFrame: (n) => {
      if (n === 5) ctl.abort();
    },
  });
  const out = await runExport({
    settings: BASE,
    scene,
    transport: fakeTransport(log),
    dest: '/d.mp4',
    sinkFactory: fakeSinkFactory(log),
    signal: ctl.signal,
  });
  assert.deepEqual(out, { state: 'cancelled' });
  assert.equal(log.ticks.length, 6, 'frames 0..5 rendered, then the loop stopped');
  assert.deepEqual(log.cancels, ['s1']);
  assert.equal(log.finishes.length, 0);
  assert.equal(log.sinkClosed, 1);
});

test('an abort before start does nothing: no session, no sink-side work, cancelled', async () => {
  const log = newLog();
  const ctl = new AbortController();
  ctl.abort();
  const { scene } = makeScene(log);
  const out = await runExport({
    settings: BASE,
    scene,
    transport: fakeTransport(log),
    dest: '/d.mp4',
    sinkFactory: fakeSinkFactory(log),
    signal: ctl.signal,
  });
  assert.deepEqual(out, { state: 'cancelled' });
  assert.equal(log.starts, 0);
  assert.equal(log.cancels.length, 0);
  assert.equal(log.ticks.length, 0);
});

test('an unsupported encoder fails before any session starts', async () => {
  const log = newLog();
  const { scene } = makeScene(log);
  await assert.rejects(
    runExport({
      settings: BASE,
      scene,
      transport: fakeTransport(log),
      dest: '/d.mp4',
      sinkFactory: fakeSinkFactory(log, { failFactory: new Error('no H.264 video encoder') }),
    }),
    /no H\.264 video encoder/,
  );
  assert.equal(log.starts, 0);
  assert.equal(log.cancels.length, 0);
  assert.equal(log.ticks.length, 0);
});

test('audio: blocks of 20 ms cover the whole duration, mapped to game ticks', async () => {
  const log = newLog();
  const audioCalls = [];
  const audio = {
    render: async (req) => {
      audioCalls.push(req);
      return [new Float32Array(req.samples), new Float32Array(req.samples)];
    },
  };
  const { scene, plan } = makeScene(log, { audio });
  await runExport({
    settings: { ...BASE, endTick: 320, audio: true, sampleRate: 48000 },
    scene,
    transport: fakeTransport(log),
    dest: '/d.mp4',
    sinkFactory: fakeSinkFactory(log),
  });
  const built = planExport({ ...BASE, endTick: 320 });
  const total = audioCalls.reduce((a, c) => a + c.samples, 0);
  assert.equal(total, Math.ceil(built.durationSec * 48000));
  assert.ok(audioCalls.every((c) => c.samples <= 960));
  assert.equal(audioCalls[0].fromTick, 0);
  assert.ok(audioCalls[audioCalls.length - 1].toTick >= built.endTick - built.step);
  assert.equal(log.audioSubmits.length, audioCalls.length);
  assert.ok(plan.frameCount > 0);
});

test('audio: the blocks past the last frame keep the tick map monotonic', async () => {
  // Regression: the tail of the audio (past the last video frame) used to map
  // back to the last frame's tick, so a block's toTick could fall below its
  // fromTick, and the offline mixer refused the render.
  const log = newLog();
  const audioCalls = [];
  const audio = {
    render: async (req) => {
      audioCalls.push(req);
      return [new Float32Array(req.samples), new Float32Array(req.samples)];
    },
  };
  const { scene } = makeScene(log, { audio });
  await runExport({
    settings: { ...BASE, endTick: 320, audio: true, sampleRate: 48000 },
    scene,
    transport: fakeTransport(log),
    dest: '/d.mp4',
    sinkFactory: fakeSinkFactory(log),
  });
  assert.ok(audioCalls.length > 0);
  for (let i = 0; i < audioCalls.length; i++) {
    assert.ok(audioCalls[i].toTick >= audioCalls[i].fromTick, `block ${i} runs backwards`);
    if (i > 0) assert.equal(audioCalls[i].fromTick, audioCalls[i - 1].toTick, `block ${i} is not contiguous`);
  }
});

test('audio export without an audio source is refused up front', async () => {
  const log = newLog();
  const { scene } = makeScene(log);
  await assert.rejects(
    runExport({
      settings: { ...BASE, audio: true },
      scene,
      transport: fakeTransport(log),
      dest: '/d.mp4',
      sinkFactory: fakeSinkFactory(log),
    }),
    /scene.audio.render/,
  );
  assert.equal(log.starts, 0);
});

test('a scene clock that is not at frame 0 is refused; missing dest is refused', async () => {
  const log = newLog();
  const { scene } = makeScene(log);
  scene.clock.advance();
  await assert.rejects(
    runExport({ settings: BASE, scene, transport: fakeTransport(log), dest: '/d.mp4', sinkFactory: fakeSinkFactory(log) }),
    RangeError,
  );
  const fresh = makeScene(newLog()).scene;
  await assert.rejects(
    runExport({ settings: BASE, scene: fresh, transport: fakeTransport(newLog()), dest: '', sinkFactory: fakeSinkFactory(log) }),
    /destination/,
  );
});

// ---- the real sink over fake WebCodecs encoders: the encode queue cap ----

class FakeVideoFrame {
  constructor(source, init) {
    this.timestamp = init.timestamp;
    this.closed = false;
  }
  close() {
    this.closed = true;
  }
}

function makeFakeEncoderClass(stats) {
  return class FakeEncoder {
    static async isConfigSupported(cfg) {
      stats.configs.push(cfg);
      return { supported: true, config: cfg };
    }
    constructor(init) {
      this.init = init;
      this.queue = [];
      this.encodeQueueSize = 0;
      this.state = 'unconfigured';
      this.ondequeue = null;
    }
    configure(cfg) {
      this.cfg = cfg;
      this.state = 'configured';
    }
    encode(frame) {
      this.queue.push(frame);
      this.encodeQueueSize = this.queue.length;
      stats.maxQueue = Math.max(stats.maxQueue, this.encodeQueueSize);
      stats.encoded += 1;
      // Output is delivered on a later macrotask, one at a time, then dequeue fires.
      setTimeout(() => {
        const f = this.queue.shift();
        this.encodeQueueSize = this.queue.length;
        this.init.output({
          type: stats.encoded % 10 === 1 ? 'key' : 'delta',
          timestamp: f.timestamp,
          byteLength: 4,
          copyTo(buf) {
            buf.set([1, 2, 3, 4]);
          },
        });
        if (this.ondequeue) this.ondequeue();
      }, 1);
    }
    async flush() {
      while (this.queue.length > 0) await new Promise((r) => setTimeout(r, 1));
    }
    close() {
      this.state = 'closed';
    }
  };
}

test('the driver passes settings.latencyMode to the sink unchanged', async () => {
  const log = newLog();
  const { scene } = makeScene(log);
  await runExport({ settings: { ...BASE, latencyMode: 'realtime' }, scene, transport: fakeTransport(log), dest: '/d.mp4', sinkFactory: fakeSinkFactory(log) });
  assert.equal(log.sinkOpts.latencyMode, 'realtime');
});

test('the driver passes settings.videoBitrate to the sink unchanged', async () => {
  const log = newLog();
  const { scene } = makeScene(log);
  await runExport({ settings: { ...BASE, videoBitrate: 1234567 }, scene, transport: fakeTransport(log), dest: '/d.mp4', sinkFactory: fakeSinkFactory(log) });
  assert.equal(log.sinkOpts.videoBitrate, 1234567);
});


test('a non-mp4 destination is refused before any sink is made or session starts', async () => {
  for (const dest of ['/d.webm', '/d']) {
    const log = newLog();
    const { scene } = makeScene(log);
    await assert.rejects(
      runExport({ settings: BASE, scene, transport: fakeTransport(log), dest, sinkFactory: fakeSinkFactory(log) }),
      /must end in \.mp4/,
    );
    assert.equal(log.starts, 0, `${dest}: no session starts`);
    assert.equal(log.sinkOpts, null, `${dest}: no sink is made`);
    assert.equal(log.ticks.length, 0, `${dest}: no frame is rendered`);
  }
});

test('a cancel ends a tile wait in progress, at once', async () => {
  const log = newLog();
  const ctl = new AbortController();
  const { scene } = makeScene(log, {
    onFrame: (n) => {
      if (n === 2) setTimeout(() => ctl.abort(), 20);
    },
  });
  // From the fourth frame on, its tiles never settle.
  scene.renderer.prepareFrame = () => ({
    tilesReady: log.ticks.length >= 3 ? new Promise(() => {}) : Promise.resolve({ failed: 0 }),
  });
  const started = Date.now();
  const out = await runExport({
    settings: BASE,
    scene,
    transport: fakeTransport(log),
    dest: '/d.mp4',
    sinkFactory: fakeSinkFactory(log),
    signal: ctl.signal,
  });
  assert.deepEqual(out, { state: 'cancelled' });
  assert.ok(Date.now() - started < 2000, 'the wait ended with the cancel');
  assert.deepEqual(log.cancels, ['s1']);
  assert.equal(log.ticks.length, 3);
});

test('a frame whose tiles failed for good marks the export degraded, and a clean one does not', async () => {
  const run = async (failed) => {
    const log = newLog();
    const { scene } = makeScene(log);
    scene.renderer.prepareFrame = () => ({ tilesReady: Promise.resolve({ failed }) });
    return runExport({
      settings: BASE,
      scene,
      transport: fakeTransport(log),
      dest: '/d.mp4',
      sinkFactory: fakeSinkFactory(log),
    });
  };
  assert.equal((await run(0)).degraded, false);
  const out = await run(2);
  assert.equal(out.state, 'done');
  assert.equal(out.degraded, true);
});

// ---- Note holds ----
// BASE: 0..640 at 64 ticks/s and 10 fps (100 game frames). A note at tick 60 holds frames 10..14
// on tick 64 (the frame the replay reaches), so the export has 104 frames.
function holdRenderer(log) {
  return {
    prepareFrame() {
      return { tilesReady: Promise.resolve() };
    },
    renderFrame(tick, note) {
      log.renders.push({ tick, note: note ? note.tick : null });
    },
    async prepareCallout(note) {
      log.callouts.push(note.tick);
    },
  };
}

test('a note hold renders its moment once with the callout, re-encodes the canvas for the rest, and holds the game time', async () => {
  const log = { ...newLog(), renders: [], callouts: [] };
  const notes = [{ tick: 60, commentary: 'x', marks: '[]', images: [] }];
  const canvas = { id: 'canvas' };
  const settings = { ...BASE, callouts: { notes, holdFrames: 5 } };
  const out = await runExport({
    settings,
    scene: { renderer: holdRenderer(log), canvas },
    transport: fakeTransport(log),
    dest: '/d.mp4',
    sinkFactory: fakeSinkFactory(log),
  });
  assert.equal(out.state, 'done');
  assert.equal(log.videoSubmits.length, 104, 'every held frame is encoded');
  assert.deepEqual(log.callouts, [60], 'the callout is painted once, for its note');
  assert.equal(log.renders.length, 100, 'the moment is rendered once, at the first hold frame');
  const held = log.renders.filter((r) => r.note !== null);
  assert.equal(held.length, 1);
  assert.equal(held[0].tick, 64);
  // The hold's frames all carry the same canvas (no render between them).
  assert.ok(log.videoSubmits.slice(10, 15).every((v) => v.source === canvas));
  // Frames after the hold continue the playback from one step on.
  assert.equal(log.renders[log.renders.length - 1].note, null);
});

test('two notes on one frame are held one after the other, each with its own callout', async () => {
  const log = { ...newLog(), renders: [], callouts: [] };
  const notes = [{ tick: 61, commentary: 'second' }, { tick: 60, commentary: 'first' }];
  await runExport({
    settings: { ...BASE, callouts: { notes, holdFrames: 2 } },
    scene: { renderer: holdRenderer(log), canvas: {} },
    transport: fakeTransport(log),
    dest: '/d.mp4',
    sinkFactory: fakeSinkFactory(log),
  });
  assert.equal(log.videoSubmits.length, 103);
  assert.deepEqual(log.callouts, [60, 61]);
  assert.deepEqual(log.renders.filter((r) => r.note !== null).map((r) => r.note), [60, 61]);
});

test('audio during a hold is silence; after it the audio is back on the frames\' ticks', async () => {
  // Each rendered block is filled with its from-tick, so a submitted block shows what it played:
  // zeros for a held moment, the tick it started on otherwise.
  const log = { ...newLog(), renders: [], callouts: [] };
  const audio = {
    render: async (req) => [new Float32Array(req.samples).fill(req.fromTick), new Float32Array(req.samples).fill(req.fromTick)],
  };
  const notes = [{ tick: 60, commentary: '' }];
  const settings = { ...BASE, audio: true, sampleRate: 48000, callouts: { notes, holdFrames: 5 } };
  const plan = planExport(settings);
  const shown = new Map();
  const sinkFactory = async (opts) => {
    const base = fakeSinkFactory(log)(opts);
    return base.then((sink) => ({
      ...sink,
      async submitAudio(planes, timestampUs) {
        shown.set(timestampUs, planes[0][0]);
        return sink.submitAudio(planes, timestampUs);
      },
    }));
  };
  await runExport({
    settings,
    scene: { renderer: holdRenderer(log), canvas: {}, audio },
    transport: fakeTransport(log),
    dest: '/d.mp4',
    sinkFactory,
  });
  // The hold covers 1.0 s .. 1.5 s (frames 10..14): every block that starts in it is silence.
  for (const [ts, v] of shown) {
    if (ts >= 1_000_000 && ts < 1_500_000) assert.equal(v, 0, `block at ${ts} us is silent`);
  }
  // Blocks before the hold play, and the first block after it plays the tick frame 15 shows.
  assert.ok(shown.get(980_000) > 0);
  // The planes are Float32, so the tick carries float32 rounding.
  assert.ok(Math.abs(shown.get(1_500_000) - frameTick(plan, 15)) < 1e-4, 'the audio is back in step with the frames');
  assert.equal(log.audioSubmits.length, Math.ceil((plan.durationSec * 48000) / 960));
});

test('a note outside the export span adds no hold', async () => {
  const log = { ...newLog(), renders: [], callouts: [] };
  await runExport({
    settings: { ...BASE, callouts: { notes: [{ tick: 9999 }], holdFrames: 5 } },
    scene: { renderer: holdRenderer(log), canvas: {} },
    transport: fakeTransport(log),
    dest: '/d.mp4',
    sinkFactory: fakeSinkFactory(log),
  });
  assert.equal(log.videoSubmits.length, 100);
  assert.deepEqual(log.callouts, []);
});
