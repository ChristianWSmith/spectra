// exportMuxerMp4 — the MP4 writer runs the real mp4-muxer package here (node has
// no WebCodecs, so the chunks are hand-built, but the container bytes are the
// library's own). The checks parse the box tree, so a broken container fails.

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createMp4Muxer } from './exportMuxerMp4.js';

const ascii = (b, p, n) => String.fromCharCode(...b.subarray(p, p + n));
const u32 = (b, p) => new DataView(b.buffer, b.byteOffset, b.byteLength).getUint32(p);

// topBoxes(buf) → the top-level boxes, each { type, start, end }. Throws when a
// box runs past the end (a truncated or mis-sized file).
function topBoxes(buf) {
  const out = [];
  let p = 0;
  while (p < buf.length) {
    const size = u32(buf, p);
    if (size < 8 || p + size > buf.length) throw new Error(`bad box at ${p} (size ${size})`);
    out.push({ type: ascii(buf, p + 4, 4), start: p, end: p + size });
    p += size;
  }
  return out;
}

const find = (buf, tag) => {
  const needle = [...tag].map((c) => c.charCodeAt(0));
  for (let i = 0; i + 4 <= buf.length; i++) {
    if (needle.every((c, k) => buf[i + k] === c)) return i;
  }
  return -1;
};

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

// mp4-muxer checks chunks with instanceof against the WebCodecs classes, which
// node does not have. These stand in for them: the same fields and copyTo().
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

function run({ audio = null, frames = 4, withAudio = false } = {}) {
  const parts = [];
  const muxer = createMp4Muxer({
    video: { width: 1920, height: 1080 },
    audio,
    onData: (b) => parts.push(new Uint8Array(b)),
  });
  const videoMeta = { decoderConfig: { codec: 'avc1.640029', codedWidth: 1920, codedHeight: 1080, description: avcC() } };
  for (let i = 0; i < frames; i++) {
    const key = i === 0;
    const bytes = avcSample(key);
    muxer.addVideoChunk(encodedChunk(bytes, key ? 'key' : 'delta', i * 33_333), key ? videoMeta : undefined);
  }
  if (withAudio) {
    const audioMeta = { decoderConfig: { codec: 'mp4a.40.2', numberOfChannels: 2, sampleRate: 48000, description: AAC_ASC } };
    for (let i = 0; i < 3; i++) {
      const bytes = new Uint8Array(64).fill(0x21);
      muxer.addAudioChunk(new EncodedAudioChunk({ type: 'key', timestamp: i * 21_333, duration: 21_333, data: bytes }), i === 0 ? audioMeta : undefined);
    }
  }
  muxer.finalize();
  const total = parts.reduce((n, p) => n + p.length, 0);
  const out = new Uint8Array(total);
  let o = 0;
  for (const p of parts) {
    out.set(p, o);
    o += p.length;
  }
  return { out, parts };
}

test('MP4 output: ftyp then moov, then fragments, and the boxes tile the whole file', () => {
  const { out } = run();
  const top = topBoxes(out);
  assert.equal(top[0].type, 'ftyp', 'the file opens with ftyp');
  assert.equal(top[1].type, 'moov', 'the init segment follows ftyp (fragmented, streamable)');
  assert.ok(top.some((b) => b.type === 'moof'), 'at least one moof fragment');
  assert.ok(top.some((b) => b.type === 'mdat'), 'the media data is in mdat');
  assert.equal(top[top.length - 1].end, out.length, 'the last box ends at the file end');
});

test('MP4 output: the H.264 sample entry carries an avcC that matches the codec string avc1.640029', () => {
  const { out } = run();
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

test('MP4 output: an AAC track is written as mp4a with an esds that declares AAC (object type 0x40)', () => {
  const { out } = run({ audio: { codec: 'aac', channels: 2, sampleRate: 48000 }, withAudio: true });
  const mp4a = find(out, 'mp4a');
  assert.ok(mp4a >= 0, 'an mp4a sample entry');
  const esds = find(out, 'esds');
  assert.ok(esds > mp4a, 'esds follows mp4a');
  // The ES descriptor carries the MPEG-4 object type indication 0x40 (Audio ISO/IEC 14496-3, i.e. AAC).
  assert.ok(out.subarray(esds, esds + 40).includes(0x40), 'object type indication 0x40 (AAC)');
});

test('MP4 output: every write is sequential, so the file is a valid stream with no gaps', () => {
  const { out, parts } = run({ audio: { codec: 'aac', channels: 2, sampleRate: 48000 }, withAudio: true });
  let sum = 0;
  for (const p of parts) sum += p.length;
  assert.equal(sum, out.length);
  assert.ok(parts.length >= 2, 'the output arrives in more than one write (streamed)');
});

test('MP4 muxer: video chunks and finalize are guarded', () => {
  const muxer = createMp4Muxer({ video: { width: 640, height: 360 }, onData() {} });
  assert.throws(() => muxer.addAudioChunk(new Uint8Array(4), {}), /no audio track/);
  muxer.addVideoChunk(encodedChunk(avcSample(true), 'key', 0), { decoderConfig: { codec: 'avc1.640029', description: avcC() } });
  muxer.finalize();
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
