// Tests for the window-versus-baseline presentation (profilecompare.js). The
// difference is a metric from the server; these tests check that the view
// shows the returned value and that the module computes none.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import * as compare from './profilecompare.js';
import { comparisonState, formatRatePoints, deltaTone } from './profilecompare.js';

test('any window with matches and a baseline is ok; no matches or no baseline is none', () => {
  assert.equal(comparisonState(10, true, 0.5, 0.4), 'ok');
  assert.equal(comparisonState(1, true, 0.5, 0.4), 'ok');
  assert.equal(comparisonState(0, true, 0.5, 0.4), 'none');
  assert.equal(comparisonState(40, null, 0.5, 0.4), 'none');
  assert.equal(comparisonState(40, true, null, 0.4), 'none');
  assert.equal(comparisonState(40, true, 0.5, null), 'none');
});

test('the module computes no difference: no subtraction helper is exported', () => {
  assert.equal(compare.windowDelta, undefined);
  // Comments and string literals removed, no binary minus between two operands.
  const code = readFileSync(new URL('./profilecompare.js', import.meta.url), 'utf8')
    .replace(/\/\/.*$/gm, '')
    .replace(/'[^']*'|`[^`]*`/g, '');
  assert.doesNotMatch(code, /[\w)\]]\s*-\s*[\w(]/);
});

test('the view shows the server difference as signed points', () => {
  // The server's winRateDelta for window 1 vs all_other is 0.4 (1.0 - 0.6).
  assert.equal(formatRatePoints(0.4, 'pts'), '+40 pts');
  assert.equal(formatRatePoints(-0.03, 'pts'), '-3 pts');
  assert.equal(formatRatePoints(0, 'pts'), '0');
  assert.equal(formatRatePoints(0.001, 'pts'), '0');
  assert.equal(formatRatePoints(null, 'pts'), '');
});

test('tone follows the sign of the returned difference, and zero has no tone', () => {
  assert.equal(deltaTone(0.06), 'good');
  assert.equal(deltaTone(-0.06), 'bad');
  assert.equal(deltaTone(0), '');
  assert.equal(deltaTone(0.001), '');
  assert.equal(deltaTone(null), '');
});
