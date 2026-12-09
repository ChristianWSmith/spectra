// Tests for lib/rings.js: the arcs of a pie or a ring.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ringSlices } from './rings.js';

test('ringSlices gives each value its share of the circumference, one after another', () => {
  const [a, b] = ringSlices([1, 3], 10);
  const c = 2 * Math.PI * 10;
  assert.equal(a.i, 0);
  assert.ok(Math.abs(a.len - 0.25 * c) < 1e-9 && a.off === 0);
  assert.ok(Math.abs(b.len - 0.75 * c) < 1e-9 && Math.abs(b.off + 0.25 * c) < 1e-9);
});

test('ringSlices over a total of 1 makes a rate a dash of its own share', () => {
  const [s] = ringSlices([0.5], 42, 1);
  assert.ok(Math.abs(s.len - 0.5 * 2 * Math.PI * 42) < 1e-9);
});
