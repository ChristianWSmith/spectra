// Tests for lib/series.js: the list arithmetic the charts and panels share.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { rollingMean, positiveMax, percentOfMax, zipLongest, runsBy, nullableRatio, nullableSum, sumDims, weightedRate } from './series.js';

test('rollingMean is null until w values exist, then the mean of the last w', () => {
  assert.deepEqual(rollingMean([1, 2, 3, 4], 2), [null, 1.5, 2.5, 3.5]);
  assert.deepEqual(rollingMean([3], 2), [null]);
});

test('rollingMean is null for any window holding a missing value, never a mean that counts it as 0', () => {
  assert.deepEqual(rollingMean([1, null, 3, 4], 2), [null, null, null, 3.5]);
  assert.deepEqual(rollingMean([2, 4, null], 2), [null, 3, null]);
});

test('positiveMax is the largest value, or 1 when none is above zero', () => {
  assert.equal(positiveMax([2, 7, 4]), 7);
  assert.equal(positiveMax([]), 1);
  assert.equal(positiveMax([0, -3]), 1);
});

test('percentOfMax scales to 0..100 and clamps; no value or no maximum is null', () => {
  assert.equal(percentOfMax(0.5, 2), 25);
  assert.equal(percentOfMax(3, 2), 100);
  assert.equal(percentOfMax(-1, 2), 0);
  assert.equal(percentOfMax(null, 2), null);
  assert.equal(percentOfMax(1, 0), null);
});

test('zipLongest pairs by position to the longer length, with undefined past the end', () => {
  assert.deepEqual(zipLongest([1, 2, 3], ['a']), [
    [1, 'a'],
    [2, undefined],
    [3, undefined],
  ]);
});

test('runsBy splits a list into runs of consecutive equal keys', () => {
  assert.deepEqual(runsBy([1, 1, 2, 1], (x) => x), [
    { key: 1, items: [1, 1] },
    { key: 2, items: [2] },
    { key: 1, items: [1] },
  ]);
  assert.deepEqual(runsBy([], (x) => x), []);
});

test('nullableRatio and nullableSum are null when a part is missing', () => {
  assert.equal(nullableRatio(4, 2), 2);
  assert.equal(nullableRatio(4, 0), null);
  assert.equal(nullableRatio(null, 2), null);
  assert.equal(nullableSum(1, 2), 3);
  assert.equal(nullableSum(null, 2), null);
});

test('sumDims adds the values, or is null when none is present or any is missing (no partial total)', () => {
  assert.equal(sumDims([1, 2]), 3);
  assert.equal(sumDims([1, null, 2]), null);
  assert.equal(sumDims([null, null]), null);
  assert.equal(sumDims([]), null);
});

test('weightedRate is the ratio of the totals over the pairs with a positive denominator', () => {
  assert.equal(weightedRate([{ den: 2, num: 1 }, { den: 2, num: 3 }, { den: 0, num: 5 }]), 1);
  assert.equal(weightedRate([{ den: null, num: 1 }, { den: 0, num: 1 }]), null);
});

test('weightedRate leaves out a pair whose numerator or denominator is missing, never counting it as 0', () => {
  // The pair with a null num is excluded, so the rate is 1/2 and not 1/4.
  assert.equal(weightedRate([{ den: 2, num: 1 }, { den: 2, num: null }]), 0.5);
  assert.equal(weightedRate([{ den: 2, num: 1 }, { den: null, num: 9 }]), 0.5);
  assert.equal(weightedRate([{ den: 2, num: null }]), null);
});
