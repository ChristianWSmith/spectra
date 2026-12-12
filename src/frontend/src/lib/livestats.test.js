// Node tests for lib/replay/livestats.js — the live K/D/A + ADR fold
// behind the player card's stats row. The rules mirror the canonical Go
// fold (internal/analytics/rounds.go PlayerRounds): counted rounds only,
// enemy-only kills (unknown side permissive), NO self-kill kill credit,
// disconnect-time World self-kills = a DEATH for the leaver (owner ruling
// 2026-11-28; no suicide, no kill credit), cross-team
// non-flash assists, every death, ENEMY-ONLY damage (same-side friendly
// fire excluded — owner ruling 2026-11-17), ADR over the counted rounds
// STARTED at/before the playhead — for BOTH
// entry points: the pure liveStats and the incremental cursor the view
// drives per tick (the cursor is pinned to the pure fold's output, row
// order included).
// Kill / death / assist credit is READ from the stored kill_credit flags on
// each kill row (EventRow countsAsKill / teamKill / countsAsDeath /
// isLeaverSelfKill / assistKind — analytics/killcredit.go decides them).
// The fixtures below state the stored result for each kill; the fold is
// pinned to reading it, and to the PENDING state for an unanalyzed match.
// Run: node --test src/lib/livestats.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { liveStats, liveStatsIncremental, createLiveStatsCursor } from './replay/livestats.js';

// Rounds: #1 starts at 0, #2 at 1000; the legacy knife (#-2) and warmup
// (#-1) rows are NOT counted (the discard removed the row flags — the
// number rule is the whole rule), and round 99 never appears in the rows
// at all.
const ROUNDS = [
  { number: -2, startTick: -5000 },
  { number: -1, startTick: -2000 },
  { number: 1, startTick: 0 },
  { number: 2, startTick: 1000 },
];

// Sides are constant per player for these fixtures (sideAt is injected,
// so the module itself stays a plain function).
const SIDES = { A: 'ct', B: 'ct', C: 'ct', X: 't', Y: 't' };
const sideAt = (id, tick) => SIDES[String(id)] || '';

// The STORED kill credit a kill row carries (kill_credit, joined onto the
// event row). CREDIT = an enemy kill with a death; TEAM = a team kill; LEAVER =
// the disconnect-time World self-kill of a leaver (a death, no credit);
// WORLD = a genuine world-hazard self-kill (a death, no credit).
const CREDIT = { countsAsKill: true, teamKill: false, countsAsDeath: true, isLeaverSelfKill: false, assistKind: '' };
const TEAM = { countsAsKill: false, teamKill: true, countsAsDeath: true, isLeaverSelfKill: false, assistKind: '' };
const LEAVER = { countsAsKill: false, teamKill: false, countsAsDeath: true, isLeaverSelfKill: true, assistKind: '' };
const WORLD = { countsAsKill: false, teamKill: false, countsAsDeath: true, isLeaverSelfKill: false, assistKind: '' };
const kill = (over = {}) => ({ ...CREDIT, kind: 'kill', tick: 100, round: 1, ...CREDIT, ...over });
const dmg = (over = {}) => ({ kind: 'damage', tick: 100, round: 1, ...over });

const fold = (events, opts = {}) =>
  liveStats(events, {
    rounds: ROUNDS,
    tick: 1500,
    sideAt,
    steamIds: ['A', 'B', 'C', 'X', 'Y'], // the roster every card would get
    ...opts,
  });

test('enemy kill: killer +1 K, victim +1 D; a stored team kill is not a K', () => {
  const out = fold([
    kill({ attacker: 'A', victim: 'X' }), // enemy → K for A
    kill({ attacker: 'A', victim: 'B', ...TEAM }), // friendly → no K, still a death for B
  ]);
  assert.equal(out.get('A').k, 1, 'teamkill must not credit a kill');
  assert.equal(out.get('X').d, 1);
  assert.equal(out.get('B').d, 1, 'every death counts, no side gate');
});

