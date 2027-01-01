// exportMuxerMp4 — the MP4 writer runs the real mediabunny package here (node has
// no WebCodecs, so the chunks are hand-built, but the container bytes are the
// library's own). The checks parse the box tree, so a broken container fails.

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createMp4Muxer, createSequentialWritable } from './exportMuxerMp4.js';

const ascii = (b, p, n) => String.fromCharCode(...b.subarray(p, p + n));
const dv = (b) => new DataView(b.buffer, b.byteOffset, b.byteLength);
const u32 = (b, p) => dv(b).getUint32(p);

// boxesIn(buf, start, end) → the boxes between start and end, each { type, start, end,
// payload }. Throws when a box runs past its parent (a truncated or mis-sized file).
function boxesIn(buf, start, end) {
  const out = [];
  let p = start;
  while (p < end) {
    const size = u32(buf, p);
    if (size < 8 || p + size > end) throw new Error(`bad box at ${p} (size ${size})`);
    out.push({ type: ascii(buf, p + 4, 4), start: p, end: p + size, payload: p + 8 });
    p += size;
  }
  return out;
}

const topBoxes = (buf) => boxesIn(buf, 0, buf.length);

const find = (buf, tag) => {
  const needle = [...tag].map((c) => c.charCodeAt(0));
  for (let i = 0; i + 4 <= buf.length; i++) {
    if (needle.every((c, k) => buf[i + k] === c)) return i;
  }
  return -1;
};

// The per-track timing the fragments carry: for each track (trak in moov), its
// timescale (mdhd) and the earliest decode time over the fragments (tfdt of the
// traf whose tfhd names that track). Returns { [trackId]: { timescale, firstDecodeTime } }.
function trackTimings(buf) {
  const tracks = {};
  const moov = topBoxes(buf).find((b) => b.type === 'moov');
  for (const trak of boxesIn(buf, moov.payload, moov.end).filter((b) => b.type === 'trak')) {
    const kids = boxesIn(buf, trak.payload, trak.end);
    const tkhd = kids.find((b) => b.type === 'tkhd');
    const trackId = u32(buf, tkhd.payload + (buf[tkhd.payload] === 1 ? 20 : 12));
    const mdhd = boxesIn(buf, kids.find((b) => b.type === 'mdia').payload, kids.find((b) => b.type === 'mdia').end).find((b) => b.type === 'mdhd');
    const timescale = u32(buf, mdhd.payload + (buf[mdhd.payload] === 1 ? 20 : 12));
    tracks[trackId] = { timescale, firstDecodeTime: Infinity };
  }
  for (const moof of topBoxes(buf).filter((b) => b.type === 'moof')) {
    for (const traf of boxesIn(buf, moof.payload, moof.end).filter((b) => b.type === 'traf')) {
      const kids = boxesIn(buf, traf.payload, traf.end);
      const tfhd = kids.find((b) => b.type === 'tfhd');
      const tfdt = kids.find((b) => b.type === 'tfdt');
      const id = u32(buf, tfhd.payload + 4);
      const t = buf[tfdt.payload] === 1 ? Number(dv(buf).getBigUint64(tfdt.payload + 4)) : u32(buf, tfdt.payload + 4);
      tracks[id].firstDecodeTime = Math.min(tracks[id].firstDecodeTime, t);
    }
  }
  return Object.values(tracks);
}

// A minimal avcC (ISO/IEC 14496-15) for the given profile and level bytes: the
// record the encoder reports in decoderConfig.description.
function avcC({ profile = 0x64, compat = 0x00, level = 0x29 } = {}) {
  const sps = Uint8Array.from([0x67, profile, compat, level, 0xac, 0xd9, 0x40, 0x78]);
  const pps = Uint8Array.from([0x68, 0xeb, 0xe3, 0xcb]);
  return Uint8Array.from([1, profile, compat, level, 0xff, 0xe1, 0, sps.length, ...sps, 1, 0, pps.length, ...pps]);
}

// An AVCC-format access unit: one 4-byte length-prefixed NAL (IDR slice 0x65 for
// a key frame, non-IDR slice 0x41 otherwise).
function avcSample(key, filler = 32) {
  const nal = new Uint8Array(filler + 1);
  nal[0] = key ? 0x65 : 0x41;
  nal.fill(0x11, 1);
  const out = new Uint8Array(4 + nal.length);
  new DataView(out.buffer).setUint32(0, nal.length);
  out.set(nal, 4);
  return out;
}

// WebCodecs chunk classes stand in for the browser's (node has none). The fields
// and copyTo() are what mediabunny reads from an EncodedVideoChunk / EncodedAudioChunk.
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

const encodedChunk = (bytes, type, timestamp) => new EncodedVideoChunk({ type, timestamp, duration: 33_333, data: bytes });

