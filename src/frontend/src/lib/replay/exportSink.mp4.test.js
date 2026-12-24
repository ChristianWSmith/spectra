// exportSink.mp4 — codec choice, encoder configuration and the MP4 output of the
// default sink. Node has no WebCodecs, so VideoEncoder / AudioEncoder are fakes
// that record their configure() calls and emit chunks with decoderConfig the way
// the browser does. The codec string is checked against the avcC the muxer
// writes, so a codec string and its container bytes must agree.

import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  createMp4Sink,
  ENCODE_QUEUE_CAP,
  h264Candidates,
  H264_HIGH_41,
  H264_HIGH_42,
  H264_HIGH_51,
  H264_HIGH_52,
  H264_HIGH_6,
  H264_HIGH_61,
  H264_HIGH_62,
  H264_BASELINE,
  AAC_CODEC,
} from './exportSink.mp4.js';
import {
  bitrateFor,
  encoderLatencyMode,
  EXPORT_BITRATES,
  EXPORT_ENCODER_QUALITIES,
  defaultExportSettings,
} from './exportSettings.js';

// The WebCodecs chunk classes the MP4 writer reads (see exportMuxerMp4.test.js).
class EncodedVideoChunk {
  constructor({ type, timestamp, duration, data }) {
    Object.assign(this, { type, timestamp, duration });
    this.data = data;
    this.byteLength = data.length;
  }
  copyTo(dst) {
    dst.set(this.data);
  }
}
class EncodedAudioChunk extends EncodedVideoChunk {}
globalThis.EncodedVideoChunk = EncodedVideoChunk;
globalThis.EncodedAudioChunk = EncodedAudioChunk;

const hex2 = (n) => n.toString(16).padStart(2, '0');

// avcCFor(codec) — the avcC record an encoder reports for an avc1.PPCCLL string.
function avcCFor(codec) {
  const profile = parseInt(codec.slice(5, 7), 16);
  const compat = parseInt(codec.slice(7, 9), 16);
  const level = parseInt(codec.slice(9, 11), 16);
  const sps = Uint8Array.from([0x67, profile, compat, level, 0xac, 0xd9, 0x40, 0x78]);
  const pps = Uint8Array.from([0x68, 0xeb, 0xe3, 0xcb]);
  return Uint8Array.from([1, profile, compat, level, 0xff, 0xe1, 0, sps.length, ...sps, 1, 0, pps.length, ...pps]);
}

