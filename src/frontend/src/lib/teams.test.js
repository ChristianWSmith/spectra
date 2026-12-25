// JS fixture for the team_<player> synthesis — the cross-layer twin of
// Go's store.synthCaptains (internal/store/team_captains.go,
// TestSynthCaptains): SAME inputs, SAME outputs, SAME tie-break (lowest
// SteamID per side, then name), so the JS display surfaces (lib/teams.js)
// and the backend's stored team_captains render agree. The Go test's
// comment names this file as its fixture.
// Run: node --test src/lib/teams.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { synthTeamName, teamNames, scoreline, teamClass, playerTeamClass, playerSideAt, roundCutClasses, hiddenFinalSideOf, teamIdentityRole, sideRole, teamNameClass } from './teams.js';

// The stored per-round sides (meta.roundSides: round_player_sides) playerSideAt reads:
// A00 was T in rounds 1-12 and CT from 13; B00 CT in 1-12 and T from 13 on.
const ROUND_SIDES = [
  ...Array.from({ length: 12 }, (_, i) => ({ round: i + 1, steamId: 'A00', side: 't' })),
  ...Array.from({ length: 12 }, (_, i) => ({ round: i + 13, steamId: 'A00', side: 'ct' })),
  ...Array.from({ length: 12 }, (_, i) => ({ round: i + 1, steamId: 'B00', side: 'ct' })),
  ...Array.from({ length: 12 }, (_, i) => ({ round: i + 13, steamId: 'B00', side: 't' })),
  { round: 13, steamId: 'A01', side: 'ct' },
];

// Same roster as Go's TestSynthCaptains (internal/store; models.Player →
// the JS row shape: steamId/name/side), including the sideless player that
// must never name a side.
const SB = [
  { steamId: 'B00', name: 'zed', side: 't' },
  { steamId: 'A00', name: 'kRaSnaL', side: 'ct' },
  { steamId: 'A01', name: 'lowix', side: 'ct' },
  { steamId: 'C00', name: 'sideless', side: '' },
];

test('synthTeamName picks the lowest SteamID per side (the Go twin fixture)', () => {
  // Go: store.synthCaptains picks A00 (ct) / B00 (t) → the reads show team_kRaSnaL / team_zed
  assert.equal(synthTeamName(SB, 'ct'), 'team_kRaSnaL');
  assert.equal(synthTeamName(SB, 't'), 'team_zed');
  // Sides without a player yield '' (teamNames falls back to Team 1/Team 2).
  assert.equal(synthTeamName(null, 'ct'), '');
  assert.equal(synthTeamName(SB, 'ct2'), '');
});

test('input order does not matter (callers pass store-sorted scoreboards)', () => {
  const reordered = [SB[3], SB[2], SB[1], SB[0]];
  assert.equal(synthTeamName(reordered, 'ct'), 'team_kRaSnaL');
  assert.equal(synthTeamName(reordered, 't'), 'team_zed');
});

test('tie-break: equal SteamIDs fall back to the lower name', () => {
  const tied = [
    { steamId: 'A00', name: 'zulu', side: 'ct' },
    { steamId: 'A00', name: 'alpha', side: 'ct' },
  ];
  assert.equal(synthTeamName(tied, 'ct'), 'team_alpha');
});

test('empty names never name a side', () => {
  const noNames = [{ steamId: 'A00', name: '', side: 'ct' }];
  assert.equal(synthTeamName(noNames, 'ct'), '');
});

test('teamNames: clan name wins, then synthesized, then the bare side', () => {
  assert.deepEqual(teamNames({ ctName: 'Alpha', tName: 'Bravo', players: SB }), {
    ct: 'Alpha',
    t: 'Bravo',
  });
  assert.deepEqual(teamNames({ ctName: '', tName: '', players: SB }), {
    ct: 'team_kRaSnaL',
    t: 'team_zed',
  });
  assert.deepEqual(teamNames({ ctName: '', tName: '', players: [] }), {
    ct: 'Team 1',
    t: 'Team 2',
  });
  // no-argument call stays total (both labels non-empty)
  assert.deepEqual(teamNames(), { ct: 'Team 1', t: 'Team 2' });
});

test('scoreline: THE match score line — the two teams around the final score', () => {
  // The clan names the extract recorded, exactly as the Match header shows them.
  assert.equal(scoreline({ ctName: 'Alpha', tName: 'Bravo', scoreCt: 13, scoreT: 7 }), 'Alpha 13–7 Bravo');
  // No clan names: the same team_<player> synthesis teamNames gives the header.
  assert.equal(scoreline({ scoreCt: 9, scoreT: 13, players: SB }), 'team_kRaSnaL 9–13 team_zed');
  // Nothing recorded: the neutral fallback, never an empty or guessed name.
  // A missing score is a dash (never 0, never "null"); a real 0 still reads 0.
  assert.equal(scoreline(), 'Team 1 —–— Team 2');
  assert.equal(scoreline({ scoreCt: 0, scoreT: null }), 'Team 1 0–— Team 2');
});

