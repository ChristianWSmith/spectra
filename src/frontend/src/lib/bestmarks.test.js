// Tests for lib/bestmarks.js: the best marks of a table (the lowest or highest stored value per metric, and
// the cells that hold it).
import test from 'node:test';
import assert from 'node:assert/strict';

import { bestMarks, isBestMark, markBestFn, bestDimMarks, isBestDim } from './bestmarks.js';
import { cellValue } from './metricstate.js';

const fresh = (pairs) => ({ state: 'fresh', map: new Map(pairs) });
const players = [{ steam: 'a' }, { steam: 'b' }, { steam: 'c' }];

test('cellValue is the stored value of a fresh unit, else null', () => {
  assert.equal(cellValue(fresh([['a', 4]]), 'a'), 4);
  assert.equal(cellValue(fresh([['a', 4]]), 'b'), null);
  assert.equal(cellValue({ state: 'processing', map: new Map([['a', 4]]) }, 'a'), null);
  assert.equal(cellValue(undefined, 'a'), null);
});

test('bestMarks takes the highest, or the lowest where the metric is lower-is-better; a metric with no value has none', () => {
  const units = { kills: fresh([['a', 3], ['b', 7], ['c', 7]]), deaths: fresh([['a', 3], ['b', 1]]), empty: fresh([]) };
  const bests = bestMarks(['kills', 'deaths', 'empty'], players, (m) => units[m], new Set(['deaths']));
  assert.equal(bests.get('kills'), 7);
  assert.equal(bests.get('deaths'), 1);
  assert.equal(bests.has('empty'), false);
});

test('isBestMark marks every tied cell holding the best value', () => {
  const kills = fresh([['a', 3], ['b', 7], ['c', 7]]);
  const bests = bestMarks(['kills'], players, () => kills, new Set());
  assert.equal(isBestMark(bests, 'kills', kills, 'b'), true);
  assert.equal(isBestMark(bests, 'kills', kills, 'c'), true);
  assert.equal(isBestMark(bests, 'kills', kills, 'a'), false);
});

test('markBestFn is the isBest test of a player list', () => {
  const kills = fresh([['a', 3], ['b', 7]]);
  const isBest = markBestFn(['kills'], players, () => kills, new Set());
  assert.equal(isBest('kills', 'b'), true);
  assert.equal(isBest('kills', 'a'), false);
  assert.equal(isBest('kills', 'c'), false);
});

test('bestDimMarks and isBestDim: the best value per (metric, dim) over the fresh rows, lowest where lower-is-better', () => {
  const unit = {
    state: 'fresh',
    map: new Map(),
    rows: [
      { subject: 'a', dim: 'ak', value: 2 },
      { subject: 'b', dim: 'ak', value: 2 },
      { subject: 'a', dim: 'ak2', value: 9 },
      { subject: 'a', dim: '', value: 0 },
    ],
  };
  const bests = bestDimMarks(['ttk'], () => unit, new Set(['ttk']));
  assert.equal(isBestDim(bests, 'ttk', 'ak', 2), true);
  assert.equal(isBestDim(bests, 'ttk', 'ak2', 9), true);
  assert.equal(isBestDim(bests, 'ttk', 'ak', 3), false);
  const higher = bestDimMarks(['acc'], () => unit, new Set());
  assert.equal(isBestDim(higher, 'acc', 'ak', 2), true);
});
