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
