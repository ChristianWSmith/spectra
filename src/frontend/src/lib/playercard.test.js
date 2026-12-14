// Node tests for the player-card presentation rules
// (src/lib/replay/playercard.js) — the pure half; the rendered half is
// test/player-card.dom.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  ammoText,
  armorChip,
  carriesC4,
  connectedAt,
  controlAt,
  heldItemOf,
  hpBand,
  hpPct,
  indexConnections,
  mainAmmoText,
  mainOf,
  moneyText,
  presentAt,
  reloadProgress,
  STATS_TITLE,
  statsPending,
  statsText,
  utilityOf,
  weaponName,
} from './replay/playercard.js';
import { sideIndex } from './replay/sides.js';

// The state stream's shape for one slot at one frame (state.js
// slotStateAt): every key present, null = unknown — never zero.
const st = (over = {}) => ({
  hp: 100,
  armor: 100,
  helmet: false,
  weapon: 'AK-47',
  weaponIndex: 0,
  magAmmo: 30,
  reserveAmmo: 90,
  inventory: ['AK-47'],
  money: 3250,
  attack: false,
  ...over,
});

test('utilityOf groups grenades and drops everything else', () => {
  const inv = ['AK-47', 'Smoke Grenade', 'Flashbang', 'Knife', 'Smoke Grenade', 'C4', 'Molotov'];
  assert.deepEqual(utilityOf(inv), [
    { name: 'Smoke Grenade', count: 2 },
    { name: 'Flashbang', count: 1 },
    { name: 'Molotov', count: 1 },
  ]);
});

test('utilityOf: unknown inventory is null, known-empty is []', () => {
  assert.equal(utilityOf(null), null, 'null inventory must stay unknown');
  assert.equal(utilityOf(undefined), null);
  assert.deepEqual(utilityOf(['AK-47', 'Knife', 'Defuse Kit']), [], 'a known inventory with no grenades is a fact');
  assert.deepEqual(utilityOf([]), []);
});

test('utilityOf: the sidecar "Unknown" sentinel is not utility', () => {
  assert.deepEqual(utilityOf(['Unknown']), []);
});

test('hpPct / hpBand: known values clamp, unknown stays unknown', () => {
  assert.equal(hpPct(100), 100);
  assert.equal(hpPct(0), 0);
  assert.equal(hpPct(37), 37);
  assert.equal(hpPct(null), null, 'unknown must not become 0');
  assert.equal(hpPct(undefined), null);
  assert.equal(hpBand(null), 'unknown');
  assert.equal(hpBand(100), 'high');
  assert.equal(hpBand(51), 'high');
  assert.equal(hpBand(50), 'mid');
  assert.equal(hpBand(21), 'mid');
  assert.equal(hpBand(20), 'low');
  assert.equal(hpBand(0), 'low');
});

test('ammoText renders mag / reserve and keeps a real 0', () => {
  assert.equal(ammoText(st()), '30 / 90');
  assert.equal(ammoText(st({ magAmmo: 0 })), '0 / 90', 'an empty magazine is a fact');
  assert.equal(ammoText(st({ reserveAmmo: null })), '30 / —', 'one unknown side renders inline');
  assert.equal(ammoText(st({ magAmmo: null, reserveAmmo: null })), '—');
  assert.equal(ammoText(null), '—', 'no state is never 0 / 0');
});

test('armorChip follows the helmet flag and never guesses an icon', () => {
  assert.deepEqual(armorChip(st({ helmet: true })), {
    icon: 'Kevlar + Helmet',
    text: 'kevlar + helmet',
  });
  assert.deepEqual(armorChip(st({ helmet: false })), {
    icon: 'Kevlar Vest',
    text: 'kevlar vest',
  });
  assert.deepEqual(armorChip(st({ helmet: null })), { icon: null, text: 'armor' }, 'unknown helmet gets no icon');
  assert.deepEqual(armorChip(null), { icon: null, text: 'armor' });
});

test('moneyText uses the canonical formatter and never fakes $0', () => {
  assert.equal(moneyText(st()), '$3,250');
  assert.equal(moneyText(st({ money: 0 })), '$0', 'a real 0 balance is a fact');
  assert.equal(moneyText(st({ money: null })), '—');
  assert.equal(moneyText(null), '—');
});

test('weaponName hides the sidecar "Unknown" sentinel', () => {
  assert.equal(weaponName(st()), 'AK-47');
  assert.equal(weaponName(st({ weapon: 'Unknown' })), null, 'unnamed weapon renders as unknown');
  assert.equal(weaponName(st({ weapon: null })), null);
  assert.equal(weaponName(null), null);
});

