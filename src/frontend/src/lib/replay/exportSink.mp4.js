// exportSink.mp4 — the MP4 sink for "Export video" (the default container).
//
// Owns the WebCodecs encoders (VideoEncoder for H.264, AudioEncoder for AAC with
// an Opus fallback) and the MP4 writer (exportMuxerMp4.js, mediabunny). The
// driver hands it canvases and planar audio; it hands back fragmented MP4 bytes
// in order through onData(Uint8Array). Nothing here knows about the replay, the
// session or the Go side.
//
// Codec choice happens BEFORE the driver starts a session, through
// VideoEncoder.isConfigSupported / AudioEncoder.isConfigSupported. isConfigSupported
// tells us the encoder accepts the config in this webview; it does not promise
// the stream plays in every player (see the report's risks).
//
// Video: H.264 High at the lowest level that carries the frame size and rate
// (h264Candidates: 1080p30 is High 4.1, 1080p60 High 4.2, 1440p30 High 5.1,
// 4K60 High 6, 4K90 High 6.1). Baseline (avc1.42E01F) is the fallback at 1080p
// and below at 60 fps, where the export always offered it; never above that.
// The encoder runs with avc.format 'avc', so its chunks are length-prefixed and
// the decoderConfig carries the avcC record the MP4 writer uses.
//
// Audio: AAC-LC (mp4a.40.2). Opus is used only when AAC is not supported here.
//
// Backpressure: the encode queue is capped at ENCODE_QUEUE_CAP. submitVideo and
// submitAudio wait on the encoder's 'dequeue' before they enqueue another frame,
// and never let the queue grow to the frame count.

import { createMp4Muxer } from './exportMuxerMp4.js';

export const ENCODE_QUEUE_CAP = 4;
// The start error when no H.264 config is supported here. It reaches the export
// window as "Export failed: ..." (the safety net: the window offers only what works).
export const VIDEO_UNSUPPORTED_MESSAGE = "This PC's video encoder cannot make this size at this frame rate. Choose a smaller size or a lower frame rate.";

export const H264_HIGH_41 = 'avc1.640029';
export const H264_HIGH_42 = 'avc1.64002A';
export const H264_HIGH_51 = 'avc1.640033';
export const H264_HIGH_52 = 'avc1.640034';
export const H264_HIGH_6 = 'avc1.64003C';
export const H264_HIGH_61 = 'avc1.64003D';
export const H264_BASELINE = 'avc1.42E01F';
export const AAC_CODEC = 'mp4a.40.2';
export const OPUS_CODEC = 'opus';
const AUDIO_BITRATE = 128_000;
// The High levels the export may ask for, lowest first. maxFs is the frame size
// in macroblocks (16x16) and maxMbps the macroblocks per second, the two limits
// H.264 sets per level (Table A-1 of the spec).
export const H264_HIGH_LEVELS = Object.freeze([
  Object.freeze({ codec: H264_HIGH_41, maxFs: 8192, maxMbps: 245760 }),
  Object.freeze({ codec: H264_HIGH_42, maxFs: 8704, maxMbps: 522240 }),
  Object.freeze({ codec: H264_HIGH_51, maxFs: 36864, maxMbps: 589824 }),
  Object.freeze({ codec: H264_HIGH_52, maxFs: 36864, maxMbps: 983040 }),
  Object.freeze({ codec: H264_HIGH_6, maxFs: 139264, maxMbps: 2073600 }),
  Object.freeze({ codec: H264_HIGH_61, maxFs: 139264, maxMbps: 4177920 }),
]);
// Baseline is offered only for the options the export always had: 1080p and
// below at 60 fps or less. Every larger size or 90 fps gets High only.
const BASELINE_MAX_PIXELS = 1920 * 1080;
const BASELINE_MAX_FPS = 60;

// h264Candidates(width, height, fps) → the video codec strings to try, in order:
// the lowest High level that carries the size and rate, then Baseline when the
// size is 1080p or smaller at 60 fps or less. A size no listed level carries
// gets no High candidate.
export function h264Candidates(width, height, fps) {
  const mbs = Math.ceil(width / 16) * Math.ceil(height / 16);
  const mbPerSec = mbs * fps;
  const high = H264_HIGH_LEVELS.find((l) => mbs <= l.maxFs && mbPerSec <= l.maxMbps);
  const out = high ? [high.codec] : [];
  if (width * height <= BASELINE_MAX_PIXELS && fps <= BASELINE_MAX_FPS) out.push(H264_BASELINE);
  return out;
}

// defaultVideoBitrate(width, height, fps) — a starting bitrate in bits per
// second, about 0.1 bit per pixel per frame. A starting point to re-measure for
// H.264, not a tuned value. exportSettings.js scales it by the bitrate choice.
export const VIDEO_BITRATE_FLOOR = 500_000;
export function defaultVideoBitrate(width, height, fps) {
  return Math.max(VIDEO_BITRATE_FLOOR, Math.round(width * height * fps * 0.1));
}

