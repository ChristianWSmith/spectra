// cardmodel.js — the pure card list behind the live cards and the export's canvas cards.
// Run: node --test src/lib/replay/cardmodel.test.js
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  aliveAtFrame,
  firstPayloadFrames,
  cardSlotsFor,
  cardPropsFor,
  cardListFor,
  CARD_GROUP_BACKDROP,
  DEAD_SKULL_RATIO,
  deadOverlayRect,
  deadOverlayIcon,
} from './cardmodel.js';
import { readFileSync } from 'node:fs';

// Roster: slot 0 yellow (raw 2), slot 1 blue (raw 0), slot 2 orange (raw 3), slot 3 no colour, slot 4 purple (raw 4).
const PLAYERS = [
  { steamId: '100', name: 'Ana', color: 2 },
  { steamId: '101', name: 'Ben', color: 0 },
  { steamId: '102', name: 'Cy', color: 3 },
  { steamId: '103', name: 'Dee', color: null },
  { steamId: '104', name: 'Eli', color: 4 },
];
const ALL = [0, 1, 2, 3, 4];

test('aliveAtFrame follows the per-frame mask and never claims death without a mask', () => {
  const masks = [0b10101, 0b00101];
  assert.equal(aliveAtFrame(masks, 0, 0), true);
  assert.equal(aliveAtFrame(masks, 0, 1), false);
  assert.equal(aliveAtFrame(masks, 1, 2), true);
  assert.equal(aliveAtFrame(masks, 1, 0), true);
  assert.equal(aliveAtFrame(masks, 1, 1), false);
  // Out of range and no mask: alive (DEAD is never shown without evidence).
  assert.equal(aliveAtFrame(masks, 5, 1), true);
  assert.equal(aliveAtFrame(null, 0, 1), true);
});

test('firstPayloadFrames finds the first frame each slot is sampled, -1 when never', () => {
  const masks = [0, 0b001, 0b011, 0b011];
  assert.deepEqual(firstPayloadFrames(masks, 3), [1, 2, -1]);
  assert.deepEqual(firstPayloadFrames(null, 2), [-1, -1]);
});

test('cardSlotsFor keeps connected slots in colour rank order, unknown colours last in roster order', () => {
  const connected = (slot) => slot !== 1; // slot 1 is not in the match at this tick
  const order = cardSlotsFor(ALL, { players: PLAYERS, connected, tick: 10 });
  // Rank: yellow 0, purple 1, green 2, blue 3, orange 4. Connected: 0 yellow, 2 orange,
  // 3 unknown colour, 4 purple → yellow, purple, orange, then the unknown last.
  assert.deepEqual(order, [0, 4, 2, 3]);
});

test('cardPropsFor: an alive, sampled player with no state stream reads the view rules', () => {
  const ctx = {
    players: PLAYERS,
    frame: 3,
    tick: 300,
    masks: [0b11111, 0b11111, 0b11111, 0b11111],
    firstPayload: [0, 0, 0, 0, 0],
    stateIndex: null,
    kitAt: null,
    statsOf: () => null,
    speakingOf: () => false,
    voiceMutedAll: false,
    teamMuted: { left: false, right: false },
    voiceMute: {},
    volumes: {},
    followSlot: null,
    connected: () => true,
  };
  const p = cardPropsFor(0, 'left', ctx);
  assert.equal(p.player.name, 'Ana');
  assert.equal(p.playerColor, '#ECDF41'); // raw 2 = yellow
  assert.equal(p.alive, true);
  assert.equal(p.dead, false);
  assert.equal(p.state, null); // no state stream: the card's "no state" path
  assert.equal(p.reloadProgress, null);
  assert.equal(p.kit, null); // no kit evidence: tri-state unknown
  assert.equal(p.stats, null);
  assert.equal(p.follow, false);
  assert.equal(p.muted, false);
  assert.equal(p.volume, 100);
});