test('heldItemOf: only a held item ACTIVE in hand prefixes the weapon row', () => {
  // Mode 1 (ordinary block): a firearm active, an unnamed weapon, or no
  // state at all → null, so the card keeps today's icon+name+ammo row.
  assert.equal(heldItemOf(st()), null, 'a firearm active is not a held item');
  assert.equal(heldItemOf(st({ weapon: 'M4A4' })), null);
  assert.equal(heldItemOf(st({ weapon: 'Unknown' })), null, 'the sentinel never claims a held item');
  assert.equal(heldItemOf(st({ weapon: null })), null);
  assert.equal(heldItemOf(null), null);
  // Modes 2/3 (held prefix): knife, any grenade, C4.
  assert.equal(heldItemOf(st({ weapon: 'Knife' })), 'Knife');
  assert.equal(heldItemOf(st({ weapon: 'Flashbang' })), 'Flashbang');
  assert.equal(heldItemOf(st({ weapon: 'Smoke Grenade' })), 'Smoke Grenade');
  assert.equal(heldItemOf(st({ weapon: 'Molotov' })), 'Molotov');
  assert.equal(heldItemOf(st({ weapon: 'C4' })), 'C4');
});

test('mainOf: primary ?? secondary ?? null — never an invented starter', () => {
  assert.equal(mainOf(st({ inventory: ['Knife', 'USP-S', 'AK-47'] })), 'AK-47', 'first primary wins');
  assert.equal(mainOf(st({ inventory: ['USP-S', 'AK-47'] })), 'AK-47', 'the primary beats an earlier sidearm');
  assert.equal(mainOf(st({ inventory: ['Knife', 'USP-S'] })), 'USP-S', 'secondary is the fallback');
  assert.equal(mainOf(st({ inventory: ['Knife'] })), null, 'knife round → no main (no starter guess)');
  assert.equal(mainOf(st({ inventory: [] })), null);
  assert.equal(mainOf(st({ inventory: null })), null, 'unknown inventory → unknown, never a pistol');
  assert.equal(mainOf(null), null);
});

test('mainAmmoText renders the MAIN weapon pair with ammoText honesty', () => {
  const ak = ['AK-47'];
  assert.equal(mainAmmoText(st({ inventory: ak, primaryMag: 30, primaryReserve: 90 })), '30 / 90');
  assert.equal(mainAmmoText(st({ inventory: ak, primaryMag: 0, primaryReserve: 90 })), '0 / 90', 'an empty main magazine is a fact');
  assert.equal(mainAmmoText(st({ inventory: ak, primaryMag: null, primaryReserve: 90 })), '— / 90', 'one unknown side renders inline');
  assert.equal(mainAmmoText(st({ inventory: ak, primaryMag: 30, primaryReserve: null })), '30 / —');
  assert.equal(mainAmmoText(st({ inventory: ak, primaryMag: null, primaryReserve: null })), '—', 'both unknown → plain —');
  assert.equal(mainAmmoText(null), '—', 'no state is never 0 / 0');
});

test('mainAmmoText picks the primary over the secondary, and the secondary when no primary is carried', () => {
  const both = st({ inventory: ['USP-S', 'AK-47'], primaryMag: 30, primaryReserve: 90, secondaryMag: 12, secondaryReserve: 24 });
  assert.equal(mainAmmoText(both), '30 / 90', 'the carried primary is the main weapon');
  const pistolOnly = st({ inventory: ['Knife', 'USP-S'], primaryMag: 0, primaryReserve: 0, secondaryMag: 12, secondaryReserve: 24 });
  assert.equal(mainAmmoText(pistolOnly), '12 / 24', 'no primary → the secondary pair');
  const knifeOnly = st({ inventory: ['Knife'], primaryMag: 0, primaryReserve: 0, secondaryMag: 0, secondaryReserve: 0 });
  assert.equal(mainAmmoText(knifeOnly), '0 / 0', 'no firearm carried → the import empty-slot 0 / 0');
});

test("the three weapon-row modes' inputs (held / main / neither)", () => {
  // Mode 1: no held item → the ordinary active-weapon block.
  assert.equal(heldItemOf(st()), null);
  // Mode 2: held item + a carried main → main block, held icon after the gun.
  const m2 = st({ weapon: 'Flashbang', inventory: ['AK-47', 'Flashbang'] });
  assert.equal(heldItemOf(m2), 'Flashbang');
  assert.equal(mainOf(m2), 'AK-47');
  // Mode 3: held item, no firearm carried → bare held icon.
  const m3 = st({ weapon: 'Knife', inventory: ['Knife'] });
  assert.equal(heldItemOf(m3), 'Knife');
  assert.equal(mainOf(m3), null);
});

