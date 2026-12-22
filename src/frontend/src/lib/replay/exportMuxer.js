// exportMuxer — a minimal, in-house WebM (Matroska/EBML) muxer for "Export video".
//
// The export driver feeds already-encoded VP8/VP9 video and Opus audio chunks
// (WebCodecs EncodedVideoChunk / EncodedAudioChunk payloads). The muxer turns
// them into a WebM byte stream and hands it out in order through onData().
//
// Streaming shape (the file never has to be seeked or patched):
//   - The EBML header, Segment (unknown size), Info and Tracks are emitted
//     once, first.
//   - Clusters are buffered whole and emitted when they close, so each
//     Cluster carries a known size. A cluster opens at a video keyframe once
//     about CLUSTER_MS have passed, or when a block would not fit the signed
//     16-bit relative timecode of the cluster.
//   - Cues are not written (they are optional in Matroska; players seek by
//     scanning clusters). Info.Duration is not written for the same reason.
//
// Timestamps are microseconds on input and milliseconds on disk
// (TimecodeScale 1,000,000 ns). Video and audio blocks may arrive slightly out
// of order with respect to each other; the signed relative timecode allows
// that inside one cluster.
//
// No dependency and no DOM: this module runs in node --test and in the webview.

// Matroska element IDs (the marker bits are part of the ID).
const ID = {
  EBML: 0x1a45dfa3,
  EBMLVersion: 0x4286,
  EBMLReadVersion: 0x42f7,
  EBMLMaxIDLength: 0x42f2,
  EBMLMaxSizeLength: 0x42f3,
  DocType: 0x4282,
  DocTypeVersion: 0x4287,
  DocTypeReadVersion: 0x4285,
  Segment: 0x18538067,
  Info: 0x1549a966,
  TimecodeScale: 0x2ad7b1,
  MuxingApp: 0x4d80,
  WritingApp: 0x5741,
  Tracks: 0x1654ae6b,
  TrackEntry: 0xae,
  TrackNumber: 0xd7,
  TrackUID: 0x73c5,
  TrackType: 0x83,
  FlagLacing: 0x9c,
  CodecID: 0x86,
  CodecPrivate: 0x63a2,
  Video: 0xe0,
  PixelWidth: 0xb0,
  PixelHeight: 0xba,
  Audio: 0xe1,
  SamplingFrequency: 0xb5,
  Channels: 0x9f,
  Cluster: 0x1f43b675,
  Timecode: 0xe7,
  SimpleBlock: 0xa3,
};

export const CLUSTER_MS = 1000;
const TIMECODE_SCALE_NS = 1_000_000;
const INT16_MIN = -32768;
const INT16_MAX = 32767;

export const VIDEO_CODEC_IDS = Object.freeze({ vp8: 'V_VP8', vp9: 'V_VP9' });

// ---------- byte helpers ----------

function concat(parts) {
  let n = 0;
  for (const p of parts) n += p.length;
  const out = new Uint8Array(n);
  let o = 0;
  for (const p of parts) {
    out.set(p, o);
    o += p.length;
  }
  return out;
}

// idBytes(id) — an element ID as its minimal big-endian bytes (IDs keep their marker bits).
function idBytes(id) {
  if (!Number.isInteger(id) || id <= 0) throw new RangeError(`bad EBML id ${id}`);
  const out = [];
  let v = id;
  while (v > 0) {
    out.unshift(v % 256);
    v = Math.floor(v / 256);
  }
  return Uint8Array.from(out);
}

const MAX_SIZE = 2 ** 53 - 2;

// sizeBytes(n) — an EBML data-size vint, minimal length.
function sizeBytes(n) {
  if (!Number.isInteger(n) || n < 0 || n > MAX_SIZE) throw new RangeError(`bad EBML size ${n}`);
  for (let len = 1; len <= 8; len++) {
    const max = 2 ** (7 * len) - 1; // all-ones is reserved for "unknown"
    if (n < max) {
      const out = new Uint8Array(len);
      let v = n;
      for (let i = len - 1; i >= 0; i--) {
        out[i] = v % 256;
        v = Math.floor(v / 256);
      }
      out[0] |= 0x80 >> (len - 1); // length marker
      return out;
    }
  }
  throw new RangeError(`EBML size ${n} too large`);
}