test('the side lookup never decides kill credit — the stored flag does, unknown sides included', () => {
  // The stored credit is permissive for an unknown side (killcredit.go), so
  // the fold credits the flagged kill whatever sideAt says.
  const unknownSideAt = () => '';
  const out = fold([kill({ attacker: 'A', victim: 'X' })], { sideAt: unknownSideAt });
  assert.equal(out.get('A').k, 1, 'unknown vs unknown must not block a kill');
  assert.equal(out.get('X').d, 1);
  const half = fold([kill({ attacker: 'A', victim: '?' })], {
    sideAt: (id) => (id === 'A' ? 'ct' : ''),
  });
  assert.equal(half.get('A').k, 1);
  // …and the reverse: sides that look like enemies do not override a stored
  // team kill (the fold reads the flag, never re-derives it from sides).
  const looksEnemy = fold([kill({ attacker: 'A', victim: 'X', ...TEAM })], { sideAt });
  assert.equal(looksEnemy.get('A').k, 0, 'a stored team kill is no K, whatever the sides say');
});

test('assists: only a stored PLAIN assist credits the assister (flash / none do not)', () => {
  const out = fold([
    kill({ attacker: 'A', victim: 'X', assister: 'C', assistKind: 'plain' }), // plain → assist
    kill({ attacker: 'A', victim: 'X', assister: 'B', assistKind: 'plain' }), // cross-team plain → assist
    kill({ attacker: 'A', victim: 'X', assister: 'C', assistKind: 'flash' }), // flash assist → no
    kill({ attacker: 'A', victim: 'X', assister: 'X' }), // assister == victim → stored ''
    kill({ attacker: 'A', victim: 'X', assister: '' }), // no assister → stored ''
  ]);
  assert.equal(out.get('C').a, 1, 'only the plain assist counts (the flash row does not)');
  assert.equal(out.get('B').a, 1, 'a stored plain assister counts');
  assert.equal(out.get('X').a, 0, 'a victim cannot assist themselves');
  assert.equal(out.get('A').a, 0);
});

// --- Disconnect self-kill parity (canonical: analytics.PlayerRounds) --------
//
// Owner ruling 2026-11-28: a disconnect-time World self-kill is a REAL
// DEATH for the leaver — it ticks the leaver's deaths, is never a
// suicide, and gives no kill or assist credit. The stored flags carry
// that (LEAVER: countsAsDeath, isLeaverSelfKill, no credit); the fold
// reads them.

const disconnect = (over = {}) => ({ kind: 'player_disconnect', tick: 200, round: 1, ...over });

test('a disconnect-time World self-kill is a real DEATH for the leaver — no K, no suicide', () => {
  const out = fold([
    disconnect({ attacker: 'X', tick: 200 }),
    kill({ attacker: 'X', victim: 'X', weapon: 'World', tick: 200, assister: 'C', ...LEAVER }),
  ]);
  assert.equal(out.get('X').d, 1, 'the leaver death ticks the live card (owner ruling 2026-11-28)');
  assert.equal(out.get('X').k, 0, 'a self-kill is never kill credit');
  assert.equal(out.get('C').a, 0, 'a leaver death gives no assist credit (owner ruling 2026-11-28)');
});

test('a genuine world-hazard self-kill (no same-tick disconnect) still counts as a death', () => {
  // Stored as a genuine world death (WORLD: not the leaver's disconnect
  // self-kill, so no LEAVER flag): a death, never kill credit.
  const out = fold([
    disconnect({ attacker: 'X', tick: 150 }),
    kill({ attacker: 'X', victim: 'X', weapon: 'World', tick: 200, ...WORLD }),
  ]);
  assert.equal(out.get('X').d, 1, 'a real world death is still a death');
  assert.equal(out.get('X').k, 0, 'never kill credit');
  // …and a World self-kill with NO disconnect row at all counts too.
  const lone = fold([kill({ attacker: 'X', victim: 'X', weapon: 'World', tick: 300, ...WORLD })]);
  assert.equal(lone.get('X').d, 1);
  assert.equal(lone.get('X').k, 0);
});