test('carriesC4 reads the inventory SEPARATELY from utilityOf', () => {
  // The bomb rides the card next to the util, but utilityOf still drops
  // 'C4' on purpose (the test above pins that) — the two answers differ
  // by design.
  assert.equal(carriesC4(['AK-47', 'C4', 'Flashbang']), true);
  assert.equal(carriesC4(['C4']), true);
  assert.equal(carriesC4(['AK-47', 'Flashbang']), false);
  assert.deepEqual(utilityOf(['C4']), [], 'C4 is not utility');
  // Unknown inventory never claims a bomb the stream did not say.
  assert.equal(carriesC4(null), false);
  assert.equal(carriesC4(undefined), false);
  assert.equal(carriesC4('C4'), false);
});

test('statsText renders the live row and never fakes an unknown ADR', () => {
  assert.equal(statsText({ k: 12, d: 5, a: 3, adr: 87.4375 }), 'K/D/A 12/5/3 · ADR 87.4');
  assert.equal(
    statsText({ k: 0, d: 0, a: 0, adr: null }),
    'K/D/A 0/0/0 · ADR —',
    '0 counted rounds started → honest "—", never 0',
  );
  assert.equal(
    statsText({ k: 0, d: 0, a: 0, adr: 0 }),
    'K/D/A 0/0/0 · ADR 0.0',
    '0 damage over started rounds IS a fact',
  );
  assert.equal(statsText(null), 'K/D/A — · ADR —');
  assert.equal(statsText(undefined), 'K/D/A — · ADR —');
  assert.equal(statsText({ k: 'x', d: null, a: NaN, adr: NaN }), 'K/D/A —/—/— · ADR —');
});

test('statsText: a pending row (match not analyzed) is never 0', () => {
  const pending = { k: null, d: null, a: null, adr: 87.4375, pending: true };
  assert.equal(statsPending(pending), true);
  assert.equal(statsText(pending), 'K/D/A pending · ADR 87.4', 'the K/D/A numbers are pending, not 0');
  assert.equal(statsPending({ k: 0, d: 0, a: 0, adr: null, pending: false }), false);
  assert.equal(statsPending(null), false);
  assert.equal(statsPending(undefined), false);
});

test('STATS_TITLE documents the exact formula the row shows', () => {
  assert.match(STATS_TITLE, /counted rounds started/);
  // Owner ruling 2026-11-17: the fold excludes friendly fire, so the
  // disclosure must say enemy damage only — the old "damage includes
  // friendly fire" claim would now be false.
  assert.match(STATS_TITLE, /enemy damage only/);
  assert.doesNotMatch(STATS_TITLE, /includes friendly fire/);
  assert.match(STATS_TITLE, /ADR = Σenemy damage/);
});

// --- Connection (card presence) --------------------------------------------
// BEHAVIOR RE-PIN, labeled (knife/warmup discard, Phase 3): the rows
// below are the nuke demo's ACTUAL player_connect / player_disconnect
// events AS STORED NOW — every demo's initial connects lived in the
// discarded knife round (tick 1, round −2), so they are gone from a
// fresh import and the fixture drops them too: initial presence derives
// from the ROSTER instead (meta.players — no row needed). What remains
// are the COUNTED-round rows: Kr3shProSkuf disconnects at 23467 and
// reconnects at 28801; the bot Crew joins late at 25155 and leaves at
// 28801 — the roster keeps both slots the whole demo, which is exactly
// why the rule exists (six CT cards otherwise).
const K3SH = '76561198067285210';
const CREW = '18374686479671623692';
const conn = (kind, tick, attacker) => ({ kind, tick, attacker });
const nukeConnRows = [
  conn('player_disconnect', 23467, K3SH),
  conn('player_connect', 25155, CREW),
  conn('player_disconnect', 28801, CREW),
  conn('player_connect', 28801, K3SH),
  conn('player_disconnect', 182637, K3SH),
];

test('indexConnections groups the typed rows per player, in tick order', () => {
  const idx = indexConnections(nukeConnRows);
  assert.deepEqual(idx.get(K3SH), [
    { tick: 23467, connected: false, kind: 'player_disconnect' },
    { tick: 28801, connected: true, kind: 'player_connect' },
    { tick: 182637, connected: false, kind: 'player_disconnect' },
  ]);
  assert.deepEqual(idx.get(CREW), [
    { tick: 25155, connected: true, kind: 'player_connect' },
    { tick: 28801, connected: false, kind: 'player_disconnect' },
  ]);
  assert.equal(idx.size, 2, 'only the players the rows name are indexed');
  // The identity is EventRow.attacker — the SAME spelling as
  // meta.players[].steamId, so a bot id matches its roster slot.
  assert.equal(idx.get(CREW)[0].tick, 25155);
  // A bot_takeover row joins the same index (kind carried so controlAt
  // can tell it from a reconnect) and reads connected — the taker just
  // took a body over, so they are in the match.
  assert.deepEqual(indexConnections([conn('bot_takeover', 6000, K3SH)]).get(K3SH), [
    { tick: 6000, connected: true, kind: 'bot_takeover' },
  ]);
});

