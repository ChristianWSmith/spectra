// The sound pulse's pure helpers (soundpulse.js): the audibility predicate
// (what the replay would play) and the one-pulse-per-maker selection.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { soundHeard, buildPulseIndex, pulsesFromIndex, teamMakerHidden, SOUND_PULSE_SILENCE_GAIN } from './soundpulse.js';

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
// tickRate 64, period 1 s: one bloom cycle is 64 ticks.
// plan: a gunfire row is a thinned chain per slot; every other row is its own pulse.
const planShots = (r) => ({ chain: `g${r.slot}`, thin: true });
const build = (list, heard = null, plan = planShots) =>
  buildPulseIndex(list, { plan, heard, cycleTicks: 64 });
const shown = (idx, tick) => pulsesFromIndex(idx, tick, 64, 1).map((p) => [p.row.slot, p.row.tick]);

test('pulsesFromIndex: a burst from one maker is one bloom per cycle, started by its first shot', () => {
  // Maker 0's first shot at 100 starts its bloom; 130, 150 and 170 fall inside it.
  const idx = build(rows);
  const out = pulsesFromIndex(idx, 120, 64, 1);
  assert.deepEqual(out.map((p) => [p.row.slot, p.row.tick]), [[0, 100], [1, 110]]);
  assert.ok(Math.abs(out[0].age - 20 / 64) < 1e-9);
});

test('pulsesFromIndex: a new bloom starts at the first shot one full cycle after the last one', () => {
  const idx = build(rows);
  assert.deepEqual(shown(idx, 180).filter((p) => p[0] === 0), [[0, 170]]);
  assert.deepEqual(shown(idx, 163).filter((p) => p[0] === 0), [[0, 100]]);
});

test('pulsesFromIndex: a bloom whose cycle is over, or a sound not yet made, draws nothing', () => {
  const idx = build(rows);
  assert.deepEqual(shown(idx, 10 + 63), [[2, 10]]);
  assert.deepEqual(shown(idx, 10 + 64), []);
  assert.deepEqual(shown(idx, 5), []);
});

test('pulsesFromIndex: the window lookup agrees with a full scan at every tick', () => {
  const many = [];
  for (let t = 0; t < 2000; t += 7) many.push({ tick: t, slot: t % 3, weapon: 'AK-47' });
  const idx = build(many);
  for (let tick = 0; tick < 2100; tick += 3) {
    const fast = pulsesFromIndex(idx, tick, 64, 1).map((p) => p.row.tick);
    const slow = idx.entries.filter((e) => tick - e.tick >= 0 && tick - e.tick < 64).map((e) => e.row.tick);
    assert.deepEqual(fast, slow, `tick ${tick}`);
  }
});

test('a row with no eligible maker (plan null) makes no pulse', () => {
  const idx = build(rows, null, (r) => (r.slot === 1 ? null : { chain: `g${r.slot}`, thin: true }));
  assert.deepEqual(shown(idx, 120).map((p) => p[0]), [0]);
});

test('an unheard shot never hides a heard one of the same maker (the chain runs over heard sounds)', () => {
  // Maker 0: 100 (not heard), 130 (heard). 130 is the bloom start, not hidden by 100.
  const list = [{ tick: 100, slot: 0 }, { tick: 130, slot: 0 }];
  const idx = build(list, (r) => r.tick !== 100);
  assert.deepEqual(shown(idx, 140), [[0, 130]]);
});

test('thinning is per chain: different buckets of one maker never hide each other', () => {
  // Maker 0's footstep at 100 and shot at 110 are two chains: both pulse.
  const list = [
    { tick: 100, slot: 0, kind: 'step' },
    { tick: 110, slot: 0, kind: 'shot' },
  ];
  const plan = (r) => ({ chain: `${r.kind}${r.slot}`, thin: true });
  const idx = build(list, null, plan);
  assert.deepEqual(shown(idx, 115).map((x) => x[1]).sort(), [100, 110]);
});

test('unthinned sounds are each their own pulse: a grenade throw and a detonation of one player both show', () => {
  // A throw at 100 and a detonation at 120 by the same maker: never thinned.
  const list = [
    { tick: 100, slot: 0, kind: 'throw' },
    { tick: 120, slot: 0, kind: 'boom' },
  ];
  const plan = () => ({ chain: null, thin: false });
  const idx = build(list, null, plan);
  assert.deepEqual(shown(idx, 130).map((x) => x[1]).sort(), [100, 120]);
});

