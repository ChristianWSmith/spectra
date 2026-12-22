// Tests for lib/replay/exportMuxer.js: the in-house WebM muxer.
// Run: node --test src/lib/replay/exportMuxer.test.js   (from frontend/)
//
// The structure is checked with a small EBML walker written here (independent
// of the muxer's own encoders): IDs, vint sizes, the Segment's unknown size,
// Info and Tracks contents, and every SimpleBlock's track, timecode, flags and
// payload.
import test from 'node:test';
import assert from 'node:assert/strict';

import { createWebmMuxer, opusHead, CLUSTER_MS } from './exportMuxer.js';

const EBML = 0x1a45dfa3;
const SEGMENT = 0x18538067;
const INFO = 0x1549a966;
const TRACKS = 0x1654ae6b;
const TRACK_ENTRY = 0xae;
const CLUSTER = 0x1f43b675;
const TIMECODE = 0xe7;
const SIMPLE_BLOCK = 0xa3;
const UNKNOWN = -1;

// readId(b, pos) -> { id, len } ; IDs keep their marker bits.
function readId(b, pos) {
  const first = b[pos];
  let len = 0;
  for (let m = 0x80; m > 0; m >>= 1, len++) if (first & m) break;
  len += 1;
  assert.ok(len <= 4, `id length ${len} at ${pos}`);
  let id = 0;
  for (let i = 0; i < len; i++) id = id * 256 + b[pos + i];
  return { id, len };
}

// readSize(b, pos) -> { size, len }; size UNKNOWN (-1) for the all-ones vint.
function readSize(b, pos) {
  const first = b[pos];
  let len = 0;
  for (let m = 0x80; m > 0; m >>= 1, len++) if (first & m) break;
  len += 1;
  let v = first & (0xff >> len);
  let allOnes = v === 0xff >> len;
  for (let i = 1; i < len; i++) {
    v = v * 256 + b[pos + i];
    if (b[pos + i] !== 0xff) allOnes = false;
  }
  return { size: allOnes ? UNKNOWN : v, len };
}

// children(b, start, end) -> [{ id, dataStart, dataEnd }] for elements in range.
function children(b, start, end) {
  const out = [];
  let p = start;
  while (p < end) {
    const { id, len: il } = readId(b, p);
    const { size, len: sl } = readSize(b, p + il);
    const dataStart = p + il + sl;
    // An unknown size (the Segment, by design) runs to the parent's end.
    const dataEnd = size === UNKNOWN ? end : dataStart + size;
    assert.ok(dataEnd <= end, `element ${id.toString(16)} overruns its parent`);
    out.push({ id, dataStart, dataEnd });
    p = dataEnd;
  }
  assert.equal(p, end, 'children must tile the parent exactly');
  return out;
}

function uintOf(b, s, e) {
  let v = 0;
  for (let i = s; i < e; i++) v = v * 256 + b[i];
  return v;
}

function concatAll(parts) {
  const n = parts.reduce((a, p) => a + p.length, 0);
  const out = new Uint8Array(n);
  let o = 0;
  for (const p of parts) {
    out.set(p, o);
    o += p.length;
  }
  return out;
}

function collect() {
  const parts = [];
  return { parts, onData: (d) => parts.push(d.slice()), bytes: () => concatAll(parts) };
}

function parseFile(bytes) {
  const top = children(bytes, 0, bytes.length);
  assert.deepEqual(
    top.map((e) => e.id),
    [EBML, ...top.slice(1).map((e) => e.id)],
    'EBML header comes first',
  );
  const ebml = top[0];
  const ebmlKids = children(bytes, ebml.dataStart, ebml.dataEnd);
  const docType = ebmlKids.find((e) => e.id === 0x4282);
  assert.equal(new TextDecoder().decode(bytes.subarray(docType.dataStart, docType.dataEnd)), 'webm');
  return top;
}

test('EBML header declares a webm doc type and sane versions', () => {
  const c = collect();
  const m = createWebmMuxer({ video: { codec: 'vp9', width: 640, height: 360 }, onData: c.onData });
  m.finalize();
  const bytes = c.bytes();
  const [ebml] = parseFile(bytes);
  const kids = children(bytes, ebml.dataStart, ebml.dataEnd);
  const get = (id) => kids.find((e) => e.id === id);
  assert.equal(uintOf(bytes, get(0x4286).dataStart, get(0x4286).dataEnd), 1); // EBMLVersion
  assert.equal(uintOf(bytes, get(0x4287).dataStart, get(0x4287).dataEnd), 4); // DocTypeVersion
  assert.equal(uintOf(bytes, get(0x4285).dataStart, get(0x4285).dataEnd), 2); // DocTypeReadVersion
});