test('indexConnections drops rows that say nothing about presence', () => {
  const idx = indexConnections([
    conn('player_death', 10, K3SH), // another kind
    conn('player_disconnect', 20, ''), // no identity
    conn('player_disconnect', NaN, CREW), // no tick
    null,
    { kind: 'player_connect' }, // no tick at all
  ]);
  assert.equal(idx.size, 0);
  assert.deepEqual(indexConnections(null), new Map());
  assert.deepEqual(indexConnections([]), new Map());
});

test('connectedAt: a disconnect hides the card until the reconnect unhides it', () => {
  const kr3sh = indexConnections(nukeConnRows).get(K3SH);
  // Before the first recorded event the answer is ROSTER presence (true)
  // — the discarded tick-1 connect row used to be the evidence here.
  assert.equal(connectedAt(kr3sh, 1), true);
  assert.equal(connectedAt(kr3sh, 23466), true, 'last tick before the disconnect');
  assert.equal(connectedAt(kr3sh, 23467), false, 'the disconnect itself hides it');
  assert.equal(connectedAt(kr3sh, 28800), false, 'still hidden through the gap');
  assert.equal(connectedAt(kr3sh, 28801), true, 'the reconnect unhides it');
  assert.equal(connectedAt(kr3sh, 182636), true);
  assert.equal(connectedAt(kr3sh, 182637), false, 'the tail disconnect hides it again');
  // Scrubbing BACK is the same pure function — never a sticky state.
  assert.equal(connectedAt(kr3sh, 23466), true, 'back before the disconnect → visible again');
});

// BEHAVIOR RE-PIN, labeled (knife/warmup discard, Phase 3): connectedAt
// no longer hides a card BEFORE its player's first recorded event —
// every demo's initial connects were discarded at ingest, so "no connect
// row yet" cannot mean "has not joined" anymore: the ROSTER is the
// initial-presence evidence and only a recorded event says otherwise.
// (Crew here stands in for any player with rows — a rejoiner's early
// rounds keep their cards this way.) The bot LATE-JOIN hide lives in
// presentAt's exception — pinned below ("never present before its
// connect") — where a recorded connect still brackets the absence.
test('connectedAt: before the first recorded event the card is PRESENT (roster)', () => {
  const crew = indexConnections(nukeConnRows).get(CREW);
  assert.equal(connectedAt(crew, 0), true, 'roster presence, no row needed');
  assert.equal(connectedAt(crew, 25154), true, 'still present until an event says otherwise');
  assert.equal(connectedAt(crew, 25155), true, 'visible from the connect tick');
  assert.equal(connectedAt(crew, 28800), true);
  assert.equal(connectedAt(crew, 28801), false, 'hidden from its disconnect');
});

test('connectedAt: no events is connected — absence is never a disconnect', () => {
  const idx = indexConnections(nukeConnRows);
  assert.equal(
    connectedAt(idx.get('76561198999999999'), 0),
    true,
    'a player no row ever names stays visible',
  );
  assert.equal(connectedAt(undefined, 999), true, 'an unindexed slot stays visible');
  assert.equal(connectedAt([], 0), true);
  // A first event that is a DISCONNECT means they were in the match
  // before it — visible up to it, never hidden for "no connect seen".
  const leaver = indexConnections([conn('player_disconnect', 500, 'x')]).get('x');
  assert.equal(connectedAt(leaver, 0), true);
  assert.equal(connectedAt(leaver, 499), true);
  assert.equal(connectedAt(leaver, 500), false);
  // An unknown playhead hides nothing (no evidence at a non-tick).
  assert.equal(connectedAt(indexConnections(nukeConnRows).get(CREW), NaN), true);
});