// fakeEncoders(opts) — VideoEncoder / AudioEncoder doubles. supportedVideo and
// supportedAudio are the codec strings the "browser" accepts.
function fakeEncoders({ supportedVideo = [H264_HIGH_41, H264_BASELINE], supportedAudio = [AAC_CODEC, 'opus'] } = {}) {
  const log = { videoConfigs: [], audioConfigs: [], videoChecks: [], audioChecks: [], frames: [], blocks: [] };
  class VideoEncoder {
    static async isConfigSupported(cfg) {
      log.videoChecks.push(cfg);
      return { supported: supportedVideo.includes(cfg.codec), config: cfg };
    }
    constructor(init) {
      this.init = init;
      this.state = 'configured';
      this.encodeQueueSize = 0;
    }
    configure(cfg) {
      log.videoConfigs.push(cfg);
      this.cfg = cfg;
    }
    encode(frame, opts) {
      log.frames.push({ keyFrame: opts.keyFrame });
      const key = opts.keyFrame === true;
      const body = new Uint8Array(4 + 33);
      new DataView(body.buffer).setUint32(0, 33);
      body[4] = key ? 0x65 : 0x41;
      const meta = log.frames.length === 1 ? { decoderConfig: { codec: this.cfg.codec, codedWidth: this.cfg.width, codedHeight: this.cfg.height, description: avcCFor(this.cfg.codec) } } : undefined;
      this.init.output(new EncodedVideoChunk({ type: key ? 'key' : 'delta', timestamp: frame.timestamp, duration: frame.duration, data: body }), meta);
    }
    async flush() {}
    close() {
      this.state = 'closed';
    }
  }
  class AudioEncoder {
    static async isConfigSupported(cfg) {
      log.audioChecks.push(cfg);
      return { supported: supportedAudio.includes(cfg.codec), config: cfg };
    }
    constructor(init) {
      this.init = init;
      this.state = 'configured';
      this.encodeQueueSize = 0;
    }
    configure(cfg) {
      log.audioConfigs.push(cfg);
      this.cfg = cfg;
    }
    encode(block) {
      log.blocks.push(block);
      const meta = log.blocks.length === 1 ? { decoderConfig: { codec: this.cfg.codec, numberOfChannels: this.cfg.numberOfChannels, sampleRate: this.cfg.sampleRate, description: Uint8Array.from([0x11, 0x90]) } } : undefined;
      this.init.output(new EncodedAudioChunk({ type: 'key', timestamp: block.timestamp, duration: 21_333, data: new Uint8Array(32).fill(0x21) }), meta);
    }
    async flush() {}
    close() {
      this.state = 'closed';
    }
  }
  class VideoFrame {
    constructor(source, init) {
      this.timestamp = init.timestamp;
      this.duration = init.duration;
    }
    close() {}
  }
  class AudioData {
    constructor(init) {
      this.timestamp = init.timestamp;
      this.close = () => {};
    }
    close() {}
  }
  return { encoders: { VideoEncoder, AudioEncoder, VideoFrame, AudioData }, log };
}

const BASE = { width: 1920, height: 1080, fps: 30, videoBitrate: 6_220_800, latencyMode: 'quality' };

test('h264Candidates: High 4.1 covers 1080p30 and 720p60; 1080p60 needs High 4.2; Baseline is the fallback at 1080p and below, 60 fps or less', () => {
  assert.deepEqual(h264Candidates(1920, 1080, 30), [H264_HIGH_41, H264_BASELINE]);
  assert.equal(H264_HIGH_41, 'avc1.640029');
  assert.deepEqual(h264Candidates(1280, 720, 60), [H264_HIGH_41, H264_BASELINE]);
  assert.deepEqual(h264Candidates(1920, 1080, 60), [H264_HIGH_42, H264_BASELINE]);
  assert.deepEqual(h264Candidates(720, 480, 60), [H264_HIGH_41, H264_BASELINE]);
  assert.equal(H264_HIGH_42, 'avc1.64002A');
  assert.equal(H264_BASELINE, 'avc1.42E01F');
});

test('h264Candidates: each size and fps asks for the lowest High level that carries it (no Baseline above 1080p or 60 fps)', () => {
  const cases = [
    // [width, height, fps, expected High codec, Baseline offered]
    [720, 480, 30, 'avc1.640029', true],
    [720, 480, 90, 'avc1.640029', false],
    [1280, 720, 90, 'avc1.64002A', false],
    [1920, 1080, 90, 'avc1.640034', false], // 734400 MBPS: above 5.1 (589824)
    [2560, 1440, 30, 'avc1.640033', false], // 14400 MBs: 5.1 is the lowest that carries the frame
    [2560, 1440, 60, 'avc1.640034', false], // 864000 MBPS: 5.2
    [3840, 2160, 30, 'avc1.640034', false], // 972000 MBPS: 5.2
    [3840, 2160, 60, 'avc1.64003C', false], // 1944000 MBPS: 6.0
    [7680, 4320, 30, 'avc1.64003D', false], // 3888000 MBPS: 6.1
    [7680, 4320, 60, 'avc1.64003E', false], // 7776000 MBPS: 6.2
  ];
  for (const [w, h, fps, high, baseline] of cases) {
    const want = baseline ? [high, H264_BASELINE] : [high];
    assert.deepEqual(h264Candidates(w, h, fps), want, `${w}x${h}@${fps}`);
  }
  assert.equal(H264_HIGH_51, 'avc1.640033');
  assert.equal(H264_HIGH_52, 'avc1.640034');
  assert.equal(H264_HIGH_6, 'avc1.64003C');
  assert.equal(H264_HIGH_61, 'avc1.64003D');
  assert.equal(H264_HIGH_62, 'avc1.64003E');
});

