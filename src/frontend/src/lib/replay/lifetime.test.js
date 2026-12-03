// Pins remainingLifetimeFraction (lib/replay/lifetime.js): the white
// overlay's wedge covers exactly the share of a smoke/fire lifetime still
// ahead of the playhead. Run from src/frontend: node --test src/lib/replay/lifetime.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { remainingLifetimeFraction } from './lifetime.js';

test('start of the effect is fully remaining (1)', () => {
  assert.equal(remainingLifetimeFraction(1000, 2000, 1000), 1);
});

test('midpoint is half remaining (0.5)', () => {
  assert.equal(remainingLifetimeFraction(1000, 2000, 1500), 0.5);
});

test('end of the effect has nothing remaining (0)', () => {
  assert.equal(remainingLifetimeFraction(1000, 2000, 2000), 0);
});

test('a playhead before the start clamps to 1', () => {
  assert.equal(remainingLifetimeFraction(1000, 2000, 400), 1);
});

test('a playhead after the end clamps to 0', () => {
  assert.equal(remainingLifetimeFraction(1000, 2000, 2600), 0);
});

test('a zero-length effect has no lifetime to show (0)', () => {
  assert.equal(remainingLifetimeFraction(1000, 1000, 1000), 0);
  assert.equal(remainingLifetimeFraction(1000, 1000, 900), 0);
});

test('an inverted or non-finite span has no lifetime to show (0)', () => {
  assert.equal(remainingLifetimeFraction(2000, 1000, 1500), 0);
  assert.equal(remainingLifetimeFraction(NaN, 2000, 1500), 0);
  assert.equal(remainingLifetimeFraction(1000, 2000, NaN), 0);
});
