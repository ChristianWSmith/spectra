// Tests for lib/chartgeom.js: the SVG path of a line chart series.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { linePath, xOf, yOf } from './chartgeom.js';

test('xOf and yOf place a slot and a value on the box', () => {
  assert.equal(xOf(0, 4, 100), 12.5);
  assert.equal(xOf(0, 0, 100), 0);
  assert.equal(yOf(5, 10, { h: 20, padTop: 2, padBottom: 2 }), 10);
  assert.equal(yOf(10, 10, { h: 20 }), 0);
});

test('linePath draws the points at their slot centres, scaled to the maximum', () => {
  assert.equal(linePath([0, 10], { w: 100, h: 20, max: 10 }), 'M25.0,20.0 L75.0,0.0');
});

test('linePath with one point draws it twice, and an empty range is the empty path', () => {
  assert.equal(linePath([5], { n: 1, w: 10, h: 10, max: 5 }), 'M5.0,0.0 L5.0,0.0');
  assert.equal(linePath([], { n: 0, w: 10, h: 10, max: 1 }), '');
});

test('linePath keeps the top and bottom padding clear and draws only the range asked', () => {
  assert.equal(linePath([10, 5, 0], { n: 3, w: 30, h: 20, padTop: 2, padBottom: 2, max: 10, from: 1, to: 2 }), 'M15.0,10.0 L25.0,18.0');
});

test('linePath breaks at a missing value: a null is a gap, never drawn as 0', () => {
  // Slots 0 and 2 are present; slot 1 is null and lifts the pen, so each point is its own run (drawn twice).
  assert.equal(linePath([10, null, 10], { n: 3, w: 30, h: 20, max: 10 }), 'M5.0,0.0 L5.0,0.0 M25.0,0.0 L25.0,0.0');
  // A present run after a gap starts with a move, and a lone present point is still drawn twice.
  assert.equal(linePath([null, 0, 10], { n: 3, w: 30, h: 20, max: 10 }), 'M15.0,20.0 L25.0,0.0');
  assert.equal(linePath([null, null], { n: 2, w: 20, h: 20, max: 10 }), '');
});
