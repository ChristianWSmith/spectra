// The percent rings' scale: a percent metric's stored value is a 0..1 fraction, and a ring (RateRing,
// Donut) draws and formats the 0..100 value. ringPres is the one scaling, and every map ring goes
// through it, so a 70% win rate reads "70%" and not "0.7%".
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ringPres } from './fmt.js';
import { fmtPercent } from './fmt.js';

test('a 0..1 win rate scales to the 0..100 ring value and reads as its percent', () => {
  const pres = ringPres({ kind: 'value', value: 0.7 });
  assert.equal(pres.kind, 'value');
  assert.equal(pres.value, 70);
  assert.equal(fmtPercent(pres.value), '70%');
});

test('a fraction of zero and one scale to 0 and 100', () => {
  assert.equal(ringPres({ kind: 'value', value: 0 }).value, 0);
  assert.equal(ringPres({ kind: 'value', value: 1 }).value, 100);
});

test('cells that are not a value pass through unchanged', () => {
  for (const pres of [{ kind: 'nodata' }, { kind: 'pending' }, { kind: 'failed' }]) {
    assert.deepEqual(ringPres(pres), pres);
  }
});
