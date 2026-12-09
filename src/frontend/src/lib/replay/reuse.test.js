// Node tests for the identity-preserving derived helpers (reuse.js).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { reuseIfEqual, shallowEqualRecord, mapsShallowEqual } from './reuse.js';

test('reuseIfEqual keeps prev identity when every field is equal', () => {
  const prev = { a: 1, b: 'x', c: null };
  const next = { a: 1, b: 'x', c: null };
  assert.equal(reuseIfEqual(prev, next), prev);
});

test('reuseIfEqual returns next when a field differs', () => {
  const prev = { a: 1, b: 'x' };
  const next = { a: 2, b: 'x' };
  assert.equal(reuseIfEqual(prev, next), next);
});

test('reuseIfEqual returns next when the key set differs', () => {
  const prev = { a: 1 };
  const next = { a: 1, extra: undefined };
  assert.equal(reuseIfEqual(prev, next), next);
  const renamed = { a: 1, c: 2 };
  assert.equal(reuseIfEqual({ a: 1, b: 2 }, renamed), renamed);
});

test('reuseIfEqual reuses a nested record whose fields are equal', () => {
  const prev = { state: { hp: 100, armor: 0 }, alive: true };
  const next = { state: { hp: 100, armor: 0 }, alive: true };
  const stateRef = prev.state;
  assert.equal(reuseIfEqual(prev, next), prev);
  assert.equal(next.state, stateRef);
});

test('reuseIfEqual returns next when a nested record differs', () => {
  const prev = { state: { hp: 100 } };
  const next = { state: { hp: 90 } };
  assert.equal(reuseIfEqual(prev, next), next);
});

test('reuseIfEqual keeps identity of a shared reference field', () => {
  const shared = { k: 1 };
  assert.equal(reuseIfEqual({ s: shared }, { s: shared }).s, shared);
});

test('reuseIfEqual with no prev returns next', () => {
  const next = { a: 1 };
  assert.equal(reuseIfEqual(undefined, next), next);
  assert.equal(reuseIfEqual(null, next), next);
});

test('shallowEqualRecord compares Object.is per field', () => {
  assert.equal(shallowEqualRecord({ a: NaN }, { a: NaN }), true);
  assert.equal(shallowEqualRecord({ a: 0 }, { a: -0 }), false);
  assert.equal(shallowEqualRecord([1], [1]), false);
  assert.equal(shallowEqualRecord(null, {}), false);
});

test('mapsShallowEqual: same content in a fresh Map is equal', () => {
  const a = new Map([['76561', { kills: 3, deaths: 1 }]]);
  const b = new Map([['76561', { kills: 3, deaths: 1 }]]);
  assert.equal(mapsShallowEqual(a, b), true);
});

test('mapsShallowEqual: a changed value, key or size is not equal', () => {
  const a = new Map([['1', { kills: 3 }]]);
  assert.equal(mapsShallowEqual(a, new Map([['1', { kills: 4 }]])), false);
  assert.equal(mapsShallowEqual(a, new Map([['2', { kills: 3 }]])), false);
  assert.equal(mapsShallowEqual(a, new Map()), false);
  assert.equal(mapsShallowEqual(a, {}), false);
});