test('h264Candidates: no Baseline at 1440p and above (Baseline 3.1 cannot carry those sizes)', () => {
  for (const [w, h] of [[2560, 1440], [3840, 2160], [7680, 4320]]) {
    for (const fps of [30, 60]) {
      assert.equal(h264Candidates(w, h, fps).includes(H264_BASELINE), false, `${w}x${h}@${fps}`);
      assert.equal(h264Candidates(w, h, fps).length, 1, `${w}x${h}@${fps}: one High candidate`);
    }
  }
  assert.equal(h264Candidates(1920, 1080, 90).includes(H264_BASELINE), false, '1080p90 gets no Baseline');
});

test('h264Candidates: a size beyond every listed level gets no High candidate', () => {
  assert.deepEqual(h264Candidates(15360, 8640, 60), []);
});

test('default sink: H.264 High 4.1 and AAC are chosen, with avc format avc and the settings bitrate and latency', async () => {
  const { encoders, log } = fakeEncoders();
  const sink = await createMp4Sink({ ...BASE, audio: { sampleRate: 48000, channels: 2 }, onData() {}, encoders });
  assert.equal(sink.container, 'mp4');
  assert.equal(sink.codec, 'h264');
  assert.equal(sink.videoCodec, 'avc1.640029');
  assert.equal(sink.audioCodec, 'aac');
  assert.equal(log.videoChecks[0].codec, 'avc1.640029', 'High 4.1 is asked first');
  assert.equal(log.videoConfigs[0].codec, 'avc1.640029');
  assert.deepEqual(log.videoConfigs[0].avc, { format: 'avc' }, 'chunks are length-prefixed with an avcC decoderConfig');
  assert.equal(log.videoConfigs[0].bitrate, 6_220_800);
  assert.equal(log.videoConfigs[0].latencyMode, 'quality');
  assert.equal(log.audioConfigs[0].codec, AAC_CODEC, 'AAC-LC is the audio codec');
  assert.equal(log.audioChecks[0].codec, AAC_CODEC, 'AAC is checked with isConfigSupported before Opus is considered');
  assert.equal(log.audioConfigs.length, 1, 'no Opus encoder when AAC is supported');
});

test('H.264 High is unsupported: the sink falls back to Baseline avc1.42E01F', async () => {
  const { encoders, log } = fakeEncoders({ supportedVideo: [H264_BASELINE] });
  const sink = await createMp4Sink({ ...BASE, fps: 30, onData() {}, encoders });
  assert.equal(sink.videoCodec, 'avc1.42E01F');
  assert.deepEqual(log.videoChecks.map((c) => c.codec), ['avc1.640029', 'avc1.42E01F']);
  assert.equal(log.videoConfigs[0].codec, 'avc1.42E01F');
});

test('1080p60 asks for High 4.2 (avc1.64002A) first, not the 4.1 string', async () => {
  const { encoders, log } = fakeEncoders({ supportedVideo: [H264_HIGH_42, H264_BASELINE] });
  const sink = await createMp4Sink({ ...BASE, fps: 60, onData() {}, encoders });
  assert.equal(sink.videoCodec, 'avc1.64002A');
  assert.equal(log.videoChecks[0].codec, 'avc1.64002A');
});

test('a size no H.264 level carries (8K at 90 fps) rejects with a level message before any encoder is asked', async () => {
  const { encoders, log } = fakeEncoders();
  await assert.rejects(createMp4Sink({ ...BASE, width: 7680, height: 4320, fps: 90, onData() {}, encoders }), /no H\.264 level carries 7680x4320 at 90 fps/);
  assert.equal(log.videoChecks.length, 0);
});

