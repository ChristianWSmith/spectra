// lib/replay/sides.js — the stored-side lookups Replay presents: a player's side in a round
// (meta.roundSides) and a team's side in a round (the analysis teams rows). Pure; no fixtures
// beyond these rows. Run: node --test src/lib/replay/sides.test.js
import test from 'node:test';
import assert from 'node:assert/strict';

import { sideIndex } from './sides.js';

// Two counted rounds before a halftime swap and one after: rounds 1-2 start at 100 and 200.
const ROUNDS = [
  { number: 1, startTick: 100, endTick: 199 },
  { number: 2, startTick: 200, endTick: 299 },
  { number: 3, startTick: 300, endTick: 399 },
];
const ROUND_SIDES = [
  { round: 1, steamId: 'A', side: 't' },
  { round: 3, steamId: 'A', side: 'ct' },
  { round: 1, steamId: 'B', side: 'ct' },
  { round: 2, steamId: 'B', side: '' }, // an unknown side is no side
];
// The team with final side 'ct' was on T in round 1, CT in round 3; 't' the other way round.
const TEAMS = [
  { round: 1, teamOnCT: 't', teamOnT: 'ct', winner: 't' },
  { round: 3, teamOnCT: 'ct', teamOnT: 't', winner: '' },
];

test('playerSide: the stored side of the player in the round, never a guess', () => {
  const idx = sideIndex({ rounds: ROUNDS, roundSides: ROUND_SIDES, teams: TEAMS });
  assert.equal(idx.playerSide('A', 1), 't');
  assert.equal(idx.playerSide('A', 3), 'ct');
  assert.equal(idx.playerSide('A', 2), '', 'no row for the round');
  assert.equal(idx.playerSide('B', 2), '', 'an unknown stored side stays unknown');
  assert.equal(idx.playerSide('C', 1), '', 'an unknown player');
  assert.equal(idx.playerSide('A', null), '', 'no round');
  assert.equal(idx.playerSide('', 1), '', 'no steam id');
});

test('teamSide: the side a team (its final-side key) held in the round, from the teams rows', () => {
  const idx = sideIndex({ rounds: ROUNDS, roundSides: ROUND_SIDES, teams: TEAMS });
  assert.equal(idx.teamSide('ct', 1), 't');
  assert.equal(idx.teamSide('t', 1), 'ct');
  assert.equal(idx.teamSide('ct', 3), 'ct');
  assert.equal(idx.teamSide('ct', 2), '', 'no teams row for the round');
  assert.equal(idx.teamSide('x', 1), '', 'not a team key');
});

test('pending analysis: no teams rows, so no team side (the player side still answers)', () => {
  for (const teams of [[], null, undefined]) {
    const idx = sideIndex({ rounds: ROUNDS, roundSides: ROUND_SIDES, teams });
    assert.equal(idx.teamSide('ct', 1), '');
    assert.equal(idx.playerSide('A', 1), 't');
  }
});

test('roundOfTick: the counted round a tick falls in, or null before the first round', () => {
  const idx = sideIndex({ rounds: ROUNDS, roundSides: [], teams: [] });
  assert.equal(idx.roundOfTick(150), 1);
  assert.equal(idx.roundOfTick(200), 2);
  assert.equal(idx.roundOfTick(399), 3);
  assert.equal(idx.roundOfTick(50), null);
  assert.equal(sideIndex({ rounds: null, roundSides: [], teams: [] }).roundOfTick(150), null);
});
