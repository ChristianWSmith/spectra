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
// Video: H.264 High at the level the frame size needs (avc1.640029 = High 4.1
// covers 1920x1080 at 30 fps and 1280x720 at 60; 1920x1080 at 60 needs High 4.2,
// avc1.64002A). Baseline (avc1.42E01F) is the fallback when High is not supported.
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

export const H264_HIGH_41 = 'avc1.640029';
export const H264_HIGH_42 = 'avc1.64002A';
export const H264_BASELINE = 'avc1.42E01F';
export const AAC_CODEC = 'mp4a.40.2';
export const OPUS_CODEC = 'opus';
const AUDIO_BITRATE = 128_000;
// H.264 level 4.1 allows 245760 macroblocks per second (MaxMBPS). Above that
// (1080p60 is 489600) the High profile needs level 4.2.
export const H264_LEVEL_41_MAX_MBPS = 245760;

// h264Candidates(width, height, fps) → the video codec strings to try, in order.
export function h264Candidates(width, height, fps) {
  const mbPerSec = Math.ceil(width / 16) * Math.ceil(height / 16) * fps;
  const high = mbPerSec > H264_LEVEL_41_MAX_MBPS ? H264_HIGH_42 : H264_HIGH_41;
  return [high, H264_BASELINE];
}

// defaultVideoBitrate(width, height, fps) — a starting bitrate in bits per
// second, about 0.1 bit per pixel per frame. A starting point to re-measure for
// H.264, not a tuned value. exportSettings.js scales it by the bitrate choice.
export const VIDEO_BITRATE_FLOOR = 500_000;
export function defaultVideoBitrate(width, height, fps) {
  return Math.max(VIDEO_BITRATE_FLOOR, Math.round(width * height * fps * 0.1));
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
  if (!VideoEncoder || !VideoFrame) throw new Error('export: WebCodecs video is not available in this webview');
  if (audio && !AudioEncoder) throw new Error('export: WebCodecs audio is not available in this webview');

  let pick = null;
  for (const codec of h264Candidates(width, height, fps)) {
    const cfg = { codec, width, height, bitrate: videoBitrate, framerate: fps, latencyMode, avc: { format: 'avc' } };
    const res = await VideoEncoder.isConfigSupported(cfg);
    if (res && res.supported) {
      pick = { codec, config: cfg };
      break;
    }
  }
  if (!pick) throw new Error('export: no H.264 video encoder is supported in this webview');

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
      if (!opusRes || !opusRes.supported) throw new Error('export: no audio encoder (AAC or Opus) is supported in this webview');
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
