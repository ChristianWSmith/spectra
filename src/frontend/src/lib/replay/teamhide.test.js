// Pins the per-slot radar decision for a hidden team (lib/replay/teamhide.js).
// Run from src/frontend: node --test src/lib/replay/teamhide.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { radarShowsSlot } from './teamhide.js';
import { rangesForPlayer } from './encounterwindows.js';

const RANGES = [
  { steam_id: '100', round: 1, start_tick: 10, end_tick: 20 },
  { steam_id: '100', round: 1, start_tick: 40, end_tick: 50 },
];

test('a shown team is always drawn, whatever its ranges say', () => {
  assert.equal(radarShowsSlot(false, RANGES, 15), true);
  assert.equal(radarShowsSlot(false, RANGES, 30), true);
  assert.equal(radarShowsSlot(false, [], 30), true);
  assert.equal(radarShowsSlot(false, undefined, 0), true);
});

test('a hidden team is drawn only inside one of its visibility ranges (inclusive ends)', () => {
  assert.equal(radarShowsSlot(true, RANGES, 10), true);
  assert.equal(radarShowsSlot(true, RANGES, 20), true);
  assert.equal(radarShowsSlot(true, RANGES, 45), true);
  assert.equal(radarShowsSlot(true, RANGES, 9), false);
  assert.equal(radarShowsSlot(true, RANGES, 21), false);
  assert.equal(radarShowsSlot(true, RANGES, 30), false);
});

test('a hidden team player with NO ranges is hidden', () => {
  assert.equal(radarShowsSlot(true, [], 15), false);
  assert.equal(radarShowsSlot(true, undefined, 15), false);
  assert.equal(radarShowsSlot(true, null, 15), false);
});

test('the round-scoped ranges feed the same decision (rangesForPlayer then the gate)', () => {
  const all = [
    { steam_id: '100', round: 1, start_tick: 10, end_tick: 20 },
    { steam_id: '100', round: 2, start_tick: 300, end_tick: 320 },
    { steam_id: '200', round: 1, start_tick: 10, end_tick: 20 },
  ];
  // Tick 310 is only visible in round 2; the round-1 scope must not see it.
  assert.equal(radarShowsSlot(true, rangesForPlayer(all, '100', 1), 310), false);
  assert.equal(radarShowsSlot(true, rangesForPlayer(all, '100', 2), 310), true);
  // A player with no rows at all is hidden on a hidden team.
  assert.equal(radarShowsSlot(true, rangesForPlayer(all, '999', 1), 15), false);
});