test('teamClass: team identity colour by FINAL side (R5)', () => {
  // The team that FINISHED on CT is team-a (yellow), the one that finished on
  // T is team-b (magenta), whatever the switch count: the colour never flips.
  assert.equal(teamClass('ct'), 'team-a');
  assert.equal(teamClass('t'), 'team-b');
  // Unknown side → no colour (never a guessed fallback).
  assert.equal(teamClass(''), '');
  assert.equal(teamClass('ct2'), '');
});

test('playerTeamClass: steam-id lookup first, exact-name fallback, else no color', () => {
  // Steam id wins when the row carries one (scoreboard/round rows).
  assert.equal(playerTeamClass(SB, 'A00', 'zed'), 'team-a'); // A00 finished ct
  assert.equal(playerTeamClass(SB, 'B00', 'kRaSnaL'), 'team-b'); // B00 finished t
  // Exact-name fallback when the id is unknown or absent (kill feed,
  // chat, first-blood names).
  assert.equal(playerTeamClass(SB, '', 'lowix'), 'team-a');
  // Unresolvable player or a player with no recorded side → ''.
  assert.equal(playerTeamClass(SB, 'missing', 'nobody'), '');
  assert.equal(playerTeamClass(SB, 'missing', 'sideless'), '');
  assert.equal(playerTeamClass(null, 'A00', 'kRaSnaL'), '');
});

test('playerTeamClass: a name keeps its team colour in every round (the side swap never moves it)', () => {
  // A00 finished CT (team-a) and was CT in round 13, T in round 1: the name
  // colour stays team-a in both. The side colour is a separate value (playerSideAt).
  for (const round of [1, 12, 13, 24]) {
    assert.equal(playerTeamClass(SB, 'A00', ''), 'team-a', `A00 in round ${round}`);
    assert.equal(playerTeamClass(SB, 'B00', ''), 'team-b', `B00 in round ${round}`);
  }
  // Name-only lookup (round/chat rows may carry only a name).
  assert.equal(playerTeamClass(SB, '', 'lowix'), 'team-a');
  assert.equal(playerTeamClass(SB, '', 'zed'), 'team-b');
});

test('playerTeamClass: unresolvable inputs stay neutral, never a guess', () => {
  assert.equal(playerTeamClass(SB, 'missing', 'nobody'), '');
  assert.equal(playerTeamClass(SB, 'C00', 'sideless'), '');
  assert.equal(playerTeamClass(null, 'A00', 'kRaSnaL'), '');
});

test('playerSideAt: the side VALUE behind the chat tag ([T]/[CT]) and the color', () => {
  // The side VALUE the chat tag spells:
  // A00 finished CT, so they were T in round 1 and CT from round 13 on.
  assert.equal(playerSideAt(SB, ROUND_SIDES, 1, 'A00', ''), 't');
  assert.equal(playerSideAt(SB, ROUND_SIDES, 12, 'A00', ''), 't');
  assert.equal(playerSideAt(SB, ROUND_SIDES, 13, 'A00', ''), 'ct');
  assert.equal(playerSideAt(SB, ROUND_SIDES, 1, 'B00', ''), 'ct');
  assert.equal(playerSideAt(SB, ROUND_SIDES, 24, 'B00', ''), 't');
  // Steam-id first, exact-name fallback (chat rows may carry only a name).
  assert.equal(playerSideAt(SB, ROUND_SIDES, 13, '', 'lowix'), 'ct');
  assert.equal(playerSideAt(SB, ROUND_SIDES, 13, '', 'zed'), 't');
});

test('playerSideAt: unknown side → "" — never a guess (no color fallback in a label)', () => {
  // Round unresolved / no rounds list → '' — unlike the COLOR, the LABEL
  // never falls back to the team's start side (that would claim a side
  // this round didn't resolve).
  assert.equal(playerSideAt(SB, ROUND_SIDES, 99, 'A00', ''), '');
  assert.equal(playerSideAt(SB, null, 1, 'A00', ''), '');
  assert.equal(playerSideAt(SB, ROUND_SIDES, 1, 'C00', ''), '');
  assert.equal(playerSideAt(SB, [], 13, 'A00', ''), '');
  // Unknown player, sideless player, no inputs at all.
  assert.equal(playerSideAt(SB, ROUND_SIDES, 13, 'missing', 'nobody'), '');
  assert.equal(playerSideAt(SB, ROUND_SIDES, 13, 'C00', 'sideless'), '');
  assert.equal(playerSideAt(null, ROUND_SIDES, 13, '', 'kRaSnaL'), '');
});

// roundCutClasses: the round button's two halves (upper-left the winning team, lower-right the side it played).
test('roundCutClasses cuts a round button into the winning team and the side it played', () => {
  assert.equal(roundCutClasses('ct', 'ct'), 'rcut rcut-team-a rcut-side-ct');
  assert.equal(roundCutClasses('t', 't'), 'rcut rcut-team-b rcut-side-t');
  // The team is the final side's team, not the side it played: a team that finished T and won on CT.
  assert.equal(roundCutClasses('ct', 't'), 'rcut rcut-team-b rcut-side-ct');
  // Unknown winner or team: that half stays neutral, never a guessed colour.
  assert.equal(roundCutClasses('', ''), 'rcut');
  assert.equal(roundCutClasses('t', ''), 'rcut rcut-side-t');
  assert.equal(roundCutClasses('', 'ct'), 'rcut rcut-team-a');
});

