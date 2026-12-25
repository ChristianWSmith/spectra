// The last-seen question mark logic (questionmark.js). Ranges are one player's
// inclusive enemy-visibility ranges, merged (a gap of at least one tick between
// two ranges). At 64 ticks a second, the 7 s fade is 448 ticks.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { questionMarkAt, QUESTION_MARK_SECONDS } from './questionmark.js';

const R = 64;
const ONE = [{ start_tick: 100, end_tick: 200 }];
const TWO = [
  { start_tick: 100, end_tick: 200 },
  { start_tick: 300, end_tick: 400 },
];

test('the mark appears at the transition, alpha 1, at the last-seen tick', () => {
  assert.deepEqual(questionMarkAt(ONE, 201, R), { tick: 200, alpha: 1 });
});

test('the mark fades linearly over 7 s of game time', () => {
  assert.equal(QUESTION_MARK_SECONDS, 7);
  // 3.5 s after the transition (224 ticks at 64 Hz) is half faded.
  assert.equal(questionMarkAt(ONE, 201 + 224, R).alpha, 0.5);
  // 1 s after the transition: 1 - 1/7.
  assert.equal(questionMarkAt(ONE, 201 + 64, R).alpha, 1 - 1 / 7);
  // The last tick before the fade ends is still drawn, nearly transparent.
  const late = questionMarkAt(ONE, 201 + 447, R);
  assert.ok(late && late.alpha > 0 && late.alpha < 0.01, `last tick alpha ${late && late.alpha}`);
  // At 7 s it is gone.
  assert.equal(questionMarkAt(ONE, 201 + 448, R), null);
});

test('the fade follows the tick rate (game time, not ticks)', () => {
  // At 128 Hz the 7 s fade is 896 ticks, so 448 ticks is half faded.
  assert.equal(questionMarkAt(ONE, 201 + 448, 128).alpha, 0.5);
  assert.equal(questionMarkAt(ONE, 201 + 896, 128), null);
});

test('a re-sighting by any shown player removes the mark at once', () => {
  assert.notEqual(questionMarkAt(TWO, 299, R), null, 'still faded-in just before the re-sighting');
  assert.equal(questionMarkAt(TWO, 300, R), null, 'the re-sighting tick: no mark');
  assert.equal(questionMarkAt(TWO, 350, R), null, 'visible during the window: no mark');
});

test('a re-sighting during the fade removes the mark, even with fade time left', () => {
  // Seen again 1 s into the fade, well before the 7 s end.
  const seen = [
    { start_tick: 100, end_tick: 200 },
    { start_tick: 201 + 64, end_tick: 500 },
  ];
  assert.equal(questionMarkAt(seen, 201 + 64, R), null);
});

test('the window end is inclusive: the last visible tick has no mark, the next tick does', () => {
  assert.equal(questionMarkAt(ONE, 200, R), null);
  assert.ok(questionMarkAt(ONE, 201, R));
});

test('first sighting and round start create no mark', () => {
  assert.equal(questionMarkAt(ONE, 50, R), null, 'before the first sighting');
  assert.equal(questionMarkAt(ONE, 100, R), null, 'at the first sighting');
  assert.equal(questionMarkAt([{ start_tick: 0, end_tick: 50 }], 0, R), null, 'a window opening at the round start');
  assert.equal(questionMarkAt([{ start_tick: 0, end_tick: 50 }], 60, R).tick, 50, 'a later transition still marks');
});

test('one mark per player: the latest transition wins', () => {
  const three = [
    { start_tick: 100, end_tick: 200 },
    { start_tick: 300, end_tick: 400 },
    { start_tick: 500, end_tick: 600 },
  ];
  assert.deepEqual(questionMarkAt(three, 601, R), { tick: 600, alpha: 1 });
  assert.deepEqual(questionMarkAt(TWO, 401, R), { tick: 400, alpha: 1 });
});

test('no ranges, bad tick rate, or a bad tick: no mark', () => {
  assert.equal(questionMarkAt([], 500, R), null);
  assert.equal(questionMarkAt(null, 500, R), null);
  assert.equal(questionMarkAt(ONE, 201, 0), null);
  assert.equal(questionMarkAt(ONE, NaN, R), null);
});

test('a death removes the mark at the death tick, and it does not come back for that death', () => {
  // Visible 100..200, the mark would run from 201. The player dies at tick 250.
  const gate = { roundStart: null, deathTicks: [250] };
  assert.ok(questionMarkAt(ONE, 249, R, gate), 'still marked just before the death');
  assert.equal(questionMarkAt(ONE, 250, R, gate), null, 'gone at the death tick');
  assert.equal(questionMarkAt(ONE, 300, R, gate), null, 'does not return later in the fade');
  // The death gate is the same with no gate at all: the mark is there without the death.
  assert.ok(questionMarkAt(ONE, 300, R));
});

test('a death before the round start does not clear the new round', () => {
  // The sighting 100..200 is in the previous round (the round starts at 210): its mark is cleared,
  // and a death at 150 (also the previous round) does not matter.
  assert.equal(questionMarkAt(ONE, 201, R, { roundStart: 210, deathTicks: [150] }), null);
  // A sighting in the new round (300..400) is marked, and a death before its round start is ignored.
  assert.ok(questionMarkAt(TWO, 401, R, { roundStart: 250, deathTicks: [150] }));
});

test('round start clears every mark from the previous round', () => {
  // The mark from the 100..200 window is cleared at round start 220, even though it is still in
  // its 7 s fade there (201 + 1 s).
  assert.ok(questionMarkAt(ONE, 201 + 64, R), 'no gate: the mark is still faded in');
  assert.equal(questionMarkAt(ONE, 201 + 64, R, { roundStart: 220, deathTicks: [] }), null);
  assert.equal(questionMarkAt(ONE, 220, R, { roundStart: 220, deathTicks: [] }), null, 'at the round start tick');
});

test('a sighting in the new round still marks after a round start', () => {
  // Round starts at 500; the player is seen 510..520 and then leaves.
  const next = [{ start_tick: 510, end_tick: 520 }];
  assert.deepEqual(questionMarkAt(next, 521, R, { roundStart: 500, deathTicks: [] }), { tick: 520, alpha: 1 });
});