test('a self-kill never earns kill credit (the stored flag is false, sides unknown)', () => {
  // The stored credit is false for every self-kill (attacker ≠ victim is part
  // of the rule in killcredit.go); with no side info the fold still gives no K.
  const out = fold([kill({ attacker: 'X', victim: 'X', weapon: 'World', tick: 200, ...WORLD })], {
    sideAt: () => '',
  });
  assert.equal(out.get('X').k, 0, 'a self-kill is never a kill, known or unknown sides');
  assert.equal(out.get('X').d, 1, 'with no disconnect row it is still a death');
});

test('damage folds ENEMY damage only — same-side (friendly fire) excluded', () => {
  // INVERTED (owner ruling 2026-11-17): friendly fire in damage stats "is
  // a problem" — the playhead fold now excludes same-side damage with the
  // backend's parity rule (extract.agg.hurt, applied in SQL via the round_player_sides join): skip only
  // when BOTH sides are known and equal; an unknown side counts as ENEMY.
  const out = fold([
    dmg({ attacker: 'A', victim: 'X', dmg: 30 }), // enemy (ct → t) — counted
    dmg({ attacker: 'A', victim: 'B', dmg: 12 }), // friendly fire (ct → ct) — EXCLUDED
    dmg({ attacker: 'C', victim: 'X', dmg: 8 }), // enemy — counted
  ]);
  // ADR = enemy damage ÷ counted rounds started (rounds 1 and 2 started by
  // tick 1500 → 2), so 30/2 and 8/2 — the FF row adds nothing.
  assert.equal(out.get('A').adr, 30 / 2, 'friendly fire must not reach ADR');
  assert.equal(out.get('C').adr, 8 / 2);
  assert.equal(out.get('X').adr, 0, 'no damage dealt is a real 0, not unknown');
  assert.equal(out.get('A').k, 0, 'damage never fabricates a kill');

  // Parity half: an UNKNOWN side on either end never matches sameSide, so
  // the damage still counts as enemy (a strict known-and-different gate
  // would zero a side-less corpus).
  const unknown = fold([dmg({ attacker: 'A', victim: '?', dmg: 20 })], {
    sideAt: () => '',
  });
  assert.equal(unknown.get('A').adr, 20 / 2, 'unknown sides count as enemy');
  const half = fold([dmg({ attacker: 'A', victim: '?', dmg: 20 })], {
    sideAt: (id) => (id === 'A' ? 'ct' : ''),
  });
  assert.equal(half.get('A').adr, 20 / 2, 'one unknown side is enough — still enemy');
  // …and a victimless attributed row has no side to compare: it counts.
  const noVictim = fold([dmg({ attacker: 'A', dmg: 4 })], { sideAt: () => 'ct' });
  assert.equal(noVictim.get('A').adr, 4 / 2, 'no victim side → not same-side → counted');
});

test('counted rounds only: knife/warmup/unknown-round rows are dropped', () => {
  const out = fold([
    kill({ attacker: 'A', victim: 'X', round: -2, tick: -4000 }), // knife
    kill({ attacker: 'A', victim: 'X', round: -1, tick: -1000 }), // warmup
    kill({ attacker: 'A', victim: 'X', round: 99, tick: 500 }), // round row absent
    dmg({ attacker: 'A', victim: 'X', round: -1, tick: -1000, dmg: 50 }),
  ]);
  assert.equal(out.get('A').k, 0, 'a knife/warmup kill is not counted play');
  assert.equal(out.get('A').adr, 0, 'warmup damage must not reach ADR');
});

