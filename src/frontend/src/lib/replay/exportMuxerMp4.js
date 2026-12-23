// exportMuxerMp4 — the MP4 writer for "Export video" (H.264 video, AAC or Opus audio).
//
// A thin wrapper over the mp4-muxer package. The sink hands it the encoder's
// EncodedVideoChunk / EncodedAudioChunk objects plus the encoder's output
// metadata (meta.decoderConfig carries the avcC / AudioSpecificConfig that
// mp4-muxer needs on the first chunk of each track).
//
// Streaming shape: fragmented MP4 (fastStart 'fragmented'). The init segment
// (ftyp + moov) is written first and each fragment (moof + mdat) follows, so
// the file never has to be seeked or patched, which is the same design as the
// WebM muxer. The StreamTarget's writes are checked to be strictly sequential:
// a non-sequential write would mean the file cannot be streamed, and that is
// an error rather than a silently corrupt file.
//
// Timestamps are microseconds in and out (mp4-muxer converts to its timescale).
// firstTimestampBehavior 'cross-track-offset' moves both tracks so the earliest
// chunk starts at 0, keeping audio and video in sync when the driver's first
// audio block is not at 0.

import { Muxer, StreamTarget } from 'mp4-muxer';

export const MP4_VIDEO_CODEC = 'avc';
export const MP4_AUDIO_CODECS = Object.freeze({ aac: 'aac', opus: 'opus' });

// createMp4Muxer(opts) — opts:
//   video: { width, height }                          required (H.264, codec 'avc')
//   audio: { codec: 'aac'|'opus', channels, sampleRate } | null
//   onData(Uint8Array)                                receives the bytes in order
//
// Returns { addVideoChunk(chunk, meta), addAudioChunk(chunk, meta), finalize() }.
// finalize() flushes the last fragment; the muxer cannot be used afterwards.
export function createMp4Muxer({ video, audio = null, onData }) {
  if (typeof onData !== 'function') throw new RangeError('createMp4Muxer needs onData');
  if (!video || !(video.width > 0) || !(video.height > 0)) throw new RangeError('video width and height must be > 0');
  if (audio) {
    if (!MP4_AUDIO_CODECS[audio.codec]) throw new RangeError(`unsupported MP4 audio codec ${audio.codec}`);
    if (!(audio.channels > 0 && audio.sampleRate > 0)) throw new RangeError('audio needs channels > 0 and sampleRate > 0');
  }

  let expectedPos = 0;
  const target = new StreamTarget({
    onData(data, position) {
      if (position !== expectedPos) {
        throw new Error(`mp4 muxer wrote at ${position}, expected ${expectedPos}: the output is not streamable`);
      }
      expectedPos += data.length;
      onData(data);
    },
  });

  const muxer = new Muxer({
    target,
    video: { codec: MP4_VIDEO_CODEC, width: video.width, height: video.height },
    audio: audio ? { codec: audio.codec === 'opus' ? 'opus' : 'aac', numberOfChannels: audio.channels, sampleRate: audio.sampleRate } : undefined,
    fastStart: 'fragmented',
    firstTimestampBehavior: 'cross-track-offset',
  });

  let finalized = false;
  const assertLive = () => {
    if (finalized) throw new Error('mp4 muxer: already finalized');
  };

  return {
    addVideoChunk(chunk, meta) {
      assertLive();
      muxer.addVideoChunk(chunk, meta);
    },
    addAudioChunk(chunk, meta) {
      assertLive();
      if (!audio) throw new Error('mp4 muxer: no audio track');
      muxer.addAudioChunk(chunk, meta);
    },
    finalize() {
      assertLive();
      muxer.finalize();
      finalized = true;
    },
  };
}