test('cardPropsFor: a dead player is marked dead; an unsampled slot is unknown, never dead', () => {
  const base = {
    players: PLAYERS,
    frame: 2,
    tick: 200,
    masks: [0b11111, 0b11101, 0b11101],
    firstPayload: [0, 0, 2, -1, 0],
    stateIndex: null,
    kitAt: () => true,
    statsOf: (sid) => (sid === '101' ? { k: 1, d: 2, a: 0, adr: 30, pending: false } : null),
    speakingOf: (sid) => sid === '100',
    voiceMutedAll: false,
    teamMuted: { left: false, right: true },
    voiceMute: { 104: true },
    volumes: { 101: 40 },
    followSlot: 1,
    connected: () => true,
  };
  // Slot 1 (Ben) has no bit in the frame-2 mask: dead, sampled from frame 0.
  const dead = cardPropsFor(1, 'right', base);
  assert.equal(dead.alive, false);
  assert.equal(dead.dead, true);
  assert.equal(dead.follow, true);
  assert.equal(dead.speaking, false);
  assert.equal(dead.stats.k, 1);
  assert.equal(dead.volume, 40);
  assert.equal(dead.muted, true, 'the team-muted column mutes every card in it');
  // Slot 3 (Dee) is never sampled: alive is null, dead is false (no claim either way).
  const unknown = cardPropsFor(3, 'right', base);
  assert.equal(unknown.alive, null);
  assert.equal(unknown.dead, false);
  assert.equal(unknown.kit, true, 'the kit evidence passes through as the tri-state value');
  // Slot 4 (Eli) is individually muted; the kit lookup returns true for every row here.
  const muted = cardPropsFor(4, 'right', base);
  assert.equal(muted.muted, true);
});

test('cardListFor pairs each card with its slot, in the card order', () => {
  const ctx = {
    players: PLAYERS,
    frame: 0,
    tick: 0,
    masks: null,
    firstPayload: null,
    stateIndex: null,
    statsOf: () => null,
    voiceMutedAll: false,
    teamMuted: {},
    voiceMute: {},
    volumes: {},
    followSlot: null,
    connected: () => true,
  };
  const list = cardListFor([0, 1, 2], 'left', ctx);
  assert.deepEqual(
    list.map((c) => c.slot),
    [0, 1, 2],
  ); // yellow (0), blue (3), orange (4)
});

// The team group backdrop is one constant. The canvas reads it directly; the DOM
// reads it through the --card-group-* custom properties Replay.svelte sets from it,
// so the theater rule in style.css must consume those properties (not literals).
test('the team group backdrop is 50% and 4px, and the theater CSS reads the shared values', () => {
  assert.deepEqual({ ...CARD_GROUP_BACKDROP }, { alpha: 0.5, radius: 4 });
  const css = readFileSync(new URL('../../../public/style.css', import.meta.url), 'utf8');
  const rule = css.match(/\.replay-view\.theater \.replay-body > \.tc-col \{([^}]*)\}/);
  assert.ok(rule, 'the theater .tc-col rule exists');
  assert.match(rule[1], /var\(--card-group-alpha\)/);
  assert.match(rule[1], /border-radius: var\(--card-group-radius\)/);
  const view = readFileSync(new URL('../views/Replay.svelte', import.meta.url), 'utf8');
  assert.match(view, /style:--card-group-alpha=\{CARD_GROUP_BACKDROP\.alpha\}/);
  assert.match(view, /style:--card-group-radius="\{CARD_GROUP_BACKDROP\.radius\}px"/);
});

test('deadOverlayRect is a square at 45% of the card height, centred on the card', () => {
  const card = { x: 100, y: 200, w: 194, h: 60 };
  const r = deadOverlayRect(card);
  assert.equal(DEAD_SKULL_RATIO, 0.45);
  assert.ok(Math.abs(r.size - 27) < 1e-9, 'size is 45% of the card height');
  assert.ok(Math.abs(r.x + r.size / 2 - (card.x + card.w / 2)) < 1e-9, 'horizontally centred');
  assert.ok(Math.abs(r.y + r.size / 2 - (card.y + card.h / 2)) < 1e-9, 'vertically centred');
  // Scales with the card's own height, not a fixed pixel size.
  assert.ok(Math.abs(deadOverlayRect({ x: 0, y: 0, w: 194, h: 120 }).size - 54) < 1e-9);
});

// deadOverlayIcon: the skull when it resolves, else the suicide icon, else null.
test('deadOverlayIcon prefers the skull, falls back to suicide, and is null with neither', () => {
  const lookup = (map) => (n) => map[n] ?? null;
  assert.equal(deadOverlayIcon(lookup({ skull: 'S', suicide: 'U' })), 'S');
  assert.equal(deadOverlayIcon(lookup({ suicide: 'U' })), 'U');
  assert.equal(deadOverlayIcon(lookup({ skull: 'S' })), 'S');
  assert.equal(deadOverlayIcon(lookup({})), null);
});