test('the playhead gates everything: rows after uiTick are not folded', () => {
  const events = [
    kill({ attacker: 'A', victim: 'X', tick: 1400 }),
    kill({ attacker: 'A', victim: 'Y', tick: 1501 }), // after the playhead
    dmg({ attacker: 'A', victim: 'X', tick: 1500, dmg: 10 }), // at the playhead → in
    dmg({ attacker: 'A', victim: 'X', tick: 1600, dmg: 999 }), // after → out
  ];
  const out = fold(events, { tick: 1500 });
  assert.equal(out.get('A').k, 1, 'only the event at/before the playhead counts');
  assert.equal(out.get('Y')?.d ?? 0, 0, 'a death after the playhead has not happened yet');
  assert.equal(out.get('A').adr, 10 / 2);
});

test('ADR: rounds started at/before the playhead divide; 0 rounds → null', () => {
  // Mid-round-1 playhead: only round 1 has started → one divisor.
  const early = fold([dmg({ attacker: 'A', dmg: 30 })], { tick: 500 });
  assert.equal(early.get('A').adr, 30 / 1);
  // Before every counted round starts: honest null, never 0.
  const cold = fold([dmg({ attacker: 'A', dmg: 30, tick: -6000, round: -2 })], {
    tick: -6000,
    sideAt,
    steamIds: ['A'],
  });
  assert.equal(cold.get('A').adr, null, '0 counted rounds must render "—", never 0');
  assert.equal(cold.get('A').k, 0);
});

test('every steam id gets a row (0 kills is a fact), events add their own', () => {
  const out = fold([kill({ attacker: 'A', victim: 'X' })], {
    steamIds: ['A', 'X', 'B', 'Z'],
  });
  for (const id of ['A', 'X', 'B', 'Z']) {
    assert.ok(out.get(id), `row for ${id}`);
  }
  assert.deepEqual(out.get('B'), { k: 0, d: 0, a: 0, adr: 0, pending: false });
  assert.deepEqual(out.get('Z'), { k: 0, d: 0, a: 0, adr: 0, pending: false });
  // No steamIds → rows still appear for whoever the events touched.
  const actors = fold([kill({ attacker: 'A', victim: 'X' })], { steamIds: [] });
  assert.equal(actors.get('A').k, 1);
  assert.equal(actors.get('B'), undefined);
});

test('defensive inputs never throw', () => {
  assert.deepEqual([...liveStats(null, {})], []);
  assert.deepEqual([...liveStats([], {})], []);
  const odd = liveStats([null, { kind: 'kill' }, { ...CREDIT, kind: 'kill', tick: 'x', round: 1 }], {
    rounds: [null, { number: '1' }, { startTick: 'nope', number: 2 }],
    tick: '1500',
    steamIds: null,
    sideAt: null,
  });
  assert.ok(odd instanceof Map);
  // A row without a usable tick cannot be placed at the playhead → dropped.
  assert.equal([...odd.values()].reduce((n, r) => n + r.k, 0), 0);
});

// --- The incremental fold (createLiveStatsCursor / liveStatsIncremental) -----
//
// The view folds once per playhead tick through the cursor, so the cursor
// is held to the pure fold's output at EVERY tick — same rows, same row
// ORDER (the Map's insertion order is part of what the cards render
// through), same ADR float. The fixtures below deliberately include the
// awkward rows (warmup/knife/unknown rounds, a bad tick, an assister
// flash, friendly fire) so the equivalence is pinned on the rules, not
// just on the happy path. (The FF row is now EXCLUDED by the damage gate
// — both entry points run the same fold, so the equivalence still holds.)

const SWEEP_ROUNDS = [
  { number: -2, startTick: -5000 }, // legacy knife row
  { number: -1, startTick: -2000 }, // legacy warmup row
  { number: 1, startTick: 0 },
  { number: 2, startTick: 1000 },
  { number: 3, startTick: 2000 },
];
const SWEEP_ROSTER = ['A', 'B', 'C', 'X', 'Y', 'Z'];