test('the Segment has an unknown size and Info and Tracks precede any cluster', () => {
  const c = collect();
  const m = createWebmMuxer({
    video: { codec: 'vp9', width: 1280, height: 720 },
    audio: { channels: 2, sampleRate: 48000 },
    onData: c.onData,
  });
  m.addVideoChunk(Uint8Array.from([1, 2, 3]), { timestampUs: 0, keyframe: true });
  m.finalize();
  const bytes = c.bytes();
  const top = parseFile(bytes);
  // The Segment header sits right after EBML: id 4 bytes + 8-byte unknown size.
  const seg = top[1];
  assert.equal(seg.id, SEGMENT);
  assert.equal(readSize(bytes, seg.dataStart - 8).size, UNKNOWN);
  const kids = children(bytes, seg.dataStart, seg.dataEnd);
  assert.deepEqual(
    kids.map((e) => e.id),
    [INFO, TRACKS, CLUSTER],
  );
});

test('Info carries a 1 ms timecode scale', () => {
  const c = collect();
  const m = createWebmMuxer({ video: { codec: 'vp8', width: 16, height: 16 }, onData: c.onData });
  m.finalize();
  const bytes = c.bytes();
  const seg = parseFile(bytes)[1];
  const info = children(bytes, seg.dataStart, seg.dataEnd)[0];
  const scale = children(bytes, info.dataStart, info.dataEnd).find((e) => e.id === 0x2ad7b1);
  assert.equal(uintOf(bytes, scale.dataStart, scale.dataEnd), 1_000_000);
});

test('Tracks: video track VP9 with pixel size, audio track Opus with CodecPrivate', () => {
  const c = collect();
  const m = createWebmMuxer({
    video: { codec: 'vp9', width: 1920, height: 1080 },
    audio: { channels: 2, sampleRate: 48000 },
    onData: c.onData,
  });
  m.finalize();
  const bytes = c.bytes();
  const seg = parseFile(bytes)[1];
  const tracks = children(bytes, seg.dataStart, seg.dataEnd).find((e) => e.id === TRACKS);
  const entries = children(bytes, tracks.dataStart, tracks.dataEnd);
  assert.equal(entries.length, 2);
  assert.ok(entries.every((e) => e.id === TRACK_ENTRY));
  const str = (e, id) => {
    const k = children(bytes, e.dataStart, e.dataEnd).find((x) => x.id === id);
    return k && new TextDecoder().decode(bytes.subarray(k.dataStart, k.dataEnd));
  };
  const [v, a] = entries;
  assert.equal(str(v, 0x86), 'V_VP9');
  assert.equal(uintOf(bytes, ...range(children(bytes, v.dataStart, v.dataEnd), 0xe0, bytes, 0xb0)), 1920);
  assert.equal(str(a, 0x86), 'A_OPUS');
  const priv = children(bytes, a.dataStart, a.dataEnd).find((x) => x.id === 0x63a2);
  const head = bytes.subarray(priv.dataStart, priv.dataEnd);
  assert.deepEqual(head, opusHead(2, 48000));
  assert.equal(new TextDecoder().decode(head.subarray(0, 8)), 'OpusHead');
});

// range(kids, parentId, bytes, childId) — helper: the [start, end] of a nested uint.
function range(kids, parentId, bytes, childId) {
  const parent = kids.find((e) => e.id === parentId);
  const inner = children(bytes, parent.dataStart, parent.dataEnd).find((e) => e.id === childId);
  return [inner.dataStart, inner.dataEnd];
}

test('opusHead is the 19-byte RFC 7845 identification header', () => {
  const h = opusHead(1, 48000);
  assert.equal(h.length, 19);
  assert.equal(h[8], 1); // version
  assert.equal(h[9], 1); // channels
  assert.equal(h[10] | (h[11] << 8), 312); // pre-skip, little-endian
  const rate = h[12] | (h[13] << 8) | (h[14] << 16) | (h[15] << 24);
  assert.equal(rate >>> 0, 48000);
});

