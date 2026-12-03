// Pins the enemy-visibility flag (lib/replay/encounterwindows.js). Run from
// src/frontend: node --test src/lib/replay/encounterwindows.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { isVisibleToEnemyAt, rangesForPlayer } from './encounterwindows.js';

const ALL = [
  { steam_id: '100', round: 1, start_tick: 10, end_tick: 20 },
  { steam_id: '100', round: 1, start_tick: 40, end_tick: 50 },
  { steam_id: '200', round: 1, start_tick: 10, end_tick: 20 },
  { steam_id: '100', round: 2, start_tick: 3, end_tick: 4 },
];
const P100 = rangesForPlayer(ALL, '100');

test('inside a merged range is visible', () => {
  assert.equal(isVisibleToEnemyAt(P100, 15), true);
  assert.equal(isVisibleToEnemyAt(P100, 45), true);
});

test('the start tick is visible (inclusive)', () => {
  assert.equal(isVisibleToEnemyAt(P100, 10), true);
});

test('the end tick is visible (inclusive)', () => {
  assert.equal(isVisibleToEnemyAt(P100, 20), true);
});

test('outside every range is not visible', () => {
  assert.equal(isVisibleToEnemyAt(P100, 9), false);
  assert.equal(isVisibleToEnemyAt(P100, 30), false);
  assert.equal(isVisibleToEnemyAt(P100, 51), false);
});

test('the other side of the pair has its own ranges', () => {
  assert.equal(isVisibleToEnemyAt(rangesForPlayer(ALL, '200'), 15), true);
  assert.equal(isVisibleToEnemyAt(rangesForPlayer(ALL, '200'), 45), false);
});

test('an unknown player is not visible', () => {
  assert.equal(isVisibleToEnemyAt(rangesForPlayer(ALL, '999'), 15), false);
  assert.equal(isVisibleToEnemyAt(undefined, 15), false);
});

test('rangesForPlayer scopes to one round when given one', () => {
  const r2 = rangesForPlayer(ALL, '100', 2);
  assert.deepEqual(r2, [{ steam_id: '100', round: 2, start_tick: 3, end_tick: 4 }]);
  assert.equal(isVisibleToEnemyAt(r2, 15), false);
  assert.equal(isVisibleToEnemyAt(r2, 3), true);
});