const AAC_ASC = Uint8Array.from([0x11, 0x90]); // AAC-LC, 48 kHz, stereo
const AAC_TRACK = { codec: 'aac', channels: 2, sampleRate: 48000 };

// run(opts) — feeds the muxer and returns the file. videoStartUs / audioStartUs set
// the first timestamp of each track (µs).
async function run({ audio = null, frames = 4, withAudio = false, videoStartUs = 0, audioStartUs = 0 } = {}) {
  const parts = [];
  const muxer = createMp4Muxer({
    video: { width: 1920, height: 1080 },
    audio,
    onData: (b) => parts.push(new Uint8Array(b)),
  });
  const videoMeta = { decoderConfig: { codec: 'avc1.640029', codedWidth: 1920, codedHeight: 1080, description: avcC() } };
  for (let i = 0; i < frames; i++) {
    const key = i === 0;
    muxer.addVideoChunk(encodedChunk(avcSample(key), key ? 'key' : 'delta', videoStartUs + i * 33_333), key ? videoMeta : undefined);
  }
  if (withAudio) {
    const audioMeta = { decoderConfig: { codec: 'mp4a.40.2', numberOfChannels: 2, sampleRate: 48000, description: AAC_ASC } };
    for (let i = 0; i < 3; i++) {
      const bytes = new Uint8Array(64).fill(0x21);
      muxer.addAudioChunk(new EncodedAudioChunk({ type: 'key', timestamp: audioStartUs + i * 21_333, duration: 21_333, data: bytes }), i === 0 ? audioMeta : undefined);
    }
  }
  await muxer.finalize();
  const total = parts.reduce((n, p) => n + p.length, 0);
  const out = new Uint8Array(total);
  let o = 0;
  for (const p of parts) {
    out.set(p, o);
    o += p.length;
  }
  return { out, parts };
}

test('MP4 output: ftyp then moov, then fragments, and the boxes tile the whole file', async () => {
  const { out } = await run();
  const top = topBoxes(out);
  assert.equal(top[0].type, 'ftyp', 'the file opens with ftyp');
  assert.equal(top[1].type, 'moov', 'the init segment follows ftyp (fragmented, streamable)');
  assert.ok(top.some((b) => b.type === 'moof'), 'at least one moof fragment');
  assert.ok(top.some((b) => b.type === 'mdat'), 'the media data is in mdat');
  assert.equal(top[top.length - 1].end, out.length, 'the last box ends at the file end');
});

test('MP4 output: the H.264 sample entry carries an avcC that matches the codec string avc1.640029', async () => {
  const { out } = await run();
  const at = find(out, 'avc1');
  assert.ok(at >= 0, 'an avc1 sample entry');
  const c = find(out, 'avcC');
  assert.ok(c > at, 'avcC follows avc1');
  // avcC payload after the 4-byte type: configurationVersion, profile, compat, level.
  const profile = out[c + 4 + 1];
  const compat = out[c + 4 + 2];
  const level = out[c + 4 + 3];
  // The codec string avc1.PPCCLL: PP profile, CC constraint flags, LL level.
  assert.equal(`avc1.${profile.toString(16).padStart(2, '0')}${compat.toString(16).padStart(2, '0')}${level.toString(16).padStart(2, '0')}`.toUpperCase(), 'AVC1.640029');
});

test('MP4 output: an AAC track is written as mp4a with an esds that declares AAC (object type 0x40)', async () => {
  const { out } = await run({ audio: AAC_TRACK, withAudio: true });
  const mp4a = find(out, 'mp4a');
  assert.ok(mp4a >= 0, 'an mp4a sample entry');
  const esds = find(out, 'esds');
  assert.ok(esds > mp4a, 'esds follows mp4a');
  // The ES descriptor carries the MPEG-4 object type indication 0x40 (Audio ISO/IEC 14496-3, i.e. AAC).
  assert.ok(out.subarray(esds, esds + 40).includes(0x40), 'object type indication 0x40 (AAC)');
});

test('MP4 output: an Opus track (the AAC fallback) is written as Opus with a dOps box', async () => {
  const parts = [];
  const muxer = createMp4Muxer({ video: { width: 640, height: 360 }, audio: { codec: 'opus', channels: 2, sampleRate: 48000 }, onData: (b) => parts.push(new Uint8Array(b)) });
  const meta = { decoderConfig: { codec: 'avc1.640029', codedWidth: 640, codedHeight: 360, description: avcC() } };
  muxer.addVideoChunk(encodedChunk(avcSample(true), 'key', 0), meta);
  muxer.addVideoChunk(encodedChunk(avcSample(false), 'delta', 33_333));
  const audioMeta = { decoderConfig: { codec: 'opus', numberOfChannels: 2, sampleRate: 48000 } };
  muxer.addAudioChunk(new EncodedAudioChunk({ type: 'key', timestamp: 0, duration: 20_000, data: new Uint8Array(40).fill(0x21) }), audioMeta);
  muxer.addAudioChunk(new EncodedAudioChunk({ type: 'key', timestamp: 20_000, duration: 20_000, data: new Uint8Array(40).fill(0x21) }));
  await muxer.finalize();
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let o = 0;
  for (const p of parts) {
    out.set(p, o);
    o += p.length;
  }
  assert.ok(find(out, 'Opus') >= 0, 'an Opus sample entry');
  assert.ok(find(out, 'dOps') > find(out, 'Opus'), 'dOps follows the Opus sample entry');
  assert.ok(find(out, 'mp4a') < 0, 'no AAC sample entry');
});