test('an unheard grenade of a maker does not hide an audible one within a cycle, and a far detonation is not swallowed by a footstep', () => {
  // Footstep (thinned) at 100 is muted; a grenade (unthinned) at 110 by the same
  // maker is audible and must show. A detonation at 105 far away shows too.
  const list = [
    { tick: 100, slot: 0, kind: 'step', far: false },
    { tick: 105, slot: 0, kind: 'boom', far: true },
    { tick: 110, slot: 0, kind: 'throw', far: false },
  ];
  const plan = (r) => (r.kind === 'step' ? { chain: 'step0', thin: true } : { chain: null, thin: false });
  const heard = (r) => r.kind !== 'step'; // footsteps muted
  const idx = build(list, heard, plan);
  assert.deepEqual(shown(idx, 115).map((x) => x[1]).sort(), [105, 110]);
});

test('a plant, defuse or any other single sound is one pulse at its own tick', () => {
  const list = [{ tick: 100, slot: 0, kind: 'plant' }, { tick: 101, slot: 0, kind: 'plant' }];
  const plan = () => ({ chain: null, thin: false });
  assert.deepEqual(shown(build(list, null, plan), 110).map((x) => x[1]), [100, 101]);
});

// teamMakerHidden: the side is resolved at the cue's own tick. Ten slots; the
// first half (ticks < 1000) has slots 0-4 on CT and 5-9 on T; the second half
// swaps them; overtime (ticks >= 2000) swaps back. Slot 7 has no side at
// tick 2500 (the fixture drops it: skipped, never guessed).
const sideFixture = (slot, tick) => {
  if (slot === 7 && tick >= 2400 && tick < 2600) return '';
  const firstHalfCT = slot < 5;
  const swapped = tick >= 1000 && tick < 2000; // second half only
  const ct = swapped ? !firstHalfCT : firstHalfCT;
  return ct ? 'ct' : 't';
};
const hiddenOf = (hiddenSlots) => (i) => (hiddenSlots.includes(i) ? 'hidden' : 'shown');
const hiddenAt = (maker, tick, hiddenSlots) =>
  teamMakerHidden({ maker, tick, slots: 10, tintOf: hiddenOf(hiddenSlots), sideAt: sideFixture });

test('teamMakerHidden: hidden CT (slots 0-4), plant by T and defuse by CT, first half and second half', () => {
  const ctHidden = [0, 1, 2, 3, 4];
  // First half: CT is slots 0-4, so CT is hidden; T is not.
  assert.equal(hiddenAt('CT', 500, ctHidden), true, 'defuse by CT in first half is hidden');
  assert.equal(hiddenAt('T', 500, ctHidden), false, 'plant by T in first half is shown');
  // Second half: sides swap; the hidden slots are now on T.
  assert.equal(hiddenAt('T', 1500, ctHidden), true, 'plant by T in second half is hidden');
  assert.equal(hiddenAt('CT', 1500, ctHidden), false, 'defuse by CT in second half is shown');
});

test('teamMakerHidden: hidden T (slots 5-9), the same halves swapped', () => {
  const tHidden = [5, 6, 7, 8, 9];
  assert.equal(hiddenAt('T', 500, tHidden), true, 'plant by T in first half is hidden');
  assert.equal(hiddenAt('CT', 500, tHidden), false, 'defuse by CT in first half is shown');
  assert.equal(hiddenAt('CT', 1500, tHidden), true, 'defuse by CT in second half is hidden');
  assert.equal(hiddenAt('T', 1500, tHidden), false, 'plant by T in second half is shown');
});

test('teamMakerHidden: overtime swaps back, and a slot with no side at that tick is skipped', () => {
  // Overtime (tick 2500): slots 0-4 are back on CT, so a hidden CT slot 0 counts.
  assert.equal(hiddenAt('CT', 2500, [0]), true);
  // Slot 7 alone hidden, no side at tick 2500: nothing to match, so not hidden.
  assert.equal(hiddenAt('T', 2500, [7]), false);
  assert.equal(hiddenAt('CT', 2500, [7]), false);
});

test('teamMakerHidden: no hidden team, or an unknown maker, is never hidden', () => {
  assert.equal(hiddenAt('CT', 500, []), false);
  assert.equal(hiddenAt('', 500, [0, 1, 2, 3, 4]), false);
});
