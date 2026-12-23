// Tests for lib/replay/exportDriver.js (and the sink's encode-queue cap).
// Run: node --test src/lib/replay/exportDriver.test.js   (from frontend/)
//
// Fakes stand in for the renderer, the canvas, the transport (Go session), the
// audio source and the WebCodecs encoders. Nothing here touches the DOM, the
// bindings or the network.
import test from 'node:test';
import assert from 'node:assert/strict';

import { planExport, runExport, MAX_CHUNK_BYTES, sinkForContainer } from './exportDriver.js';
import { createExportClock } from './exportClock.js';
import { createWebmSink, ENCODE_QUEUE_CAP } from './exportSink.webm.js';
import { createMp4Sink } from './exportSink.mp4.js';

const TR = 64;
const BASE = { startTick: 0, endTick: 640, tickRate: TR, fps: 10, width: 320, height: 240 };

function fakeRenderer(log, { failAt = -1, onFrame = null } = {}) {
  let n = 0;
  return {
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

// fakeSink — stands in for createWebmSink. emitBytes: bytes per frame via onData.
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
    dest: '/out/clip.webm',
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
  assert.deepEqual(log.finishes[0], { sid: 's1', dest: '/out/clip.webm' });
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
    dest: '/d.webm',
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
    dest: '/d.webm',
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
    runExport({ settings: BASE, scene, transport: fakeTransport(log), dest: '/d.webm', sinkFactory: fakeSinkFactory(log) }),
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
      dest: '/d.webm',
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
      dest: '/d.webm',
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
    runExport({ settings: BASE, scene, transport, dest: '/d.webm', sinkFactory: fakeSinkFactory(log) }),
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
    dest: '/d.webm',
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
    dest: '/d.webm',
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
      dest: '/d.webm',
      sinkFactory: fakeSinkFactory(log, { failFactory: new Error('no WebM video encoder') }),
    }),
    /no WebM video encoder/,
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
    dest: '/d.webm',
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
    dest: '/d.webm',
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
      dest: '/d.webm',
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
    runExport({ settings: BASE, scene, transport: fakeTransport(log), dest: '/d.webm', sinkFactory: fakeSinkFactory(log) }),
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

test('the sink caps the encode queue at ENCODE_QUEUE_CAP and every frame comes out', async () => {
  const stats = { configs: [], maxQueue: 0, encoded: 0 };
  const VideoEncoder = makeFakeEncoderClass(stats);
  const out = [];
  const sink = await createWebmSink({
    width: 320,
    height: 240,
    fps: 30,
    onData: (b) => out.push(b.length),
    encoders: { VideoEncoder, VideoFrame: FakeVideoFrame },
  });
  assert.equal(sink.codec, 'vp9', 'VP9 is picked when supported');
  assert.equal(stats.configs[0].codec, 'vp09.00.10.08');
  for (let i = 0; i < 30; i++) {
    await sink.submitVideo({}, Math.round((i * 1e6) / 30), i === 0);
  }
  await sink.flush();
  sink.close();
  assert.ok(stats.maxQueue <= ENCODE_QUEUE_CAP, `queue reached ${stats.maxQueue}`);
  assert.equal(stats.encoded, 30);
  assert.ok(out.length > 0, 'muxed bytes were emitted');
});

test('the sink sets latencyMode in the VP9 config: quality by default, realtime when given', async () => {
  const stats = { configs: [], maxQueue: 0, encoded: 0 };
  const VideoEncoder = makeFakeEncoderClass(stats);
  const dflt = await createWebmSink({ width: 64, height: 64, fps: 10, onData() {}, encoders: { VideoEncoder, VideoFrame: FakeVideoFrame } });
  dflt.close();
  assert.equal(stats.configs[0].codec, 'vp09.00.10.08');
  assert.equal(stats.configs[0].latencyMode, 'quality');
  const fast = await createWebmSink({ width: 64, height: 64, fps: 10, latencyMode: 'realtime', onData() {}, encoders: { VideoEncoder, VideoFrame: FakeVideoFrame } });
  fast.close();
  assert.equal(stats.configs[1].codec, 'vp09.00.10.08');
  assert.equal(stats.configs[1].latencyMode, 'realtime');
  await assert.rejects(
    createWebmSink({ width: 64, height: 64, fps: 10, latencyMode: 'fast', onData() {}, encoders: { VideoEncoder, VideoFrame: FakeVideoFrame } }),
    /latencyMode/,
  );
});

