// The annotation sidebar's pure helpers: where a note rests on the replay's frames, the active
// notes of a paused playhead, the scrubber position of a note, the commentary the editor saves,
// the moment label of a note and its one-line preview. No I/O and no DOM (node --test runs them).
//
// A replay engine moves by FRAMES; a note's tick is an exact tick. A note RESTS on frame f when
// the engine's own frame for its tick (the first frame at or after it, clamped to the stream, as
// engine.frameForTick and seekTick land it) is f. Comparing raw ticks would miss a note between two
// frames, so the frame is the one comparison.
import { compareRecords } from './records.js';
import { parseMarks } from './marks.js';
import { roundAtTick, freezeWindowAt } from '../rounds.js';
import { fmtMatchClock, tickSeconds } from '../fmt.js';
import { annotations as A, annotationTemplates as T } from '../strings/annotations.js';
import { fill } from '../strings/index.js';

// The commentary limit (internal/annotation MaxCommentaryRunes): characters, counted as runes.
export const COMMENTARY_LIMIT = 2000;
// The counter shows once a text is this close to the limit.
export const COUNTER_NEAR = 1800;
// The preview keeps this many characters of the first two lines.
export const PREVIEW_CHARS = 140;

// imagesOf(record) is a note's images in order ([] when it has none).
export function imagesOf(record) {
  return Array.isArray(record?.images) ? record.images : [];
}

// imageAltText(n, total) is the alt text of the n-th of total images: "Image 1 of 3".
export function imageAltText(n, total) {
  return fill(T.imageAlt, { n, total });
}

// noteFrame(ticks, tick) is the frame a note rests on: the first index whose tick is at or after
// tick, clamped to [0, n-1]. -1 when the stream has no frames.
export function noteFrame(ticks, tick) {
  const n = ticks ? ticks.length : 0;
  if (!n) return -1;
  let lo = 0;
  let hi = n - 1;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (ticks[mid] < tick) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}

// restingRecords(records, ticks, frame, playing) — the notes the replay rests on: none while it
// plays, otherwise the records whose frame is the current one, in the store's order. Two notes
// on the same tick (or on two ticks inside one frame) both rest.
export function restingRecords(records, ticks, frame, playing) {
  if (playing || !Array.isArray(records) || !records.length) return [];
  return records.filter((r) => noteFrame(ticks, r.tick) === frame).sort(compareRecords);
}

// stopTicksOf(records) — the ticks the replay pauses on, ascending: the engine's stop list. A copy, so the
// store's own list is not reordered.
export function stopTicksOf(records) {
  return Array.isArray(records) ? records.map((r) => r.tick).sort((a, b) => a - b) : [];
}

// notePercent(frames, frame) is a note's place on the scrubber, in percent. The range input runs
// frame 0 … frames-1 linearly, so this is the same mapping the scrubber uses.
export function notePercent(frames, frame) {
  const span = Math.max(1, frames - 1);
  return (Math.min(Math.max(0, frame), span) / span) * 100;
}

// activeMarks(notes) — the marks of the resting notes, in order, parsed from their stored JSON.
// A note whose stored marks do not parse contributes none (the store only writes canonical marks,
// so this guards a damaged row, not an old layout).
export function activeMarks(notes) {
  const out = [];
  for (const n of notes || []) {
    try {
      out.push(...parseMarks(n.marks || '[]'));
    } catch {
      // a damaged row shows its text and no marks
    }
  }
  return out;
}

// normaliseCommentary is what the editor saves: CRLF and CR become LF, and a tab becomes one space
// (a pasted block must not carry characters the store refuses or a layout it cannot show).
export function normaliseCommentary(text) {
  return String(text ?? '')
    .replace(/\r\n?/g, '\n')
    .replace(/\t/g, ' ');
}

// commentaryCount is the length of a text in characters (runes, as the store counts it).
export function commentaryCount(text) {
  return [...String(text ?? '')].length;
}

// commentaryCounter(text) — the counter's state: its count, and whether it is shown and over.
export function commentaryCounter(text) {
  const count = commentaryCount(text);
  return { count, limit: COMMENTARY_LIMIT, show: count >= COUNTER_NEAR, over: count > COMMENTARY_LIMIT };
}

// previewText is the first line or two of a note's text, cut to PREVIEW_CHARS with an ellipsis.
// Empty for a note with no text (a moment that holds only marks).
export function previewText(text) {
  const lines = String(text ?? '')
    .split('\n')
    .map((l) => l.trim())
    .filter((l) => l !== '');
  if (!lines.length) return '';
  const joined = lines.slice(0, 2).join(' ');
  const chars = [...joined];
  return chars.length > PREVIEW_CHARS ? chars.slice(0, PREVIEW_CHARS).join('').trimEnd() + '…' : joined;
}

// momentOf(rounds, tick, tickRate) — where a tick sits in the match, for the row and the editor:
//   { kind: 'warmup' } before the first round,
//   { kind: 'freeze', round } inside a round's freeze time,
//   { kind: 'after', round } after the round's win (up to the next round's start),
//   { kind: 'round', round, clock } otherwise, clock = the time since the round started.
// Rounds are the replay's own rows (rounds.js); the clock is fmtMatchClock of tickSeconds.
export function momentOf(rounds, tick, tickRate) {
  const r = roundAtTick(rounds, tick);
  if (!r) return { kind: 'warmup', round: 0, clock: '' };
  const round = Number(r.number) || 0;
  if (freezeWindowAt(rounds, tick) !== null) return { kind: 'freeze', round, clock: '' };
  if (Number.isFinite(r.endTick) && tick > r.endTick) return { kind: 'after', round, clock: '' };
  const clock = fmtMatchClock(tickSeconds(tick - r.startTick, tickRate));
  return { kind: 'round', round, clock };
}

// momentText(rounds, tick, tickRate) — the moment as the player reads it: "Round 3 · 01:12",
// "Warmup", "Freeze time, round 3" or "After round 3" (momentOf's kinds, in the copy).
export function momentText(rounds, tick, tickRate) {
  const m = momentOf(rounds, tick, tickRate);
  if (m.kind === 'warmup') return A.momentWarmup;
  if (m.kind === 'freeze') return fill(T.momentFreeze, { n: m.round });
  if (m.kind === 'after') return fill(T.momentAfter, { n: m.round });
  return fill(T.momentRound, { n: m.round, clock: m.clock });
}