test('controlAt: disconnect opens the absence, reconnect does not close it, takeover does', () => {
  const rows = indexConnections([
    conn('player_disconnect', 1000, LEAVER),
    conn('player_connect', 5000, LEAVER),
    conn('bot_takeover', 6000, LEAVER),
    conn('player_disconnect', 7000, LEAVER),
  ]).get(LEAVER);
  assert.deepEqual(controlAt(rows, 999), { absent: false, tick: 0 }, 'before any row → in control');
  assert.deepEqual(controlAt(rows, 1000), { absent: true, tick: 1000 }, 'the disconnect opens it');
  assert.deepEqual(controlAt(rows, 4999), { absent: true, tick: 1000 }, 'the gap stays absent');
  assert.deepEqual(controlAt(rows, 5000), { absent: true, tick: 1000 }, 'the reconnect does NOT close it');
  assert.deepEqual(controlAt(rows, 5999), { absent: true, tick: 1000 }, 'still the first absence');
  assert.deepEqual(controlAt(rows, 6000), { absent: false, tick: 6000 }, 'the re-assumption closes it');
  assert.deepEqual(controlAt(rows, 7000), { absent: true, tick: 7000 }, 'a later disconnect reopens');
  assert.deepEqual(controlAt(rows, NaN), { absent: false, tick: 0 }, 'unknown playhead never fakes absence');
  assert.deepEqual(controlAt(undefined, 123), { absent: false, tick: 0 }, 'no rows → in control');
});

// --- Card presence: the humans-only rule + the replay exception -----------
// presentAt is THE one question the columns and the follow dropdown ask.
// The roster below is the nuke demo's shape: Kr3sh (CT human) out in
// [23467, 28801), Crew (CT bot) covering exactly that gap from 25155, and
// a T-side human who never leaves.
const OTHER = '76561198000000009';
const nukeRoster = [
  { steamId: K3SH, name: 'Kr3shProSkuf', side: 'ct' },
  { steamId: OTHER, name: 'tside', side: 't' },
  { steamId: CREW, name: 'Crew', side: 'ct', isBot: true },
];
const nukeIdx = () => indexConnections(nukeConnRows);

// The side resolver Replay injects for coverage: the side a roster slot's player STORED for the round
// at the tick (meta.roundSides through lib/replay/sides.js). Presence never reads the roster row's side,
// because that is the FINAL side. One round covers these fixtures, so a stored side is the side the
// player held through the whole gap.
const ONE_ROUND = [{ number: 1, startTick: 0 }];
const roundOne = (sides) => Object.entries(sides).map(([steamId, side]) => ({ round: 1, steamId, side }));
const storedSideOf = (roster, rounds, roundSides) => {
  const si = sideIndex({ rounds, roundSides, teams: [] });
  return (slot, tick) => si.playerSide(String(roster[slot]?.steamId ?? ''), si.roundOfTick(tick));
};
const nukeSide = storedSideOf(nukeRoster, ONE_ROUND, roundOne({ [K3SH]: 'ct', [OTHER]: 't', [CREW]: 'ct' }));

test('presentAt: a human slot keeps connectedAt exactly', () => {
  const idx = nukeIdx();
  assert.equal(presentAt(idx, nukeRoster, 0, 23466), true);
  assert.equal(presentAt(idx, nukeRoster, 0, 23467), false, 'the disconnect hides it');
  assert.equal(presentAt(idx, nukeRoster, 0, 28800), false);
  assert.equal(presentAt(idx, nukeRoster, 0, 28801), true, 'the reconnect unhides it');
  assert.equal(presentAt(idx, nukeRoster, 0, 182636), true);
  assert.equal(presentAt(idx, nukeRoster, 0, 182637), false, 'the tail disconnect');
  assert.equal(presentAt(idx, nukeRoster, 1, 182637), true, 'the T-side human never left');
  assert.equal(presentAt(idx, nukeRoster, 1, NaN), true, 'unknown playhead hides nothing');
});

test('presentAt: the substitute bot is listed ONLY inside the gap it covers', () => {
  const idx = nukeIdx();
  assert.equal(presentAt(idx, nukeRoster, 2, 25154, nukeSide), false, 'before its connect');
  assert.equal(presentAt(idx, nukeRoster, 2, 25155, nukeSide), true, 'connects while Kr3sh is out');
  assert.equal(presentAt(idx, nukeRoster, 2, 28800, nukeSide), true, 'still covering');
  // At 28801 BOTH rows land: Crew's own disconnect (condition 1 — the
  // bot left) and Kr3sh's reconnect. The assertion holds via the BOT's
  // disconnect: since the 2026-11-18 criterion move Kr3sh's reconnect
  // alone would NOT have ended coverage (no re-assumption row here).
  assert.equal(presentAt(idx, nukeRoster, 2, 28801, nukeSide), false, "the bot's own disconnect ends it");
  assert.equal(presentAt(idx, nukeRoster, 2, 0, nukeSide), false, 'never present before its connect');
  // Scrubbing back is pure — never sticky.
  assert.equal(presentAt(idx, nukeRoster, 2, 25154, nukeSide), false);
});