test('no H.264 encoder at all: the sink rejects before any frame, with a message the driver surfaces', async () => {
  const { encoders } = fakeEncoders({ supportedVideo: [] });
  await assert.rejects(createMp4Sink({ ...BASE, onData() {}, encoders }), /no H\.264 video encoder/);
});

test('AAC unsupported: the sink uses Opus, and reports audioCodec opus', async () => {
  const { encoders, log } = fakeEncoders({ supportedAudio: ['opus'] });
  const sink = await createMp4Sink({ ...BASE, audio: { sampleRate: 48000, channels: 2 }, onData() {}, encoders });
  assert.equal(sink.audioCodec, 'opus');
  assert.deepEqual(log.audioChecks.map((c) => c.codec), [AAC_CODEC, 'opus']);
  assert.equal(log.audioConfigs[0].codec, 'opus');
});

test('neither AAC nor Opus: the sink rejects', async () => {
  const { encoders } = fakeEncoders({ supportedAudio: [] });
  await assert.rejects(
    createMp4Sink({ ...BASE, audio: { sampleRate: 48000, channels: 2 }, onData() {}, encoders }),
    /no audio encoder \(AAC or Opus\)/,
  );
});

test('no audio: no audio encoder is created and the sink has no audio codec', async () => {
  const { encoders, log } = fakeEncoders();
  const sink = await createMp4Sink({ ...BASE, onData() {}, encoders });
  assert.equal(sink.audioCodec, null);
  assert.equal(log.audioConfigs.length, 0);
  await assert.rejects(sink.submitAudio([new Float32Array(4), new Float32Array(4)], 0), /no audio track/);
});

test('popup options reach the encoder config: every bitrate and encoder-quality choice maps to the configured bitrate and latencyMode', async () => {
  const s0 = defaultExportSettings();
  for (const bitrate of EXPORT_BITRATES) {
    for (const encoderQuality of EXPORT_ENCODER_QUALITIES) {
      const settings = { ...s0, bitrate, encoderQuality, resolution: 'hd', fps: 60 };
      const { encoders, log } = fakeEncoders();
      await createMp4Sink({
        width: 1280,
        height: 720,
        fps: 60,
        videoBitrate: bitrateFor(settings, 1280, 720, 60),
        latencyMode: encoderLatencyMode(settings),
        onData() {},
        encoders,
      });
      const cfg = log.videoConfigs[0];
      assert.equal(cfg.bitrate, bitrateFor(settings, 1280, 720, 60), `${bitrate}`);
      assert.equal(cfg.latencyMode, encoderLatencyMode(settings), `${encoderQuality}`);
      assert.equal(cfg.framerate, 60);
    }
  }
});

test('the MP4 bytes: the file is an H.264 MP4 whose avcC profile and level match the chosen codec string', async () => {
  for (const [supported, expected] of [
    [[H264_HIGH_41, H264_BASELINE], { profile: 0x64, level: 0x29 }],
    [[H264_BASELINE], { profile: 0x42, level: 0x1f }],
  ]) {
    const { encoders } = fakeEncoders({ supportedVideo: supported });
    const parts = [];
    const sink = await createMp4Sink({ ...BASE, audio: { sampleRate: 48000, channels: 2 }, onData: (b) => parts.push(new Uint8Array(b)), encoders });
    for (let i = 0; i < 3; i++) await sink.submitVideo({}, i * 33_333, i === 0, undefined);
    for (let i = 0; i < 2; i++) await sink.submitAudio([new Float32Array(960), new Float32Array(960)], i * 20_000, undefined);
    await sink.flush();
    sink.close();
    const total = parts.reduce((n, p) => n + p.length, 0);
    const out = new Uint8Array(total);
    let o = 0;
    for (const p of parts) {
      out.set(p, o);
      o += p.length;
    }
    const text = (n) => Buffer.from(out).indexOf(n);
    assert.ok(text('ftyp') > -1 && text('moov') > -1 && text('moof') > -1, 'MP4 boxes present');
    const c = text('avcC');
    assert.ok(c > -1, 'avcC present');
    assert.equal(out[c + 4 + 1], expected.profile, `profile ${sink.videoCodec}`);
    assert.equal(out[c + 4 + 3], expected.level, `level ${sink.videoCodec}`);
    assert.ok(text('mp4a') > -1, 'AAC sample entry present');
    const v = `avc1.${hex2(out[c + 5])}${hex2(out[c + 6])}${hex2(out[c + 7])}`.toUpperCase();
    assert.equal(v, sink.videoCodec.toUpperCase(), 'the avcC reproduces the codec string');
  }
});