// The shared sweep fixture — tick-sorted like the real drawNorm rows,
// with the junk (a hole, an unusable tick) interleaved. The ORDER is a
// CONTRACT, not a convenience: cursor.usable is verified by the pin
// below, because an unsorted fixture silently parks EVERY incremental
// pin on the pure-fold fallback — those pins compare against the pure
// fold, so they would keep passing while testing nothing of the cursor
// (the defect this fixture was repaired for: 999 used to precede 990).
const SWEEP_EVENTS = [
  { ...CREDIT, kind: 'kill', tick: -4000, round: -2, attacker: 'A', victim: 'X' }, // knife — dropped
  { kind: 'damage', tick: -1500, round: -1, attacker: 'X', victim: 'A', dmg: 40 }, // warmup — dropped
  { kind: 'damage', tick: 10, round: 1, attacker: 'A', victim: 'X', dmg: 30 },
  { ...CREDIT, kind: 'kill', tick: 12, round: 1, attacker: 'A', victim: 'X' },
  { ...CREDIT, kind: 'kill', tick: 13, round: 1, attacker: 'A', victim: 'B', ...TEAM }, // teamkill — no K
  { ...CREDIT, kind: 'kill', tick: 40, round: 1, attacker: 'A', victim: 'X', assister: 'C', assistKind: 'plain' },
  { ...CREDIT, kind: 'kill', tick: 41, round: 1, attacker: 'A', victim: 'X', assister: 'C', assistKind: 'flash' },
  { kind: 'damage', tick: 990, round: 1, attacker: 'C', victim: 'X', dmg: 8 },
  { ...CREDIT, kind: 'kill', tick: 999, round: 99, attacker: 'A', victim: 'X' }, // round row absent — dropped
  null, // a hole in the rows — never folds, never breaks the walk
  { kind: 'damage', tick: 'x', round: 1, attacker: 'A', dmg: 7 }, // unusable tick — dropped
  { ...CREDIT, kind: 'kill', tick: 1005, round: 2, attacker: 'X', victim: 'A' },
  { kind: 'damage', tick: 1500, round: 2, attacker: 'X', victim: 'A', dmg: 12 },
  { ...CREDIT, kind: 'kill', tick: 2100, round: 3, attacker: 'B', victim: 'Y' },
  { kind: 'damage', tick: 2500, round: 3, attacker: 'Z', victim: 'Y', dmg: 66 },
  // Disconnect-artifact rows at the tail (still tick-sorted): a fake
  // disconnect-time World self-kill (must earn NO stat through BOTH
  // entry points — the cursor builds its disconnect set in resetCursor)
  // beside a genuine world-hazard self-kill (no same-tick disconnect →
  // still a death for Z).
  { kind: 'player_disconnect', tick: 2600, round: 3, attacker: 'Y' },
  { ...CREDIT, kind: 'kill', tick: 2600, round: 3, attacker: 'Y', victim: 'Y', weapon: 'World', assister: 'C', ...LEAVER },
  { ...CREDIT, kind: 'kill', tick: 2600, round: 3, attacker: 'Z', victim: 'Z', weapon: 'World', ...WORLD },
];

const sweepOpts = (tick, over = {}) => ({
  rounds: SWEEP_ROUNDS,
  tick,
  sideAt,
  steamIds: SWEEP_ROSTER,
  ...over,
});

const sameRows = (got, want, why) =>
  assert.deepEqual([...got], [...want], `${why} (row order included)`);

