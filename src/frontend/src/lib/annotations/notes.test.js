// The annotation sidebar's pure helpers (notes.js): the frame a note rests on, the resting notes of a
// paused playhead, the scrubber place, the commentary the editor saves, the counter, the preview and the
// moment copy. Run: node --test src/lib/annotations/notes.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  COMMENTARY_LIMIT,
  imageAltText,
  imagesOf,
  activeMarks,
  commentaryCounter,
  momentOf,
  momentText,
  noteFrame,
  normaliseCommentary,
  notePercent,
  previewText,
  restingRecords,
} from './notes.js';
import { encodeMarks } from './marks.js';

// Frames every 64 ticks from tick 1000: 1000, 1064, 1128, 1192.
const TICKS = [1000, 1064, 1128, 1192];

function rec(id, tick, extra = {}) {
  return { id, tick, commentary: '', marks: '[]', createdAt: '2026-12-30T10:00:00Z', ...extra };
}

test('noteFrame lands a tick on the frame the engine seeks to', () => {
  assert.equal(noteFrame(TICKS, 1000), 0);
  assert.equal(noteFrame(TICKS, 1064), 1);
  // between two frames: the first frame at or after the tick (seekTick's rule)
  assert.equal(noteFrame(TICKS, 1001), 1);
  assert.equal(noteFrame(TICKS, 1063), 1);
  // before the stream and after it clamp to the ends
  assert.equal(noteFrame(TICKS, 900), 0);
  assert.equal(noteFrame(TICKS, 9999), 3);
  assert.equal(noteFrame([], 5), -1);
  assert.equal(noteFrame(null, 5), -1);
});

test('restingRecords: only while paused, only on the frame, in store order', () => {
  const list = [rec('b', 1064), rec('a', 1064), rec('c', 1128), rec('d', 1063)];
  // frame 1 holds tick 1064 (a, b) and tick 1063 (d: it rounds up to frame 1)
  assert.deepEqual(
    restingRecords(list, TICKS, 1, false).map((r) => r.tick),
    [1063, 1064, 1064],
  );
  // playing rests on nothing
  assert.deepEqual(restingRecords(list, TICKS, 1, true), []);
  // a frame with no note rests on nothing; a frame with one rests on that one
  assert.deepEqual(restingRecords(list, TICKS, 2, false).map((r) => r.id), ['c']);
  assert.deepEqual(restingRecords(list, TICKS, 0, false), []);
  assert.deepEqual(restingRecords(null, TICKS, 1, false), []);
});

test('two notes on one tick both rest, in creation order', () => {
  const list = [rec('y', 1128, { createdAt: '2026-12-30T10:05:00Z' }), rec('x', 1128)];
  assert.deepEqual(restingRecords(list, TICKS, 2, false).map((r) => r.id), ['x', 'y']);
});

test('notePercent maps a frame to the scrubber place (frame 0 … frames-1)', () => {
  assert.equal(notePercent(4, 0), 0);
  assert.equal(notePercent(4, 3), 100);
  assert.ok(Math.abs(notePercent(5, 2) - 50) < 1e-9);
  assert.equal(notePercent(1, 0), 0);
  assert.equal(notePercent(4, 99), 100);
});

test('activeMarks reads the marks of the resting notes in order and skips a damaged row', () => {
  const marks = [{ id: '0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b', kind: 'label', layer: 'default', color: 'c1', at: [1, 2], text: 'A' }];
  const text = encodeMarks(marks);
  const got = activeMarks([rec('a', 1, { marks: text }), rec('b', 1, { marks: 'not json' })]);
  assert.equal(got.length, 1);
  assert.equal(got[0].kind, 'label');
  assert.equal(got[0].text, 'A');
  assert.deepEqual(activeMarks([]), []);
});

test('normaliseCommentary turns CRLF and CR into LF and a tab into a space', () => {
  assert.equal(normaliseCommentary('a\r\nb\rc\td'), 'a\nb\nc d');
  assert.equal(normaliseCommentary(null), '');
});

test('commentaryCounter counts runes, shows near the limit and flags over it', () => {
  assert.equal(commentaryCounter('abc').show, false);
  assert.equal(commentaryCounter('é'.repeat(1800)).show, true);
  assert.equal(commentaryCounter('é'.repeat(COMMENTARY_LIMIT)).over, false);
  const over = commentaryCounter('x'.repeat(COMMENTARY_LIMIT + 1));
  assert.equal(over.over, true);
  assert.equal(over.count, COMMENTARY_LIMIT + 1);
});

test('previewText keeps the first two non-empty lines and cuts long text', () => {
  assert.equal(previewText('one\n\n two \nthree'), 'one two');
  assert.equal(previewText(''), '');
  assert.equal(previewText('   \n '), '');
  const p = previewText('x'.repeat(300));
  assert.equal([...p].length, 141);
  assert.ok(p.endsWith('…'));
});

// Rounds: warmup until 2000; round 1 starts at 2000, freezes until 2100, wins at 2900; round 2 at 3000.
const ROUNDS = [
  { number: 1, startTick: 2000, endTick: 2900, freezeEndTick: 2100 },
  { number: 2, startTick: 3000, endTick: 3900, freezeEndTick: 3100 },
];

test('momentOf names warmup, freeze, the round clock and after-round moments', () => {
  assert.equal(momentOf(ROUNDS, 1500, 64).kind, 'warmup');
  assert.equal(momentOf(ROUNDS, 2050, 64).kind, 'freeze');
  assert.equal(momentOf(ROUNDS, 2050, 64).round, 1);
  const r = momentOf(ROUNDS, 2000 + 10 * 75, 10);
  assert.equal(r.kind, 'round');
  assert.equal(r.round, 1);
  assert.equal(r.clock, '01:15');
  assert.equal(momentOf(ROUNDS, 2000 + 10 * 75, 10).kind, 'round');
  assert.equal(momentOf(ROUNDS, 2950, 64).kind, 'after');
  assert.equal(momentOf(ROUNDS, 2950, 64).round, 1);
  assert.equal(momentOf([], 10, 64).kind, 'warmup');
});

test('momentText is the copy for each moment', () => {
  assert.equal(momentText(ROUNDS, 1500, 64), 'Warmup');
  assert.equal(momentText(ROUNDS, 2050, 64), 'Freeze time, round 1');
  assert.equal(momentText(ROUNDS, 2950, 64), 'After round 1');
  assert.equal(momentText(ROUNDS, 2000 + 10 * 75, 10), 'Round 1 · 01:15');
});

test('imagesOf reads a note\'s images in order and [] for none; alt text names the place', () => {
  assert.deepEqual(imagesOf({ images: [{ sha256: 'a' }, { sha256: 'b' }] }).map((i) => i.sha256), ['a', 'b']);
  assert.deepEqual(imagesOf({}), []);
  assert.deepEqual(imagesOf(null), []);
  assert.equal(imageAltText(1, 3), 'Image 1 of 3');
});

test('stopTicksOf is the notes\' ticks ascending, and leaves the store list alone', async () => {
  const { stopTicksOf } = await import('./notes.js');
  const list = [{ tick: 900 }, { tick: 100 }, { tick: 100 }];
  assert.deepEqual(stopTicksOf(list), [100, 100, 900]);
  assert.deepEqual(list.map((r) => r.tick), [900, 100, 100], 'the input order is kept');
  assert.deepEqual(stopTicksOf(null), []);
});
