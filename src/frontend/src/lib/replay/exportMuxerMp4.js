// exportMuxerMp4 — the MP4 writer for "Export video" (H.264 video, AAC or Opus audio).
//
// A thin wrapper over mediabunny. The sink hands it the encoder's
// EncodedVideoChunk / EncodedAudioChunk objects plus the encoder's output
// metadata (meta.decoderConfig carries the avcC / AudioSpecificConfig that the
// first chunk of each track needs).
//
// Output shape: Mp4OutputFormat with fastStart 'fragmented'. The init segment
// (ftyp + moov) is written first and each fragment (moof + mdat) follows, so
// the file never has to be seeked or patched. Fragmented was chosen over
// 'in-memory' (which keeps every chunk until finalize) and 'reserve' (which needs the packet count up front); it is
// the only layout that streams. mediabunny documents fragmented output as
// monotonic, and the StreamTarget's writes are still checked to be strictly
// sequential: a non-sequential write would mean the file cannot be streamed, and
// that is an error rather than a silently corrupt file.
//
// Timestamps are microseconds in and out (mediabunny takes seconds). The first
// chunk of each track is held until every track has one; the earliest of them
// becomes time zero for all tracks, so audio and video stay in sync when the
// driver's first audio block is not at 0. This replaces mp4-muxer's
// firstTimestampBehavior 'cross-track-offset'.

import {
  EncodedAudioPacketSource,
  EncodedPacket,
  EncodedVideoPacketSource,
  Mp4OutputFormat,
  Output,
  StreamTarget,
} from 'mediabunny';

export const MP4_VIDEO_CODEC = 'avc';
export const MP4_AUDIO_CODECS = Object.freeze({ aac: 'aac', opus: 'opus' });

// createSequentialWritable(onData, startPos = 0) → a WritableStream for
// StreamTarget. Every write must start where the previous one ended; anything
// else throws, which mediabunny reports as a failed add/finalize. Positions are
// plain numbers, so the check holds past 4 GiB. startPos exists for the tests.
export function createSequentialWritable(onData, startPos = 0) {
  let expectedPos = startPos;
  return new WritableStream({
    write(chunk) {
      if (chunk.type !== 'write') throw new Error(`mp4 writer: unsupported operation ${chunk.type}`);
      if (chunk.position !== expectedPos) {
        throw new Error(`mp4 muxer wrote at ${chunk.position}, expected ${expectedPos}: the output is not streamable`);
      }
      expectedPos += chunk.data.length;
      onData(chunk.data);
    },
  });
}

// createMp4Muxer(opts) — opts:
//   video: { width, height }                          required (H.264, codec 'avc')
//   audio: { codec: 'aac'|'opus', channels, sampleRate } | null
//   onData(Uint8Array)                                receives the bytes in order
//
// Returns { addVideoChunk(chunk, meta), addAudioChunk(chunk, meta), finalize() }.
// finalize() returns a Promise that resolves once the last fragment is written;
// the muxer cannot be used afterwards.
export function createMp4Muxer({ video, audio = null, onData }) {
  if (typeof onData !== 'function') throw new RangeError('createMp4Muxer needs onData');
  if (!video || !(video.width > 0) || !(video.height > 0)) throw new RangeError('video width and height must be > 0');
  if (audio) {
    if (!MP4_AUDIO_CODECS[audio.codec]) throw new RangeError(`unsupported MP4 audio codec ${audio.codec}`);
    if (!(audio.channels > 0 && audio.sampleRate > 0)) throw new RangeError('audio needs channels > 0 and sampleRate > 0');
  }

  const output = new Output({
    format: new Mp4OutputFormat({ fastStart: 'fragmented' }),
    target: new StreamTarget(createSequentialWritable(onData)),
  });
  const tracks = { video: new EncodedVideoPacketSource(MP4_VIDEO_CODEC) };
  output.addVideoTrack(tracks.video);
  if (audio) {
    tracks.audio = new EncodedAudioPacketSource(audio.codec);
    output.addAudioTrack(tracks.audio);
  }

  // Writes run on one promise chain: mediabunny wants adds in decode order per
  // track, and the encoder callbacks cannot await. The first failure is kept and
  // rethrown by the next call or by finalize().
  let failure = null;
  let tail = output.start().catch((e) => {
    failure = e;
  });
  const queue = (op) => {
    tail = tail
      .then(() => (failure ? undefined : op()))
      .catch((e) => {
        if (!failure) failure = e;
      });
  };

  // Cross-track offset: chunks wait in `held` until every track has delivered
  // one, then the earliest first timestamp (µs) becomes time zero.
  let offsetUs = null;
  const firstUs = {};
  let held = [];
  let finalized = false;

  const send = (track, chunk, meta) => {
    const packet = EncodedPacket.fromEncodedChunk(chunk);
    const shifted = new EncodedPacket(packet.data, packet.type, packet.timestamp - offsetUs / 1e6, packet.duration);
    queue(() => tracks[track].add(shifted, meta));
  };

  const beginAt = () => {
    offsetUs = Math.min(...Object.values(firstUs));
    for (const h of held) send(h.track, h.chunk, h.meta);
    held = [];
  };

  const submit = (track, chunk, meta) => {
    if (failure) throw failure;
    if (finalized) throw new Error('mp4 muxer: already finalized');
    if (offsetUs !== null) {
      send(track, chunk, meta);
      return;
    }
    if (!(track in firstUs)) firstUs[track] = chunk.timestamp;
    held.push({ track, chunk, meta });
    if (Object.keys(firstUs).length === Object.keys(tracks).length) beginAt();
  };

  return {
    addVideoChunk(chunk, meta) {
      submit('video', chunk, meta);
    },
    addAudioChunk(chunk, meta) {
      if (!audio) throw new Error('mp4 muxer: no audio track');
      submit('audio', chunk, meta);
    },
    finalize() {
      if (failure) throw failure;
      if (finalized) throw new Error('mp4 muxer: already finalized');
      finalized = true;
      if (offsetUs === null && held.length > 0) beginAt();
      queue(() => output.finalize());
      return tail.then(() => {
        if (failure) throw failure;
      });
    },
  };
}