test('presentAt: a bot with no bracketing human disconnect is never listed', () => {
  // A DemoRecorder/GOTV-style occupant: connects at tick 1 and never
  // leaves. Even while Kr3sh is out, its connect precedes her disconnect,
  // so no human's absence brackets it.
  const recorder = [{ tick: 1, connected: true }];
  const idx = nukeIdx();
  idx.set('18374686479671623699', recorder);
  const roster = [
    { steamId: K3SH, name: 'Kr3shProSkuf', side: 'ct' },
    { steamId: '18374686479671623699', name: 'DemoRecorder', side: 'ct', isBot: true },
  ];
  const rosterSide = storedSideOf(roster, ONE_ROUND, roundOne({ [K3SH]: 'ct', '18374686479671623699': 'ct' }));
  for (const tick of [0, 23467, 25155, 28800, 40000]) {
    assert.equal(presentAt(idx, roster, 1, tick, rosterSide), false, `recorder visible at ${tick}`);
  }
  // A bot with NO connection rows at all is not a substitute either.
  const noRows = [{ steamId: '18374686479671623698', name: 'mystery', side: 'ct', isBot: true }];
  const all = [...roster, ...noRows];
  const allSide = storedSideOf(all, ONE_ROUND, roundOne({ [K3SH]: 'ct', '18374686479671623699': 'ct', '18374686479671623698': 'ct' }));
  assert.equal(presentAt(idx, all, 2, 28800, allSide), false);
});

test('presentAt: the pairing requires the SAME stored side, both sides known', () => {
  const idx = nukeIdx();
  // The leaver's stored side at the anchor is the other side → no pairing.
  const crossedSide = storedSideOf(nukeRoster, ONE_ROUND, roundOne({ [K3SH]: 't', [OTHER]: 't', [CREW]: 'ct' }));
  assert.equal(presentAt(idx, nukeRoster, 2, 26000, crossedSide), false, 'opposite-side leaver never pairs');
  // An unknown stored side (no roundSides row for the leaver) fails the pairing rather than guessing one.
  const unknownSide = storedSideOf(nukeRoster, ONE_ROUND, roundOne({ [CREW]: 'ct' }));
  assert.equal(presentAt(idx, nukeRoster, 2, 26000, unknownSide), false, 'unknown side → not listed');
  // The T-side human never leaves → never justifies the bot.
  assert.equal(presentAt(idx, nukeRoster, 1, 26000, nukeSide), true, 'control: the human is in');
});

test('presentAt: the pairing reads the stored side, never the roster row', () => {
  // The roster rows are FINAL sides. Here they say the pair opposed each other (leaver ct, bot t),
  // yet the stored sides at the anchor put both on t: the pair is listed.
  const finals = [
    { steamId: K3SH, name: 'Kr3shProSkuf', side: 'ct' },
    { steamId: OTHER, name: 'tside', side: 't' },
    { steamId: CREW, name: 'Crew', side: 't', isBot: true },
  ];
  const storedT = storedSideOf(finals, ONE_ROUND, roundOne({ [K3SH]: 't', [OTHER]: 't', [CREW]: 't' }));
  assert.equal(presentAt(nukeIdx(), finals, 2, 26000, storedT), true, 'stored anchor sides pair despite the finals');
  // The reverse: final sides that agree do not pair when the stored sides at the anchor split.
  const splitSide = storedSideOf(nukeRoster, ONE_ROUND, roundOne({ [K3SH]: 't', [OTHER]: 't', [CREW]: 'ct' }));
  assert.equal(presentAt(nukeIdx(), nukeRoster, 2, 26000, splitSide), false, 'agreeing finals never pair a split anchor');
  // No resolver: no stored side is read, so nothing pairs (the roster row is never a fallback).
  assert.equal(presentAt(nukeIdx(), nukeRoster, 2, 26000), false, 'no resolver → no side evidence');
});

test('presentAt: bot-ness falls back to the synthetic id when the flag is absent', () => {
  // Same slot, no isBot (a roster row that never carried the flag) — the
  // id shape still routes it through the exception.
  const noFlag = nukeRoster.map((p) => {
    const { isBot: _drop, ...rest } = p;
    return rest;
  });
  assert.equal(presentAt(nukeIdx(), noFlag, 2, 26000, nukeSide), true, 'still the substitute rule');
  assert.equal(presentAt(nukeIdx(), noFlag, 2, 40000, nukeSide), false, 'and still never after the gap');
});

test('presentAt: missing data never hides a human card, and never fakes the exception', () => {
  assert.equal(presentAt(new Map(), [], 0, 123), true, 'no roster row → visible');
  assert.equal(presentAt(nukeIdx(), null, 0, 123), true);
  assert.equal(presentAt(null, nukeRoster, 0, 123), true, 'no index → a human stays visible');
  // A bot slot with no index has no evidence of a leaver to bracket it —
  // the exception needs positive evidence (bots fail toward NOT listed),
  // so an empty read hides it while humans never hide.
  assert.equal(presentAt(null, nukeRoster, 2, 123), false);
  assert.equal(presentAt(new Map(), nukeRoster, 2, 28800), false);
});

