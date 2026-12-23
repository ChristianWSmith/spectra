// exportSink.webm — the WebM sink for "Export video".
//
// Owns the WebCodecs encoders (VideoEncoder for VP9 with a VP8 fallback,
// AudioEncoder for Opus) and the in-house muxer (exportMuxer.js). The driver
// hands it canvases and planar audio; it hands back WebM bytes in order through
// onData(Uint8Array). Nothing here knows about the replay, the session or the
// Go side.
//
// Codec choice happens BEFORE the driver starts a session: createWebmSink
// rejects with an Error when neither VP9 nor VP8 (or Opus, when audio is on) is
// supported, so an unsupported webview fails before any frame is rendered.
//
// Backpressure: the encode queue is capped at ENCODE_QUEUE_CAP (the encoder
// spike's condition). submitVideo / submitAudio wait on the encoder's
// 'dequeue' before they enqueue another frame, and never let the queue grow to
// the frame count.
//
// Encoder and frame classes are injectable (encoders option) so the sink runs
// under node --test with fakes; the defaults are the webview globals.

import { createWebmMuxer } from './exportMuxer.js';

export const ENCODE_QUEUE_CAP = 4;
export const VP9_CODEC = 'vp09.00.10.08';
export const VP8_CODEC = 'vp8';
export const OPUS_BITRATE = 128_000;

// defaultVideoBitrate(width, height, fps) — a starting bitrate in bits per
// second, about 0.1 bit per pixel per frame. The spike measured VP9 overshooting
// its target, so this is a starting point to re-measure, not a tuned value.
export const VIDEO_BITRATE_FLOOR = 500_000;
export function defaultVideoBitrate(width, height, fps) {
  return Math.max(VIDEO_BITRATE_FLOOR, Math.round(width * height * fps * 0.1));
}

function abortError() {
  const e = new Error('export cancelled');
  e.name = 'AbortError';
  return e;
}

function requireUint(name, v) {
  if (!Number.isInteger(v) || v <= 0) throw new RangeError(`${name} must be a positive integer (got ${v})`);
  return v;
}