test('the sink sets latencyMode in the VP8 fallback config too', async () => {
  for (const mode of ['quality', 'realtime']) {
    const stats = { configs: [], maxQueue: 0, encoded: 0 };
    const Base = makeFakeEncoderClass(stats);
    class Vp8Only extends Base {
      static async isConfigSupported(cfg) {
        stats.configs.push(cfg);
        return { supported: cfg.codec === 'vp8' };
      }
    }
    const sink = await createWebmSink({ width: 64, height: 64, fps: 10, latencyMode: mode, onData() {}, encoders: { VideoEncoder: Vp8Only, VideoFrame: FakeVideoFrame } });
    sink.close();
    assert.equal(sink.codec, 'vp8');
    const vp8 = stats.configs.find((c) => c.codec === 'vp8');
    assert.equal(vp8.latencyMode, mode);
  }
});

test('the sink falls back to VP8 when VP9 is unsupported', async () => {
  const stats = { configs: [], maxQueue: 0, encoded: 0 };
  const Base = makeFakeEncoderClass(stats);
  class Vp8Only extends Base {
    static async isConfigSupported(cfg) {
      stats.configs.push(cfg);
      return { supported: cfg.codec === 'vp8' };
    }
  }
  const sink = await createWebmSink({
    width: 64,
    height: 64,
    fps: 10,
    onData() {},
    encoders: { VideoEncoder: Vp8Only, VideoFrame: FakeVideoFrame },
  });
  assert.equal(sink.codec, 'vp8');
  sink.close();
});

test('the sink refuses when no video codec is supported', async () => {
  const stats = { configs: [], maxQueue: 0, encoded: 0 };
  const Base = makeFakeEncoderClass(stats);
  class None extends Base {
    static async isConfigSupported() {
      return { supported: false };
    }
  }
  await assert.rejects(
    createWebmSink({ width: 64, height: 64, fps: 10, onData() {}, encoders: { VideoEncoder: None, VideoFrame: FakeVideoFrame } }),
    /no WebM video encoder/,
  );
});

test('the driver passes settings.latencyMode to the sink unchanged', async () => {
  const log = newLog();
  const { scene } = makeScene(log);
  await runExport({ settings: { ...BASE, latencyMode: 'realtime' }, scene, transport: fakeTransport(log), dest: '/d.webm', sinkFactory: fakeSinkFactory(log) });
  assert.equal(log.sinkOpts.latencyMode, 'realtime');
});

test('the driver passes settings.videoBitrate to the sink unchanged', async () => {
  const log = newLog();
  const { scene } = makeScene(log);
  await runExport({ settings: { ...BASE, videoBitrate: 1234567 }, scene, transport: fakeTransport(log), dest: '/d.webm', sinkFactory: fakeSinkFactory(log) });
  assert.equal(log.sinkOpts.videoBitrate, 1234567);
});

test('sinkForContainer: mp4 (the default and anything unknown) is the H.264 sink; webm stays the VP9 sink', () => {
  assert.equal(sinkForContainer('mp4'), createMp4Sink);
  assert.equal(sinkForContainer(undefined), createMp4Sink);
  assert.equal(sinkForContainer('avi'), createMp4Sink);
  assert.equal(sinkForContainer('webm'), createWebmSink);
});

test('the selected sinks ask their own encoder for their own codecs: H.264 for mp4, VP9 for webm', async () => {
  // The default factory is exercised through the real selector: a container
  // with no injected factory must reach the matching encoder config.
  const seen = [];
  const fakeEncoders = {
    VideoEncoder: class {
      static async isConfigSupported(cfg) {
        seen.push(cfg.codec);
        return { supported: false };
      }
    },
    VideoFrame: FakeVideoFrame,
  };
  for (const container of ['mp4', 'webm']) {
    const sink = sinkForContainer(container);
    await assert.rejects(
      sink({ width: 64, height: 64, fps: 10, videoBitrate: 500000, onData() {}, encoders: fakeEncoders }),
      /no (H\.264|WebM) video encoder/,
    );
  }
  assert.deepEqual(seen.slice(0, 2), ['avc1.640029', 'avc1.42E01F']);
  assert.ok(seen.includes('vp09.00.10.08'), 'the webm path still asks for VP9');
});