const UNKNOWN_SIZE = Uint8Array.from([0x01, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff]);

// uintBytes(n) — an EBML unsigned integer payload, minimal length (at least one byte).
function uintBytes(n) {
  if (!Number.isInteger(n) || n < 0) throw new RangeError(`bad EBML uint ${n}`);
  const out = [];
  let v = n;
  do {
    out.unshift(v % 256);
    v = Math.floor(v / 256);
  } while (v > 0);
  return Uint8Array.from(out);
}

function element(id, payload) {
  return concat([idBytes(id), sizeBytes(payload.length), payload]);
}

function uintEl(id, n) {
  return element(id, uintBytes(n));
}

function strEl(id, s) {
  const bytes = new TextEncoder().encode(s);
  return element(id, bytes);
}

function floatEl(id, x) {
  const b = new Uint8Array(8);
  new DataView(b.buffer).setFloat64(0, x, false);
  return element(id, b);
}

// opusHead(channels, sampleRate) — the 19-byte OpusHead identification packet
// (RFC 7845 section 5.1), used as the track's CodecPrivate.
export function opusHead(channels, sampleRate) {
  const b = new Uint8Array(19);
  const dv = new DataView(b.buffer);
  b.set(new TextEncoder().encode('OpusHead'), 0);
  b[8] = 1; // version
  b[9] = channels;
  dv.setUint16(10, 312, true); // pre-skip (samples at 48 kHz)
  dv.setUint32(12, sampleRate, true); // input sample rate (informational)
  dv.setInt16(16, 0, true); // output gain
  b[18] = 0; // channel mapping family 0 (mono / stereo)
  return b;
}

// ---------- public API ----------