// pickVideoConfig(opts) — the one place that picks the video config, shared by
// createMp4Sink and the export window's capability check (exportCapability.js),
// so the two never disagree. opts: width, height, fps, videoBitrate, latencyMode,
// encoders. It asks VideoEncoder.isConfigSupported for each h264Candidates codec
// in order and returns { codec, config } for the first the webview supports, or
// null when none is. It encodes nothing. A throwing check rejects.
export async function pickVideoConfig({ width, height, fps, videoBitrate, latencyMode = 'quality', encoders = globalThis }) {
  const { VideoEncoder } = encoders;
  for (const codec of h264Candidates(width, height, fps)) {
    const config = { codec, width, height, bitrate: videoBitrate, framerate: fps, latencyMode, avc: { format: 'avc' } };
    const res = await VideoEncoder.isConfigSupported(config);
    if (res && res.supported) return { codec, config };
  }
  return null;
}

// createMp4Sink(opts) — opts:
//   width, height        positive integers
//   fps                  positive number
//   videoBitrate         bits per second
//   latencyMode          'quality' | 'realtime'
//   audio                null, or { sampleRate, channels }
//   onData(Uint8Array)   receives the MP4 bytes in order
//   encoders             { VideoEncoder, AudioEncoder, VideoFrame, AudioData }
//
// Resolves to { container: 'mp4', codec: 'h264', videoCodec, audioCodec: 'aac'|'opus'|null,
//               submitVideo(source, timestampUs, keyFrame, signal), submitAudio(planes, timestampUs, signal),
//               flush(), close() }
export async function createMp4Sink({
  width,
  height,
  fps,
  videoBitrate,
  latencyMode = 'quality',
  audio = null,
  onData,
  encoders = globalThis,
}) {
  if (!(width > 0) || !Number.isInteger(width)) throw new RangeError(`width must be a positive integer (got ${width})`);
  if (!(height > 0) || !Number.isInteger(height)) throw new RangeError(`height must be a positive integer (got ${height})`);
  if (!(fps > 0) || !Number.isFinite(fps)) throw new RangeError(`fps must be a finite number > 0 (got ${fps})`);
  if (!(videoBitrate > 0)) throw new RangeError(`videoBitrate must be > 0 (got ${videoBitrate})`);
  if (typeof onData !== 'function') throw new RangeError('createMp4Sink needs onData');
  if (latencyMode !== 'quality' && latencyMode !== 'realtime') throw new RangeError(`latencyMode must be 'quality' or 'realtime' (got ${latencyMode})`);
  const { VideoEncoder, AudioEncoder, VideoFrame, AudioData } = encoders;
  if (!VideoEncoder || !VideoFrame) throw new Error('This web view cannot encode video, so the export cannot start.');
  if (audio && !AudioEncoder) throw new Error('This web view cannot encode audio, so the export cannot start.');

  const pick = await pickVideoConfig({ width, height, fps, videoBitrate, latencyMode, encoders });
  if (!pick) throw new Error(VIDEO_UNSUPPORTED_MESSAGE);

  let audioConfig = null;
  let audioCodec = null;
  if (audio) {
    if (!(audio.sampleRate > 0) || !(audio.channels > 0)) throw new RangeError('audio needs sampleRate and channels > 0');
    const aac = { codec: AAC_CODEC, sampleRate: audio.sampleRate, numberOfChannels: audio.channels, bitrate: AUDIO_BITRATE };
    const aacRes = await AudioEncoder.isConfigSupported(aac);
    if (aacRes && aacRes.supported) {
      audioConfig = aac;
      audioCodec = 'aac';
    } else {
      const opus = { codec: OPUS_CODEC, sampleRate: audio.sampleRate, numberOfChannels: audio.channels, bitrate: AUDIO_BITRATE };
      const opusRes = await AudioEncoder.isConfigSupported(opus);
      if (!opusRes || !opusRes.supported) throw new Error('This PC has no audio encoder for the export (AAC or Opus).');
      audioConfig = opus;
      audioCodec = 'opus';
    }
  }

  const muxer = createMp4Muxer({
    video: { width, height },
    audio: audio ? { codec: audioCodec, channels: audio.channels, sampleRate: audio.sampleRate } : null,
    onData,
  });

  let failure = null;
  let closed = false;
  const waiters = [];
  const wake = () => {
    for (const w of waiters.splice(0)) w();
  };

  const videoEncoder = new VideoEncoder({
    output(chunk, meta) {
      muxer.addVideoChunk(chunk, meta);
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
      output(chunk, meta) {
        muxer.addAudioChunk(chunk, meta);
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

  async function waitForRoom(encoder, signal) {
    while (encoder.encodeQueueSize >= ENCODE_QUEUE_CAP) {
      checkLive();
      if (signal && signal.aborted) throw abortError();
      await new Promise((resolve) => {
        waiters.push(() => resolve());
        if (signal) signal.addEventListener('abort', () => resolve(), { once: true });
      });
    }
    checkLive();
    if (signal && signal.aborted) throw abortError();
  }

  return {
    container: 'mp4',
    codec: 'h264',
    videoCodec: pick.codec,
    audioCodec,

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

    async flush() {
      checkLive();
      await videoEncoder.flush();
      if (audioEncoder) await audioEncoder.flush();
      checkLive();
      await muxer.finalize();
    },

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

function abortError() {
  const e = new Error('export cancelled');
  e.name = 'AbortError';
  return e;
}