test('clusters carry known sizes, a Timecode, and SimpleBlocks in order with keyframe flags', () => {
  const c = collect();
  const m = createWebmMuxer({
    video: { codec: 'vp9', width: 320, height: 240 },
    audio: { channels: 1, sampleRate: 48000 },
    onData: c.onData,
  });
  const frames = [];
  // 3 seconds of 10 fps video (key every 10 frames) with one audio block per frame.
  for (let i = 0; i < 30; i++) {
    const keyframe = i % 10 === 0;
    const payload = Uint8Array.from([i, i + 1, i + 2]);
    frames.push({ i, keyframe, payload });
    m.addVideoChunk(payload, { timestampUs: i * 100_000, keyframe });
    m.addAudioChunk(Uint8Array.from([0xa0 + (i % 16)]), { timestampUs: i * 100_000 + 10_000 });
  }
  m.finalize();
  const bytes = c.bytes();
  const seg = parseFile(bytes)[1];
  const clusters = children(bytes, seg.dataStart, seg.dataEnd).filter((e) => e.id === CLUSTER);
  assert.ok(clusters.length >= 3, `expected at least 3 clusters, got ${clusters.length}`);

  const seen = [];
  let lastClusterTs = -1;
  for (const cl of clusters) {
    const kids = children(bytes, cl.dataStart, cl.dataEnd);
    assert.equal(kids[0].id, TIMECODE);
    const clusterTs = uintOf(bytes, kids[0].dataStart, kids[0].dataEnd);
    assert.ok(clusterTs > lastClusterTs, 'cluster timestamps increase');
    lastClusterTs = clusterTs;
    for (const blk of kids.slice(1)) {
      assert.equal(blk.id, SIMPLE_BLOCK);
      const track = bytes[blk.dataStart] & 0x7f;
      const rel = new DataView(bytes.buffer, bytes.byteOffset + blk.dataStart + 1, 2).getInt16(0, false);
      const flags = bytes[blk.dataStart + 3];
      const payload = bytes.subarray(blk.dataStart + 4, blk.dataEnd);
      seen.push({ track, ts: clusterTs + rel, keyframe: (flags & 0x80) !== 0, payload: Array.from(payload) });
    }
  }

  const video = seen.filter((b) => b.track === 1);
  const audio = seen.filter((b) => b.track === 2);
  assert.equal(video.length, 30);
  assert.equal(audio.length, 30);
  video.forEach((b, i) => {
    assert.equal(b.ts, i * 100, `video block ${i} timestamp (ms)`);
    assert.equal(b.keyframe, i % 10 === 0, `video block ${i} keyframe flag`);
    assert.deepEqual(b.payload, Array.from(frames[i].payload));
  });
  audio.forEach((b, i) => {
    assert.equal(b.ts, i * 100 + 10);
    assert.equal(b.keyframe, true);
    assert.deepEqual(b.payload, [0xa0 + (i % 16)]);
  });
});

test('a new cluster opens on a keyframe once CLUSTER_MS has passed', () => {
  const c = collect();
  const m = createWebmMuxer({ video: { codec: 'vp8', width: 8, height: 8 }, onData: c.onData });
  m.addVideoChunk(Uint8Array.from([1]), { timestampUs: 0, keyframe: true });
  m.addVideoChunk(Uint8Array.from([2]), { timestampUs: 500_000, keyframe: false });
  m.addVideoChunk(Uint8Array.from([3]), { timestampUs: CLUSTER_MS * 1000, keyframe: true });
  m.finalize();
  const bytes = c.bytes();
  const seg = parseFile(bytes)[1];
  const clusters = children(bytes, seg.dataStart, seg.dataEnd).filter((e) => e.id === CLUSTER);
  assert.equal(clusters.length, 2);
});

test('a block outside the signed 16-bit relative range starts a new cluster', () => {
  const c = collect();
  const m = createWebmMuxer({ video: { codec: 'vp8', width: 8, height: 8 }, onData: c.onData });
  m.addVideoChunk(Uint8Array.from([1]), { timestampUs: 0, keyframe: true });
  m.addVideoChunk(Uint8Array.from([2]), { timestampUs: 40_000_000, keyframe: false });
  m.finalize();
  const bytes = c.bytes();
  const seg = parseFile(bytes)[1];
  const clusters = children(bytes, seg.dataStart, seg.dataEnd).filter((e) => e.id === CLUSTER);
  assert.equal(clusters.length, 2);
});

test('flush() emits the open cluster and keeps the muxer usable', () => {
  const c = collect();
  const m = createWebmMuxer({ video: { codec: 'vp9', width: 8, height: 8 }, onData: c.onData });
  m.addVideoChunk(Uint8Array.from([7]), { timestampUs: 0, keyframe: true });
  const before = c.parts.length;
  m.flush();
  assert.equal(c.parts.length, before + 1, 'flush wrote one cluster');
  m.addVideoChunk(Uint8Array.from([8]), { timestampUs: 33_000, keyframe: false });
  m.finalize();
  assert.equal(c.parts.length, before + 2);
});

test('the muxer refuses use after finalize and bad configuration', () => {
  const c = collect();
  const m = createWebmMuxer({ video: { codec: 'vp9', width: 8, height: 8 }, onData: c.onData });
  m.finalize();
  assert.throws(() => m.addVideoChunk(Uint8Array.from([1]), { timestampUs: 0, keyframe: true }), /finalized/);
  assert.throws(() => createWebmMuxer({ video: { codec: 'h264', width: 8, height: 8 }, onData() {} }), RangeError);
  assert.throws(() => createWebmMuxer({ video: { codec: 'vp9', width: 0, height: 8 }, onData() {} }), RangeError);
  assert.throws(
    () => createWebmMuxer({ video: { codec: 'vp9', width: 8, height: 8 }, audio: { channels: 0, sampleRate: 48000 }, onData() {} }),
    RangeError,
  );
  const m2 = createWebmMuxer({ video: { codec: 'vp9', width: 8, height: 8 }, onData() {} });
  assert.throws(() => m2.addAudioChunk(Uint8Array.from([1]), { timestampUs: 0 }), /no audio track/);
  assert.throws(() => m2.addVideoChunk(Uint8Array.from([1]), { timestampUs: -5000, keyframe: true }), RangeError);
});