// createWebmMuxer(opts) — opts:
//   video: { codec: 'vp8' | 'vp9', width, height }        required
//   audio: { channels, sampleRate } | null                optional
//   onData(Uint8Array)                                    receives the bytes in order
//   app:   string                                         MuxingApp/WritingApp, default 'spectra'
//   trackUIDSeed: number                                  deterministic track UIDs for tests
//
// Returns { addVideoChunk(bytes, { timestampUs, keyframe }),
//           addAudioChunk(bytes, { timestampUs }), flush(), finalize() }.
// finalize() closes the open cluster; the muxer cannot be used afterwards.
export function createWebmMuxer({ video, audio = null, onData, app = 'spectra', trackUIDSeed = 0x5ec7 }) {
  if (typeof onData !== 'function') throw new RangeError('createWebmMuxer needs onData');
  if (!video || !VIDEO_CODEC_IDS[video.codec]) throw new RangeError(`unsupported video codec ${video?.codec}`);
  if (!(video.width > 0) || !(video.height > 0)) throw new RangeError('video width and height must be > 0');
  if (audio && !(audio.channels > 0 && audio.sampleRate > 0)) {
    throw new RangeError('audio needs channels > 0 and sampleRate > 0');
  }

  const VIDEO_TRACK = 1;
  const AUDIO_TRACK = 2;

  const videoEntry = element(
    ID.TrackEntry,
    concat([
      uintEl(ID.TrackNumber, VIDEO_TRACK),
      uintEl(ID.TrackUID, trackUIDSeed + 1),
      uintEl(ID.TrackType, 1),
      uintEl(ID.FlagLacing, 0),
      strEl(ID.CodecID, VIDEO_CODEC_IDS[video.codec]),
      element(
        ID.Video,
        concat([uintEl(ID.PixelWidth, video.width), uintEl(ID.PixelHeight, video.height)]),
      ),
    ]),
  );

  const trackParts = [videoEntry];
  if (audio) {
    trackParts.push(
      element(
        ID.TrackEntry,
        concat([
          uintEl(ID.TrackNumber, AUDIO_TRACK),
          uintEl(ID.TrackUID, trackUIDSeed + 2),
          uintEl(ID.TrackType, 2),
          uintEl(ID.FlagLacing, 0),
          strEl(ID.CodecID, 'A_OPUS'),
          element(ID.CodecPrivate, opusHead(audio.channels, audio.sampleRate)),
          element(
            ID.Audio,
            concat([
              floatEl(ID.SamplingFrequency, audio.sampleRate),
              uintEl(ID.Channels, audio.channels),
            ]),
          ),
        ]),
      ),
    );
  }

  const header = concat([
    element(
      ID.EBML,
      concat([
        uintEl(ID.EBMLVersion, 1),
        uintEl(ID.EBMLReadVersion, 1),
        uintEl(ID.EBMLMaxIDLength, 4),
        uintEl(ID.EBMLMaxSizeLength, 8),
        strEl(ID.DocType, 'webm'),
        uintEl(ID.DocTypeVersion, 4),
        uintEl(ID.DocTypeReadVersion, 2),
      ]),
    ),
    // Segment with unknown size: the stream is never patched after the fact.
    concat([idBytes(ID.Segment), UNKNOWN_SIZE]),
    element(
      ID.Info,
      concat([
        uintEl(ID.TimecodeScale, TIMECODE_SCALE_NS),
        strEl(ID.MuxingApp, app),
        strEl(ID.WritingApp, app),
      ]),
    ),
    element(ID.Tracks, concat(trackParts)),
  ]);
  onData(header);

  let finalized = false;
  let open = null; // { tsMs, blocks: Uint8Array[] }

  function closeCluster() {
    if (!open) return;
    const body = concat([uintEl(ID.Timecode, open.tsMs), ...open.blocks]);
    onData(element(ID.Cluster, body));
    open = null;
  }

  function blockPayload(track, rel, keyframe, data) {
    const head = new Uint8Array(4);
    head[0] = 0x80 | track; // track number as a 1-byte vint
    const dv = new DataView(head.buffer);
    dv.setInt16(1, rel, false);
    head[3] = keyframe ? 0x80 : 0x00;
    return concat([head, data]);
  }

  // place(tsMs, forceNew) — returns the open cluster, starting a new one when
  // the block cannot join the current one.
  function place(tsMs, forceNew) {
    if (tsMs < 0) throw new RangeError(`negative timestamp ${tsMs}`);
    if (!open || forceNew) {
      closeCluster();
      open = { tsMs, blocks: [] };
      return open;
    }
    const rel = tsMs - open.tsMs;
    if (rel < INT16_MIN || rel > INT16_MAX) {
      closeCluster();
      open = { tsMs, blocks: [] };
    }
    return open;
  }

  function assertLive() {
    if (finalized) throw new Error('webm muxer: already finalized');
  }

  return {
    addVideoChunk(bytes, { timestampUs, keyframe = false } = {}) {
      assertLive();
      const tsMs = Math.round(timestampUs / 1000);
      const forceNew = keyframe && open !== null && tsMs - open.tsMs >= CLUSTER_MS;
      const c = place(tsMs, forceNew || (keyframe && open === null));
      c.blocks.push(element(ID.SimpleBlock, blockPayload(VIDEO_TRACK, tsMs - c.tsMs, keyframe, bytes)));
    },

    addAudioChunk(bytes, { timestampUs } = {}) {
      assertLive();
      if (!audio) throw new Error('webm muxer: no audio track');
      const tsMs = Math.round(timestampUs / 1000);
      const c = place(tsMs, false);
      c.blocks.push(element(ID.SimpleBlock, blockPayload(AUDIO_TRACK, tsMs - c.tsMs, true, bytes)));
    },

    // flush() emits the open cluster now (the stream stays usable).
    flush() {
      assertLive();
      closeCluster();
    },

    // finalize() emits the open cluster and seals the muxer.
    finalize() {
      assertLive();
      closeCluster();
      finalized = true;
    },
  };
}