// --- Reload ring (the gun icon's grey progress arc) ----------------------
// reloadProgress reads ONE slot's `reloading` series — the shape
// state.js buildStateIndex keeps ({frames, values}, records only at
// CHANGES, booleans only; "unknown" lives before the first record and
// therefore outside the series) — and returns the 0..1 fill at a frame,
// or null = the ring hides. The formula (run start by walking back, the
// look-ahead end, the clamp) is documented in playercard.js; these cases
// pin it. The frames are literal position-stream frames.
const reloadSeries = (frames, values) => ({ frames, values });

test('reloadProgress: hidden unless the field says true at the playhead', () => {
  // Never reloading (a seed that stays false) → hidden at every frame.
  const never = reloadSeries([0, 500], [false, false]);
  assert.equal(reloadProgress(never, 0), null);
  assert.equal(reloadProgress(never, 250), null);
  assert.equal(reloadProgress(never, 1e9), null, 'after the last record the last value stands');
  // Missing field / no series at all → hidden, never a guessed ring.
  assert.equal(reloadProgress(null, 100), null);
  assert.equal(reloadProgress(undefined, 100), null);
  assert.equal(reloadProgress(reloadSeries([], []), 100), null);
  // A run that has not started yet (playhead before its first record):
  // the field is unknown there — unknown is NEVER drawn as a fact.
  const late = reloadSeries([1000, 1200], [true, false]);
  assert.equal(reloadProgress(late, 999), null);
});

test('reloadProgress: a completed run fills 0 → 1 across [start, end)', () => {
  const run = reloadSeries([100, 200], [true, false]); // start 100, end 200
  assert.equal(reloadProgress(run, 100), 0, 'at the start frame the fill is 0');
  assert.equal(reloadProgress(run, 150), 0.5);
  assert.equal(reloadProgress(run, 175), 0.75);
  assert.ok(reloadProgress(run, 199) >= 0.99 && reloadProgress(run, 199) < 1, 'just under the end');
  // At/after the end the flag is false → the ring hides, never a stale
  // arc lingering after the reload finished.
  assert.equal(reloadProgress(run, 200), null);
  assert.equal(reloadProgress(run, 5000), null);
});

test('reloadProgress: the run anchor walks back, run by run', () => {
  // Two runs in one series: the fill must anchor at the CURRENT run's
  // first true record, not at the series' start.
  const two = reloadSeries([0, 100, 200, 300, 400], [false, true, false, true, false]);
  assert.equal(reloadProgress(two, 150), (150 - 100) / (200 - 100));
  assert.equal(reloadProgress(two, 350), (350 - 300) / (400 - 300), 'second run anchors at 300');
  assert.equal(reloadProgress(two, 90), null, 'between the runs → hidden');
  // A run that opens the series (no preceding false record).
  const open = reloadSeries([50, 150], [true, false]);
  assert.equal(reloadProgress(open, 100), 0.5);
});

test('reloadProgress: a weapon switch cancelling mid-run just ends the run', () => {
  // true → false on the weapon change IS the cancellation (the stream
  // only carries demoinfocs' flag): the run closes at the switch frame
  // and the ring hides from it on — no cancellation special case.
  const cancelled = reloadSeries([0, 100, 160], [false, true, false]);
  assert.equal(reloadProgress(cancelled, 130), (130 - 100) / (160 - 100));
  assert.equal(reloadProgress(cancelled, 160), null, 'the switch frame hides it');
  assert.equal(reloadProgress(cancelled, 200), null, 'and it stays hidden');
});

test('reloadProgress: the stream ending mid-reload clamps to 0 (duration unknown)', () => {
  // The demo itself cuts while the flag is still true: there is no end
  // record, so the denominator is unknown — the ring shows the reload
  // RUNNING at fill 0 rather than fabricating a percentage.
  const cut = reloadSeries([0, 100], [false, true]);
  assert.equal(reloadProgress(cut, 150), 0);
  assert.equal(reloadProgress(cut, 1e6), 0, 'even far past the last record (value stands)');
  // The division is exact, unrounded — the arc is continuous.
  const odd = reloadSeries([0, 3], [true, false]);
  assert.equal(reloadProgress(odd, 1), 1 / 3);
  assert.equal(reloadProgress(odd, 2), 2 / 3);
});

