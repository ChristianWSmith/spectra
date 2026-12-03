// Pins voiceLevel (lib/replay/voicelevel.js): the gain a player's voice
// gets from its own slider times its team's. Run from src/frontend:
// node --test src/lib/replay/voicelevel.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { voiceLevel, clampPct } from './voicelevel.js';

test('both sliders at 100 is unattenuated (1)', () => {
  assert.equal(voiceLevel(100, 100), 1);
});

test('either slider at 0 silences the voice (0)', () => {
  assert.equal(voiceLevel(0, 100), 0);
  assert.equal(voiceLevel(100, 0), 0);
});

test('one slider at 50 halves the level', () => {
  assert.equal(voiceLevel(50, 100), 0.5);
  assert.equal(voiceLevel(100, 50), 0.5);
});

test('both at 50 multiply to a quarter', () => {
  assert.equal(voiceLevel(50, 50), 0.25);
});

test('a missing team slider counts as 100 (player alone decides)', () => {
  assert.equal(voiceLevel(30, undefined), 0.3);
});

test('out-of-range and non-numeric values clamp', () => {
  assert.equal(voiceLevel(250, 100), 1);
  assert.equal(voiceLevel(-5, 100), 0);
  assert.equal(voiceLevel('abc', 100), 1);
});

test('clampPct keeps 0..100 and uses the fallback for junk', () => {
  assert.equal(clampPct(42), 42);
  assert.equal(clampPct(null, 7), 7);
  assert.equal(clampPct(101), 100);
});
