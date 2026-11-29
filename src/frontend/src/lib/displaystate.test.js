// Tests for the display-state vocabulary (DESIGN 7.3; Q1, Q15). Run: node --test src/lib/displaystate.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { DASH } from './fmt.js';
import { cellState, cellText } from './displaystate.js';

test('a finite number is a value, zero included', () => {
  assert.equal(cellState({ value: 0 }), 'value');
  assert.equal(cellText({ value: 0, format: (v) => `${v}%` }), '0%');
});

test('NULL is no data: a dash', () => {
  assert.equal(cellState({ value: null }), 'no-data');
  assert.equal(cellText({ value: null }), DASH);
  assert.equal(cellText({ value: undefined }), DASH);
  assert.equal(cellText({ value: NaN }), DASH);
});

test('a value is shown as computed, with no confidence mark', () => {
  assert.equal(cellText({ value: 0.5, format: (v) => String(v) }), '0.5');
  assert.equal(cellText({ value: 2, format: (v) => String(v) }), '2');
});
