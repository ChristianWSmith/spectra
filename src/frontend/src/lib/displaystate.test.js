// Tests for the display-state vocabulary (DESIGN 7.3; Q1, Q15). Run: node --test src/lib/displaystate.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { DASH } from './fmt.js';
import { INSUFFICIENT, cellState, cellText, smallSample, hatchedZone } from './displaystate.js';

test('a finite number is a value, zero included', () => {
  assert.equal(cellState({ value: 0 }), 'value');
  assert.equal(cellText({ value: 0, format: (v) => `${v}%` }), '0%');
});

test('NULL with no insufficiency flag is no data: a dash', () => {
  assert.equal(cellState({ value: null }), 'no-data');
  assert.equal(cellText({ value: null }), DASH);
  assert.equal(cellText({ value: undefined }), DASH);
  assert.equal(cellText({ value: NaN }), DASH);
});

test('NULL flagged insufficient is the tilde (Q1, Q15)', () => {
  assert.equal(INSUFFICIENT, '~');
  assert.equal(cellState({ value: null, insufficient: true }), 'insufficient');
  assert.equal(cellText({ value: null, insufficient: true }), '~');
});

test('a value is never shown with its unavailable mark', () => {
  assert.equal(cellText({ value: 0.5, insufficient: true, format: (v) => String(v) }), '0.5');
});

test('small-sample badge covers denominators 3 to 9', () => {
  assert.equal(smallSample(2), false);
  assert.equal(smallSample(3), true);
  assert.equal(smallSample(9), true);
  assert.equal(smallSample(10), false);
});

test('hatched zone is fewer than five events', () => {
  assert.equal(hatchedZone(4), true);
  assert.equal(hatchedZone(5), false);
  assert.equal(hatchedZone(NaN), false);
});