test('incremental: the sweep fixture takes the FAST path (the cursor really walks)', () => {
  // The contract the fixture header states: an UNSORTED SWEEP_EVENTS
  // would make cursor.usable false and park every pin below on the
  // pure-fold fallback — those pins compare against the pure fold, so
  // they would pass while testing none of the cursor. This is the guard
  // that keeps them honest.
  const cursor = createLiveStatsCursor();
  liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(0));
  assert.equal(cursor.usable, true, 'SWEEP_EVENTS is unsorted — the incremental pins are testing the fallback');
  assert.ok(cursor.next > 0, 'the walk advanced past the early rows');
});

test('incremental: a FORWARD sweep is byte-identical to the pure fold at every tick', () => {
  const cursor = createLiveStatsCursor();
  // Every 7 ticks across the whole fixture span — through the knife/
  // warmup rows, the round boundaries (0 / 1000 / 2000) and past the end.
  for (let tick = -6000; tick <= 3200; tick += 7) {
    const want = liveStats(SWEEP_EVENTS, sweepOpts(tick));
    const got = liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(tick));
    sameRows(got, want, `tick ${tick}`);
  }
});

test('incremental: a BACKWARD seek rebuilds — scrubbing back never leaks forward state', () => {
  const cursor = createLiveStatsCursor();
  // Warm the cursor up to the end first, then walk back tick by tick.
  liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(3200));
  for (let tick = 3200; tick >= -6000; tick -= 11) {
    const want = liveStats(SWEEP_EVENTS, sweepOpts(tick));
    const got = liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(tick));
    sameRows(got, want, `tick ${tick}`);
  }
  // …and forward again from the cold end (the reset must re-arm the walk).
  for (let tick = -6000; tick <= 3200; tick += 13) {
    sameRows(
      liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(tick)),
      liveStats(SWEEP_EVENTS, sweepOpts(tick)),
      `tick ${tick}`,
    );
  }
});

test('incremental: a REPLACEMENT rows array resets the cursor (identity is the key)', () => {
  const cursor = createLiveStatsCursor();
  liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(2500));
  // New identity (what drawNorm does on every refetch) + one more kill
  // the cursor has never seen — the rebuild must fold it, not skip it.
  const rows2 = SWEEP_EVENTS.concat([
    { ...CREDIT, kind: 'kill', tick: 3000, round: 3, attacker: 'C', victim: 'Y' },
  ]);
  for (const tick of [100, 2500, 3100]) {
    sameRows(
      liveStatsIncremental(cursor, rows2, sweepOpts(tick)),
      liveStats(rows2, sweepOpts(tick)),
      `replacement rows @ ${tick}`,
    );
  }
});

test('incremental: a SAME-identity rows array never resets the cursor (the category-toggle case)', () => {
  // A SORTED local fixture on purpose: the cursor's fast path is gated
  // on tick order, and the shared SWEEP_EVENTS fixture above interleaves
  // its junk in a way that leaves it unsorted (999 → 990), which parks
  // that whole sweep on the pure-fold fallback (see the report note —
  // the sweep's equivalence pins still hold, they just never walk).
  // This pin has to OBSERVE the walk, so it brings its own ordered rows.
  const rows = [
    { ...CREDIT, kind: 'kill', tick: 10, round: 1, attacker: 'A', victim: 'X' },
    { kind: 'damage', tick: 20, round: 1, attacker: 'A', victim: 'X', dmg: 30 },
    { ...CREDIT, kind: 'kill', tick: 1500, round: 2, attacker: 'B', victim: 'Y' },
    { kind: 'damage', tick: 2500, round: 3, attacker: 'Z', victim: 'Y', dmg: 66 },
  ];
  const opts = (tick) => ({ rounds: SWEEP_ROUNDS, tick, sideAt, steamIds: SWEEP_ROSTER });
  const cursor = createLiveStatsCursor();
  liveStatsIncremental(cursor, rows, opts(100));
  assert.ok(cursor.usable, 'the sorted fixture takes the fast path');
  const walked = cursor.next;
  assert.ok(walked > 0, 'the forward walk advanced');
  // The view's world dataset reads NOTHING but the fetched rows
  // (Replay's drawNorm → landmarks.normalizeWorld takes no filter), so a
  // category toggle keeps this EXACT array identity: the cursor must
  // keep its place instead of re-walking from 0 — the rebuild the old
  // filter-dependent normalization caused on every toggle. (A genuine
  // refetch still replaces the array and resets — the identity test
  // above stays true for actual refetches.)
  liveStatsIncremental(cursor, rows, opts(100));
  assert.equal(cursor.next, walked, 'same identity + same playhead → no rebuild');
  assert.equal(cursor.rows, rows, 'the rows identity is untouched');
  // …and the walk continues forward, still byte-identical to the pure
  // fold (the equivalence contract at the top of this file).
  const later = liveStatsIncremental(cursor, rows, opts(3100));
  sameRows(later, liveStats(rows, opts(3100)), 'same-identity forward sweep');
  assert.ok(cursor.next > walked, 'the walk continued forward');
});