// createWebmSink(opts) — opts:
//   width, height        positive integers (the canvas size the driver draws)
//   fps                  positive number (the video timebase)
//   videoBitrate         bits per second (default defaultVideoBitrate)
//   latencyMode          'quality' | 'realtime' (the VideoEncoder latencyMode;
//                        default 'quality', the encoder's own default)
//   audio                null, or { sampleRate, channels } for an Opus track
//   onData(Uint8Array)   receives the WebM bytes in order
//   encoders             { VideoEncoder, AudioEncoder, VideoFrame, AudioData }
//                        default: the webview globals (tests inject fakes)
//
// Resolves to the sink:
//   { codec: 'vp9'|'vp8', submitVideo(source, timestampUs, keyFrame, signal),
//     submitAudio(planes, timestampUs, signal), flush(), close() }
export async function createWebmSink({
  width,
  height,
  fps,
  videoBitrate = defaultVideoBitrate(width, height, fps),
  latencyMode = 'quality',
  audio = null,
  onData,
  encoders = globalThis,
}) {
  requireUint('width', width);
  requireUint('height', height);
  if (!(fps > 0) || !Number.isFinite(fps)) throw new RangeError(`fps must be a finite number > 0 (got ${fps})`);
  if (typeof onData !== 'function') throw new RangeError('createWebmSink needs onData');
  if (latencyMode !== 'quality' && latencyMode !== 'realtime') throw new RangeError(`latencyMode must be 'quality' or 'realtime' (got ${latencyMode})`);
  const { VideoEncoder, AudioEncoder, VideoFrame, AudioData } = encoders;
  if (!VideoEncoder || !VideoFrame) throw new Error('export: WebCodecs video is not available in this webview');
  if (audio && !AudioEncoder) throw new Error('export: WebCodecs audio is not available in this webview');

  // Pick the video codec: VP9 first, VP8 as the fallback.
  let pick = null;
  for (const cand of [
    { id: 'vp9', codec: VP9_CODEC },
    { id: 'vp8', codec: VP8_CODEC },
  ]) {
    const cfg = { codec: cand.codec, width, height, bitrate: videoBitrate, framerate: fps, latencyMode };
    const res = await VideoEncoder.isConfigSupported(cfg);
    if (res && res.supported) {
      pick = { id: cand.id, config: cfg };
      break;
    }
  }
  if (!pick) throw new Error('export: no WebM video encoder (VP9 or VP8) is supported in this webview');

  let audioConfig = null;
  if (audio) {
    requireUint('audio.sampleRate', audio.sampleRate);
    requireUint('audio.channels', audio.channels);
    audioConfig = { codec: 'opus', sampleRate: audio.sampleRate, numberOfChannels: audio.channels, bitrate: OPUS_BITRATE };
    const res = await AudioEncoder.isConfigSupported(audioConfig);
    if (!res || !res.supported) throw new Error('export: Opus audio encoding is not supported in this webview');
  }

  const muxer = createWebmMuxer({
    video: { codec: pick.id, width, height },
    audio: audio ? { channels: audio.channels, sampleRate: audio.sampleRate } : null,
    onData,
  });

  let failure = null;
  let closed = false;
  // Waiters blocked on an encoder's queue; woken by 'dequeue', an error or close.
  const waiters = [];
  const wake = () => {
    for (const w of waiters.splice(0)) w();
  };

  const videoEncoder = new VideoEncoder({
    output(chunk) {
      const bytes = new Uint8Array(chunk.byteLength);
      chunk.copyTo(bytes);
      muxer.addVideoChunk(bytes, { timestampUs: chunk.timestamp, keyframe: chunk.type === 'key' });
    },
    error(e) {
      failure = e instanceof Error ? e : new Error(String(e));
      wake();
    },
  });
  videoEncoder.ondequeue = wake;
  videoEncoder.configure(pick.config);

  let audioEncoder = null;
  if (audio) {
    audioEncoder = new AudioEncoder({
      output(chunk) {
        const bytes = new Uint8Array(chunk.byteLength);
        chunk.copyTo(bytes);
        muxer.addAudioChunk(bytes, { timestampUs: chunk.timestamp });
      },
      error(e) {
        failure = e instanceof Error ? e : new Error(String(e));
        wake();
      },
    });
    audioEncoder.ondequeue = wake;
    audioEncoder.configure(audioConfig);
  }

  function checkLive() {
    if (failure) throw failure;
    if (closed) throw new Error('export: sink is closed');
  }

  // waitForRoom(encoder, signal) — resolves when the encoder's queue is below
  // the cap. Rejects on abort or on an encoder error.
  async function waitForRoom(encoder, signal) {
    while (encoder.encodeQueueSize >= ENCODE_QUEUE_CAP) {
      checkLive();
      if (signal && signal.aborted) throw abortError();
      await new Promise((resolve) => {
        const done = () => resolve();
        waiters.push(done);
        if (signal) signal.addEventListener('abort', done, { once: true });
      });
    }
    checkLive();
    if (signal && signal.aborted) throw abortError();
  }

  return {
    codec: pick.id,

    // submitVideo(source, timestampUs, keyFrame, signal) — encodes one frame
    // drawn on `source` (a canvas). The VideoFrame is closed after encode().
    async submitVideo(source, timestampUs, keyFrame, signal) {
      checkLive();
      await waitForRoom(videoEncoder, signal);
      const frame = new VideoFrame(source, { timestamp: timestampUs, duration: Math.round(1_000_000 / fps) });
      try {
        videoEncoder.encode(frame, { keyFrame: keyFrame === true });
      } finally {
        frame.close();
      }
    },

    // submitAudio(planes, timestampUs, signal) — encodes one block of planar
    // f32 audio: `planes` is one Float32Array per channel, all the same length.
    async submitAudio(planes, timestampUs, signal) {
      if (!audioEncoder) throw new Error('export: this sink has no audio track');
      checkLive();
      if (!Array.isArray(planes) || planes.length !== audio.channels) {
        throw new RangeError(`audio block needs ${audio.channels} planes`);
      }
      const frames = planes[0].length;
      for (const p of planes) {
        if (p.length !== frames) throw new RangeError('audio planes differ in length');
      }
      await waitForRoom(audioEncoder, signal);
      const data = new Float32Array(frames * audio.channels);
      planes.forEach((p, c) => data.set(p, c * frames));
      const block = new AudioData({
        format: 'f32-planar',
        sampleRate: audio.sampleRate,
        numberOfFrames: frames,
        numberOfChannels: audio.channels,
        timestamp: timestampUs,
        data,
      });
      try {
        audioEncoder.encode(block);
      } finally {
        block.close();
      }
    },

    // flush() drains both encoders, then seals the muxer. After flush the sink
    // only accepts close().
    async flush() {
      checkLive();
      await videoEncoder.flush();
      if (audioEncoder) await audioEncoder.flush();
      checkLive();
      muxer.finalize();
    },

    // close() releases the encoders. Idempotent; safe after an error or abort.
    close() {
      if (closed) return;
      closed = true;
      for (const enc of [videoEncoder, audioEncoder]) {
        if (enc && enc.state !== 'closed') {
          try {
            enc.close();
          } catch {
            // already closed by an error
          }
        }
      }
      wake();
    },
  };
}