// --- Coverage-time sides (the repro's halftime flip) ------------------------
// Owner report 2026-11-17: NO covering bot's card ever showed. The
// roster's FINAL sides disagree for the coverage pair — the human
// finished ct while his round-12 substitute finished t — so the
// final-side comparison could never match, even though both were on the
// SAME team (t) when the pairing formed. presentAt therefore judges the
// side AT THE ANCHOR (the bot's join tick) through the injected sideAt
// resolver (Replay: the frame bits, then the stored round side). The
// roster row's side is never read.
const LEAVER = '76561198000000011';
const SUBBOT = '18374686479671623694';
const flipRoster = [
  { steamId: LEAVER, name: 'flipper', side: 'ct' }, // finished ct…
  { steamId: SUBBOT, name: 'sub', side: 't', isBot: true }, // …coverage was on t
];
const flipConn = () =>
  indexConnections([
    conn('player_disconnect', 1000, LEAVER),
    conn('player_connect', 1001, SUBBOT),
    conn('player_connect', 5000, LEAVER),
  ]);

test('presentAt: sides are judged at the coverage anchor, not from final sides', () => {
  const idx = flipConn();
  // No resolver: no side evidence → never listed. The final sides (which
  // disagree here, the exact hole the owner hit) are not read at all.
  assert.equal(presentAt(idx, flipRoster, 1, 1001), false, 'final sides alone cannot pair');
  // With a resolver: both parties were t AT THE ANCHOR → listed.
  const anchorSides = [];
  const sideAt = (slot, tick) => {
    anchorSides.push([slot, tick]);
    return slot === 0 || slot === 1 ? 't' : '';
  };
  assert.equal(presentAt(idx, flipRoster, 1, 1001, sideAt), true, 'coverage-time sides pair');
  // The resolver is asked AT THE ANCHOR (the bot's join), never at the
  // playhead — a halftime flip after the anchor must not retroactively
  // change the pairing.
  assert.ok(anchorSides.length > 0, 'the resolver was consulted');
  assert.ok(
    anchorSides.every(([, tick]) => tick === 1001),
    `asked at the anchor only, got ${JSON.stringify(anchorSides)}`,
  );
  // Coverage-time sides that DISAGREE still fail — the resolver never
  // forces a pairing.
  assert.equal(
    presentAt(idx, flipRoster, 1, 1001, (slot) => (slot === 0 ? 'ct' : 't')),
    false,
    'anchor sides disagree → not covering',
  );
  // COVERAGE-END MOVED — re-pinned (criterion ruling, lead; owner report
  // 2026-11-18): coverage = the human is NOT PERSONALLY CONTROLLING
  // their body, from disconnect to RE-ASSESSEMENT. The leaver's
  // RECONNECT does NOT end it — on the owner's demo bvcket reconnects
  // at 91334 while his covering bot keeps walking his body until the
  // re-assumption at 91971/91972, and the old reconnect-ends-coverage
  // rule hid the bot's card/dot/trail through exactly that window
  // ("Rebel briefly flashes … then disappears entirely").
  assert.equal(
    presentAt(idx, flipRoster, 1, 5000, sideAt),
    true,
    'the reconnect alone does NOT end coverage (the walking-bot window)',
  );
  // The re-assumption (a bot_takeover row — models.EventBotTakeover,
  // extract's per-frame control edge) DOES end it — 5000 ≤ tick < 6000
  // stays covered, 6000 flips out.
  const reIdx = indexConnections([
    conn('player_disconnect', 1000, LEAVER),
    conn('player_connect', 1001, SUBBOT),
    conn('player_connect', 5000, LEAVER),
    conn('bot_takeover', 6000, LEAVER),
  ]);
  assert.equal(presentAt(reIdx, flipRoster, 1, 5999, sideAt), true, 'still covered until the re-assumption');
  assert.equal(presentAt(reIdx, flipRoster, 1, 6000, sideAt), false, 're-assumption ends coverage');
  // Scrubbing back is the same pure function — never sticky.
  assert.equal(presentAt(reIdx, flipRoster, 1, 5000, sideAt), true, 'back before the takeover → covered again');
});

test('presentAt: a blank roster row resolves through the anchor sides', () => {
  // The repro's Steel/Ricksaw shape: the bot left before the demo's end,
  // so no players row exists and the meta joins a BLANK entry (no side,
  // no name, not even the bot flag — only the 0xFF id shape says bot).
  const blank = [
    { steamId: LEAVER, name: 'leaver', side: 'ct' },
    { steamId: SUBBOT, name: '', side: '', isBot: false },
  ];
  const idx = flipConn();
  // No resolver → no side evidence → fails toward NOT listed (never
  // guessed), exactly as before.
  assert.equal(presentAt(idx, blank, 1, 1001), false, 'blank side never guesses');
  // The resolver supplies both anchor sides (Replay: frame bits, then the stored round side).
  assert.equal(
    presentAt(idx, blank, 1, 1001, () => 't'),
    true,
    'anchor sides resolve the blank row',
  );
});