test('incremental: rounds / sideAt identity changes rebuild too (ADR + kill sides)', () => {
  const cursor = createLiveStatsCursor();
  liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(2500));
  // A NEW rounds array (a refetch) that starts round 3 EARLIER: the ADR
  // denominator and the counted-round gate both move.
  const rounds2 = SWEEP_ROUNDS.map((r) => (r.number === 3 ? { ...r, startTick: 1500 } : r));
  sameRows(
    liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(2500, { rounds: rounds2 })),
    liveStats(SWEEP_EVENTS, sweepOpts(2500, { rounds: rounds2 })),
    'rounds replaced',
  );
  // A DIFFERENT sideAt (the position store reloaded): the same row can
  // classify differently, so the accumulators cannot survive it.
  const flipped = (id, tick) => (id === 'A' || id === 'B' || id === 'C' ? 't' : 'ct');
  sameRows(
    liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(2500, { sideAt: flipped })),
    liveStats(SWEEP_EVENTS, sweepOpts(2500, { sideAt: flipped })),
    'sideAt replaced',
  );
});

test('incremental: UNSORTED rows fall back to the pure fold (correctness first)', () => {
  const cursor = createLiveStatsCursor();
  // Same rows, deliberately out of tick order: the forward walk would
  // miss the early kill, so the cursor must detect it and stop trusting
  // the fast path — while still returning the pure fold's answer.
  const shuffled = [
    SWEEP_EVENTS[10],
    SWEEP_EVENTS[4],
    SWEEP_EVENTS[3],
    SWEEP_EVENTS[12],
    SWEEP_EVENTS[1],
    SWEEP_EVENTS[13],
    SWEEP_EVENTS[0],
    SWEEP_EVENTS[14],
  ];
  for (const tick of [-100, 500, 1200, 2600]) {
    sameRows(
      liveStatsIncremental(cursor, shuffled, sweepOpts(tick)),
      liveStats(shuffled, sweepOpts(tick)),
      `unsorted @ ${tick}`,
    );
  }
  assert.equal(cursor.usable, false, 'the cursor remembers it cannot walk these rows');
});

test('incremental: every call returns a FRESH Map (the cards re-render on identity)', () => {
  const cursor = createLiveStatsCursor();
  const a = liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(1500));
  const b = liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(1500)); // same tick
  assert.notEqual(a, b, 'a derived consumer must see a new value every evaluation');
  assert.notEqual(a.get('A'), b.get('A'), 'rows are rebuilt, never mutated in place');
  sameRows(b, a, '…but the CONTENT is identical');
});