import { cutClassesOf, teamBlocks } from './teams.js';
test('cutClassesOf reads the stored winner and winner_team: the side that won and the winning team', () => {
  assert.equal(cutClassesOf('ct', 'ct'), roundCutClasses('ct', 'ct'));
  assert.equal(cutClassesOf('ct', 't'), roundCutClasses('ct', 't'));
  assert.equal(cutClassesOf('t', ''), roundCutClasses('t', ''));
  assert.equal(cutClassesOf('', ''), roundCutClasses('', ''));
  assert.equal(cutClassesOf('nope', 'ct'), roundCutClasses('', 'ct'));
});

test('teamBlocks groups a player list into CT, T and no-side blocks, keeping each block order, dropping empty ones', () => {
  const rows = [{ name: 'x', side: 'ct' }, { name: 'y', side: '' }, { name: 'z', side: 't' }, { name: 'w', side: 'ct' }];
  const blocks = teamBlocks(rows);
  assert.deepEqual(blocks.map((b) => b.side), ['ct', 't', '']);
  assert.deepEqual(blocks[0].rows.map((p) => p.name), ['x', 'w']);
  assert.deepEqual(teamBlocks([{ name: 'q', side: 't' }]).map((b) => b.side), ['t']);
});

// The hidden-team colour rule (owner rule): with a team hidden, the hidden team is red, the
// shown team takes the side colour it is on, and the side the hidden team holds turns red.
test('hiddenFinalSideOf reads the hidden team from a column tint', () => {
  assert.equal(hiddenFinalSideOf('ct', 'hidden'), 'ct');
  assert.equal(hiddenFinalSideOf('t', 'hidden'), 't');
  assert.equal(hiddenFinalSideOf('ct', 'shown'), 't');
  assert.equal(hiddenFinalSideOf('t', 'shown'), 'ct');
  assert.equal(hiddenFinalSideOf('ct', null), '');
  assert.equal(hiddenFinalSideOf('', 'hidden'), '');
});

test('teamIdentityRole: the hidden team is hidden, the other is shown, nothing hidden is empty', () => {
  assert.equal(teamIdentityRole('ct', 'ct'), 'hidden');
  assert.equal(teamIdentityRole('t', 'ct'), 'shown');
  assert.equal(teamIdentityRole('t', 't'), 'hidden');
  assert.equal(teamIdentityRole('ct', 't'), 'shown');
  assert.equal(teamIdentityRole('ct', ''), '');
  assert.equal(teamIdentityRole('', 'ct'), '');
  assert.equal(teamIdentityRole('ct', 'nope'), '');
});

test('sideRole: a side the hidden team holds is hidden, any other known side keeps its colour', () => {
  assert.equal(sideRole('ct', 'ct'), 'hidden');
  assert.equal(sideRole('t', 'ct'), 'side');
  assert.equal(sideRole('t', ''), 'side');
  assert.equal(sideRole('', 'ct'), '');
});

test('teamNameClass: the hidden team red, the shown team its current side colour, else the team colour', () => {
  // finalSide 'ct' is team-a (lime), 't' is team-b (magenta). Team-b hidden, team-a shown on T:
  assert.equal(teamNameClass('t', 't', 't'), 'team-hidden'); // the hidden team stays red wherever it sits
  assert.equal(teamNameClass('ct', 't', 't'), 'side-t'); // the shown team takes the T colour
  assert.equal(teamNameClass('ct', 'ct', 't'), 'side-ct'); // ... or CT when it is on CT
  assert.equal(teamNameClass('ct', '', 't'), ''); // shown with an unknown side: neutral
  // Nothing hidden: the team identity class, unchanged.
  assert.equal(teamNameClass('ct', 't', ''), 'team-a');
  assert.equal(teamNameClass('t', 'ct', ''), 'team-b');
});

test('roundCutClasses with a hidden team: the hidden team red, the shown team in its side colour', () => {
  // Hidden team won on CT: team half red, side half red.
  assert.equal(roundCutClasses('ct', 'ct', 'ct'), 'rcut rcut-team-hidden rcut-side-hidden');
  // Shown team won on CT: its team half takes the CT side fill, the side half stays the CT colour.
  assert.equal(roundCutClasses('ct', 't', 'ct'), 'rcut rcut-team-shown rcut-side-ct');
  // Shown team won on T: T side colour throughout.
  assert.equal(roundCutClasses('t', 't', 'ct'), 'rcut rcut-team-shown rcut-side-t');
  // Hidden team won on T: both halves red.
  assert.equal(roundCutClasses('t', 'ct', 'ct'), 'rcut rcut-team-hidden rcut-side-hidden');
  // Nothing hidden: unchanged from the two-argument form.
  assert.equal(roundCutClasses('ct', 't', ''), roundCutClasses('ct', 't'));
});