test('MP4 output: the output arrives in several writes, and the writes tile the file with no gaps', async () => {
  const { out, parts } = await run({ audio: AAC_TRACK, withAudio: true });
  let sum = 0;
  for (const p of parts) sum += p.length;
  assert.equal(sum, out.length);
  assert.ok(parts.length >= 2, 'the output arrives in more than one write (streamed)');
});

test('cross-track offset: the earliest first chunk becomes time zero, and the other track keeps its lead', async () => {
  // Video starts 50 ms after audio: audio is at 0, video at 50 ms.
  const late = await run({ audio: AAC_TRACK, withAudio: true, videoStartUs: 50_000, audioStartUs: 0 });
  const [videoLate, audioLate] = [trackTimings(late.out)[0], trackTimings(late.out)[1]];
  assert.equal(audioLate.firstDecodeTime / audioLate.timescale, 0, 'audio, the earliest track, starts at 0');
  assert.ok(Math.abs(videoLate.firstDecodeTime / videoLate.timescale - 0.05) < 1e-6, 'video starts 50 ms in');

  // Audio starts 40 ms after video: video is at 0, audio at 40 ms.
  const early = await run({ audio: AAC_TRACK, withAudio: true, videoStartUs: 0, audioStartUs: 40_000 });
  const [videoEarly, audioEarly] = [trackTimings(early.out)[0], trackTimings(early.out)[1]];
  assert.equal(videoEarly.firstDecodeTime / videoEarly.timescale, 0, 'video, the earliest track, starts at 0');
  assert.ok(Math.abs(audioEarly.firstDecodeTime / audioEarly.timescale - 0.04) < 1e-6, 'audio starts 40 ms in');
});

test('sequential writes: a write at the expected position is accepted, and one out of place is refused', async () => {
  const got = [];
  const writer = createSequentialWritable((d) => got.push(d.length)).getWriter();
  await writer.write({ type: 'write', data: new Uint8Array(8), position: 0 });
  await writer.write({ type: 'write', data: new Uint8Array(4), position: 8 });
  assert.deepEqual(got, [8, 4]);
  await assert.rejects(writer.write({ type: 'write', data: new Uint8Array(4), position: 100 }), /not streamable/);
  assert.deepEqual(got, [8, 4], 'the refused write reaches no one');
});

// Positions are plain numbers, so the sequential check holds past 4 GiB: a
// write that starts where the last ended is accepted at 2**32 and beyond.
// Synthetic positions only; no gigabytes are written.
test('sequential writes: positions past 4 GiB are tracked exactly', async () => {
  const got = [];
  const start = 2 ** 32 - 4;
  const writer = createSequentialWritable((d) => got.push(d.length), start).getWriter();
  await writer.write({ type: 'write', data: new Uint8Array(4), position: start });
  await writer.write({ type: 'write', data: new Uint8Array(6), position: 2 ** 32 });
  await assert.rejects(writer.write({ type: 'write', data: new Uint8Array(1), position: 2 ** 32 + 5 }), /not streamable/);
  assert.deepEqual(got, [4, 6]);
});

test('MP4 muxer: video chunks and finalize are guarded', async () => {
  const muxer = createMp4Muxer({ video: { width: 640, height: 360 }, onData() {} });
  assert.throws(() => muxer.addAudioChunk(new Uint8Array(4), {}), /no audio track/);
  const meta = { decoderConfig: { codec: 'avc1.640029', codedWidth: 640, codedHeight: 360, description: avcC() } };
  muxer.addVideoChunk(encodedChunk(avcSample(true), 'key', 0), meta);
  await muxer.finalize();
  assert.throws(() => muxer.addVideoChunk(encodedChunk(avcSample(false), 'delta', 33_333)), /already finalized/);
  assert.throws(() => muxer.finalize(), /already finalized/);
});

test('MP4 muxer: bad arguments are refused', () => {
  assert.throws(() => createMp4Muxer({ video: { width: 0, height: 10 }, onData() {} }), RangeError);
  assert.throws(() => createMp4Muxer({ video: { width: 10, height: 10 } }), RangeError);
  assert.throws(
    () => createMp4Muxer({ video: { width: 10, height: 10 }, audio: { codec: 'vorbis', channels: 2, sampleRate: 48000 }, onData() {} }),
    RangeError,
  );
});