test('incremental: defensive inputs behave exactly like the pure fold', () => {
  const cursor = createLiveStatsCursor();
  sameRows(liveStatsIncremental(cursor, null, {}), liveStats(null, {}), 'null rows');
  sameRows(liveStatsIncremental(cursor, [], {}), liveStats([], {}), 'empty rows');
  const oddOpts = {
    rounds: [null, { number: '1' }, { startTick: 'nope', number: 2 }],
    tick: '1500',
    steamIds: null,
    sideAt: null,
  };
  const rows = [null, { kind: 'kill' }, { ...CREDIT, kind: 'kill', tick: 'x', round: 1 }];
  sameRows(liveStatsIncremental(cursor, rows, oddOpts), liveStats(rows, oddOpts), 'odd rows');
  // A non-finite playhead folds nothing and starts no rounds.
  sameRows(
    liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts('nope')),
    liveStats(SWEEP_EVENTS, sweepOpts('nope')),
    'non-finite playhead',
  );
  // steamIds is output-only: swapping it between calls must not stale the cursor.
  sameRows(
    liveStatsIncremental(cursor, SWEEP_EVENTS, sweepOpts(2500, { steamIds: ['A', 'Z'] })),
    liveStats(SWEEP_EVENTS, sweepOpts(2500, { steamIds: ['A', 'Z'] })),
    'steamIds swapped',
  );
  // A null cursor is the pure fold.
  sameRows(liveStatsIncremental(null, SWEEP_EVENTS, sweepOpts(2500)), liveStats(SWEEP_EVENTS, sweepOpts(2500)), 'null cursor');
});

// --- Pending: a match with no kill_credit yet ---------------------------------
//
// An unanalyzed match's kill rows carry NULL credit flags (EventRow nil).
// There is no stored credit to read, so the fold must never guess a K/D/A
// number (and never show 0): every row reports pending with null K/D/A,
// while the damage-side ADR still folds as before.

const UNANALYZED = { kind: 'kill', tick: 100, round: 1, attacker: 'A', victim: 'X' }; // no flags

test('pending: a loaded live kill with no stored credit → every row pending, K/D/A null (never 0)', () => {
  const out = fold([
    UNANALYZED,
    dmg({ attacker: 'A', victim: 'X', dmg: 30 }),
  ]);
  for (const id of ['A', 'B', 'C', 'X', 'Y']) {
    const row = out.get(id);
    assert.equal(row.pending, true, `${id} is pending`);
    assert.equal(row.k, null, `${id} K is pending, not 0`);
    assert.equal(row.d, null, `${id} D is pending, not 0`);
    assert.equal(row.a, null, `${id} A is pending, not 0`);
  }
  assert.equal(out.get('A').adr, 30 / 2, 'damage (and so ADR) is not pending');
});

test('pending: ONE unflagged live kill makes the whole match pending, flagged kills included', () => {
  const out = fold([kill({ attacker: 'A', victim: 'X' }), UNANALYZED]);
  assert.equal(out.get('A').pending, true);
  assert.equal(out.get('A').k, null, 'the flagged kill is not shown while the match is pending');
});

test('pending: a post-match kill with no credit row does NOT make an analyzed match pending', () => {
  const out = fold([
    kill({ attacker: 'A', victim: 'X' }),
    { kind: 'kill', tick: 1200, round: 2, attacker: 'B', victim: 'Y', postMatch: true },
  ]);
  assert.equal(out.get('A').pending, false);
  assert.equal(out.get('A').k, 1);
  assert.equal(out.get('B').k, 0, 'a post-match kill has no stored credit, so it folds nothing');
});

test('pending: the cursor carries the pending state exactly like the pure fold', () => {
  const rows = [
    { kind: 'damage', tick: 10, round: 1, attacker: 'A', victim: 'X', dmg: 30 },
    UNANALYZED,
    kill({ attacker: 'A', victim: 'X', tick: 1200, round: 2 }),
  ];
  const cursor = createLiveStatsCursor();
  for (const tick of [0, 100, 1300, 2000]) {
    const got = liveStatsIncremental(cursor, rows, sweepOpts(tick));
    sameRows(got, liveStats(rows, sweepOpts(tick)), `pending @ ${tick}`);
    assert.equal(got.get('A').pending, true);
  }
});
