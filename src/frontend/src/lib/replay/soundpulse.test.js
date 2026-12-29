// The sound pulse's pure helpers (soundpulse.js): the audibility predicate
// (what the replay would play) and the one-pulse-per-maker selection.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { soundHeard, pulsesAt, SOUND_PULSE_SILENCE_GAIN } from './soundpulse.js';

const ok = { master: true, busGain: 0.5, hasFile: true, attenGain: null };

test('soundHeard: a sound that plays is heard', () => {
  assert.equal(soundHeard(ok), true);
  assert.equal(soundHeard({ ...ok, attenGain: 0.3 }), true, 'attenuated, above silence');
});

test('soundHeard: the master off (a number 0 or false) silences every pulse', () => {
  assert.equal(soundHeard({ ...ok, master: false }), false);
  assert.equal(soundHeard({ ...ok, master: 0 }), false);
  assert.equal(soundHeard({ ...ok, master: 1 }), true);
});

test('soundHeard: a muted or zero-volume bus (busGain 0) is never heard', () => {
  assert.equal(soundHeard({ ...ok, busGain: 0 }), false, 'muted or volume 0 reads gain 0');
  assert.equal(soundHeard({ ...ok, busGain: NaN }), false);
  assert.equal(soundHeard({ ...ok, busGain: undefined }), false);
});

test('soundHeard: a missing file is silence', () => {
  assert.equal(soundHeard({ ...ok, hasFile: false }), false);
});

test('soundHeard: attenuated gain at or below silence is not heard; no attenuation is', () => {
  assert.equal(soundHeard({ ...ok, attenGain: 0 }), false);
  assert.equal(soundHeard({ ...ok, attenGain: SOUND_PULSE_SILENCE_GAIN }), false, 'the threshold itself is silence');
  assert.equal(soundHeard({ ...ok, attenGain: SOUND_PULSE_SILENCE_GAIN * 2 }), true);
  assert.equal(soundHeard({ ...ok, attenGain: undefined }), true, 'flat cue: no attenuation to test');
});

// Tick-sorted shots. Maker 0 fires a burst (100, 130, 150, 170), maker 1 one
// shot at 110, maker 2 an old shot (10), maker 3 a shot in the future (300).
const rows = [
  { tick: 10, slot: 2, weapon: 'Glock-18' },
  { tick: 100, slot: 0, weapon: 'AK-47' },
  { tick: 110, slot: 1, weapon: 'M4A4' },
  { tick: 130, slot: 0, weapon: 'AK-47' },
  { tick: 150, slot: 0, weapon: 'AK-47' },
  { tick: 170, slot: 0, weapon: 'AK-47' },
  { tick: 300, slot: 3, weapon: 'AWP' },
];
const byMaker = (r) => r.slot;
// tickRate 64, period 1 s: one bloom cycle is 64 ticks.

test('pulsesAt: one bloom per maker, started by the first shot of a burst cycle', () => {
  // Maker 0's first shot at 100 starts its bloom; the shots at 130 and 150 fall
  // inside that cycle and start nothing; the one at 170 is also inside it.
  const out = pulsesAt(rows, 120, 64, 1, { makerOf: byMaker });
  assert.deepEqual(out.map((p) => [p.row.slot, p.row.tick]), [[0, 100], [1, 110]]);
  assert.ok(Math.abs(out[0].age - 20 / 64) < 1e-9);
});

test('pulsesAt: a new bloom starts at the first shot one full cycle after the last one', () => {
  // Maker 0's bloom from 100 ends at 164; the shot at 170 is the next start.
  const at = pulsesAt(rows, 170 + 10, 64, 1, { makerOf: byMaker }).filter((p) => p.row.slot === 0);
  assert.deepEqual(at.map((p) => p.row.tick), [170]);
  // Just before 164 the first bloom still runs (no restart yet).
  const before = pulsesAt(rows, 163, 64, 1, { makerOf: byMaker }).filter((p) => p.row.slot === 0);
  assert.deepEqual(before.map((p) => p.row.tick), [100]);
});

test('pulsesAt: a bloom whose cycle is over, or a shot not yet fired, makes no pulse', () => {
  // Maker 2's only shot at 10 is still pulsing one tick short of its cycle, and over at 10 + 64.
  assert.deepEqual(pulsesAt(rows, 10 + 63, 64, 1, { makerOf: byMaker }).map((p) => p.row.slot), [2]);
  assert.deepEqual(pulsesAt(rows, 10 + 64, 64, 1, { makerOf: byMaker }).map((p) => p.row.slot), []);
  // Nothing before the first shot.
  assert.deepEqual(pulsesAt(rows, 5, 64, 1, { makerOf: byMaker }), []);
});

test('pulsesAt: a row with no eligible maker (null) makes no pulse', () => {
  const out = pulsesAt(rows, 120, 64, 1, { makerOf: (r) => (r.slot === 1 ? null : r.slot) });
  assert.deepEqual(out.map((p) => p.row.slot), [0]);
});

test('pulsesAt: the heard test runs on the bloom start; an unheard start draws nothing', () => {
  // Maker 0's bloom starts at 100; when that shot is not heard, the cycle is
  // silent (its later shots start nothing), even though they would be heard.
  const out = pulsesAt(rows, 120, 64, 1, { makerOf: byMaker, heard: (r) => r.tick !== 100 });
  assert.deepEqual(out.map((p) => p.row.slot), [1]);
});

test('pulsesAt: bad inputs are empty, not a crash', () => {
  assert.deepEqual(pulsesAt(null, 1, 64, 1, { makerOf: byMaker }), []);
  assert.deepEqual(pulsesAt(rows, NaN, 64, 1, { makerOf: byMaker }), []);
  assert.deepEqual(pulsesAt(rows, 1, 0, 1, { makerOf: byMaker }), []);
});