test('the sink refuses bad settings before touching an encoder', async () => {
  const { encoders, log } = fakeEncoders();
  await assert.rejects(createMp4Sink({ ...BASE, width: 0, onData() {}, encoders }), RangeError);
  await assert.rejects(createMp4Sink({ ...BASE, videoBitrate: 0, onData() {}, encoders }), RangeError);
  await assert.rejects(createMp4Sink({ ...BASE, latencyMode: 'fast', onData() {}, encoders }), RangeError);
  await assert.rejects(createMp4Sink({ ...BASE, onData: undefined, encoders }), RangeError);
  assert.equal(log.videoChecks.length, 0);
});

// Backpressure: the browser finishes a frame later, so the fake encoder holds
// the frame in its queue until a timer fires. The sink must wait on 'dequeue'
// rather than let the queue grow past ENCODE_QUEUE_CAP.
test('backpressure: the encode queue never exceeds ENCODE_QUEUE_CAP and every frame comes out', async () => {
  let maxQueue = 0;
  let encoded = 0;
  class SlowVideoEncoder {
    static async isConfigSupported(cfg) {
      return { supported: true, config: cfg };
    }
    constructor(init) {
      this.init = init;
      this.encodeQueueSize = 0;
      this.ondequeue = null;
    }
    configure(cfg) {
      this.cfg = cfg;
    }
    encode(frame, opts) {
      this.encodeQueueSize += 1;
      maxQueue = Math.max(maxQueue, this.encodeQueueSize);
      const key = opts.keyFrame === true;
      const first = encoded === 0;
      setTimeout(() => {
        this.encodeQueueSize -= 1;
        encoded += 1;
        const body = new Uint8Array(4 + 33);
        new DataView(body.buffer).setUint32(0, 33);
        body[4] = key ? 0x65 : 0x41;
        const meta = first
          ? { decoderConfig: { codec: this.cfg.codec, codedWidth: this.cfg.width, codedHeight: this.cfg.height, description: avcCFor(this.cfg.codec) } }
          : undefined;
        this.init.output(new EncodedVideoChunk({ type: key ? 'key' : 'delta', timestamp: frame.timestamp, duration: frame.duration, data: body }), meta);
        if (this.ondequeue) this.ondequeue();
      }, 0);
    }
    async flush() {
      while (this.encodeQueueSize > 0) await new Promise((r) => setTimeout(r, 0));
    }
    close() {}
  }
  class FakeVideoFrame {
    constructor(_source, { timestamp, duration }) {
      this.timestamp = timestamp;
      this.duration = duration;
    }
    close() {}
  }
  const sink = await createMp4Sink({
    ...BASE,
    onData() {},
    encoders: { VideoEncoder: SlowVideoEncoder, VideoFrame: FakeVideoFrame },
  });
  for (let i = 0; i < 30; i++) {
    await sink.submitVideo({}, Math.round((i * 1e6) / 30), i === 0);
  }
  await sink.flush();
  sink.close();
  assert.ok(maxQueue <= ENCODE_QUEUE_CAP, `queue reached ${maxQueue}`);
  assert.equal(encoded, 30);
});
