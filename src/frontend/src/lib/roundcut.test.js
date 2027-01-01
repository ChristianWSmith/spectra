// Tests for the unified round-boundary cleanup rule (lib/replay/
// roundcut.js): THE one rule the replay renderer uses to stop entities
// from lingering past their round (smoke/fire areas, detonation pops,
// grenade arcs, decoy rest windows, death X, dropped items).
//
// A round owns every tick from its first tick to the tick before the
// next round's first tick. Winning is an event inside the round, so the
// round_end is NEVER a cut: roundCutTick is the next round_start after the
// row, and the last round of a match (no following start) has no cut.
// Plus ROUND_POLICY (which rule each pre-bucketed drawBucket obeys) and
// entityEndTick (min(own lifetime, cut) with the fallback semantics).
//
// The renderer-side end-to-end behavior (gone AT the boundary, scrub
// re-derivation, the P2 grace) is pinned in src/lib/renderer.test.js.
// Run: node --test src/lib/roundcut.test.js (from frontend/; the lib
// test glob src/lib/*.test.js picks it up too).
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  ROUND_POLICY,
  roundCutTick as cutOverStoredRounds,
  entityEndTick as endOverStoredRounds,
} from './replay/roundcut.js';

// The fixtures below are round_start rows; the stored rounds are derived from
// them (roundEndTick = the next start - 1, the last round open to the end).
const storedRounds = (starts) => {
  const sorted = starts.slice().sort((a, b) => a.tick - b.tick);
  return sorted.map((s, i) => ({ number: s.round, startTick: s.tick, roundEndTick: i + 1 < sorted.length ? sorted[i + 1].tick - 1 : 1e6 }));
};
const asRounds = (starts) => (Array.isArray(starts) ? storedRounds(starts) : null);
const roundCutTick = (row, starts) => cutOverStoredRounds(row, asRounds(starts));
const entityEndTick = (row, opts, starts) => endOverStoredRounds(row, opts, asRounds(starts));

// one round of evidence, shared by the entityEndTick cases below
const starts0 = () => [{ round: 2, tick: 450 }];

// --- roundCutTick (the areas' and the evidence windows' rule) ---------------

test('roundCutTick: the next round_start after the row is the cut (the end of the post-round extra time)', () => {
  const row = { round: 1, tick: 100 };
  const starts = [{ round: 2, tick: 450 }]; // the next freeze time begins here
  assert.equal(roundCutTick(row, starts), 450);
  // order-independent: the earliest start after the row wins
  assert.equal(roundCutTick(row, [{ round: 3, tick: 900 }, ...starts]), 450);
  // a row stamped on the round's own tick range is still cut at the next freeze time
  assert.equal(roundCutTick({ round: 1, tick: 400 }, starts), 450);
});

test('roundCutTick: the match’s last round has no cut (it runs to the last tick)', () => {
  // no following round_start → null: the caller keeps its own terminators only
  assert.equal(roundCutTick({ round: 9, tick: 500 }, []), null);
  assert.equal(roundCutTick({ round: 9, tick: 500 }, null), null);
  // a start at or before the row is the row's own round's start: never a cut
  assert.equal(roundCutTick({ round: 9, tick: 500 }, [{ round: 9, tick: 500 }, { round: 8, tick: 100 }]), null);
});

test('roundCutTick: a row stamped AFTER its round’s win is cut only by the next round_start', () => {
  // The post-round C4-detonation shape: the row belongs to round 1 and
  // happens after the round was won. The next round's start (450) is the
  // boundary, and the earlier win is not a terminator.
  const starts = [{ round: 1, tick: 0 }, { round: 2, tick: 450 }, { round: 3, tick: 900 }];
  assert.equal(roundCutTick({ round: 1, tick: 420 }, starts), 450);
  assert.equal(roundCutTick({ round: 1, tick: 420 }, []), null);
  assert.equal(roundCutTick({ round: 1, tick: 420 }, null), null);
});

test('roundCutTick: no rows at all → null (never a fabricated boundary)', () => {
  const row = { round: 1, tick: 100 };
  assert.equal(roundCutTick(row, []), null);
  assert.equal(roundCutTick(row, null), null);
  assert.equal(roundCutTick(row, undefined), null);
  // non-finite input never produces a cut (NaN comparisons fail)
  assert.equal(roundCutTick({ round: 1, tick: NaN }, [{ round: 2, tick: 450 }]), null);
  assert.equal(roundCutTick(null, [{ round: 2, tick: 450 }]), null);
});

// --- the pops/arcs' rule (the stored round end) ------------------------------

test('P2: the round win is NEVER a terminator for a pop', () => {
  const row = { round: 1, tick: 100 };
  const starts = [{ round: 2, tick: 450 }];
  assert.equal(roundCutTick(row, starts), 450);
  assert.equal(roundCutTick(row, null), null);
  // entityEndTick with the 'pop' policy returns the NEXT round's start
  assert.equal(entityEndTick(row, { policy: 'pop' }, starts), 450);
  // no start after the row (the last round) → no cut at all
  assert.equal(entityEndTick(row, { policy: 'pop' }, [{ round: 1, tick: 0 }]), null);
  assert.equal(entityEndTick(row, { policy: 'pop' }, []), null);
  // a round_start AT the row is the row's own round's start: it cannot terminate it
  assert.equal(roundCutTick({ round: 2, tick: 450 }, starts), null);
  assert.equal(roundCutTick({ round: 2, tick: 500 }, [{ round: 2, tick: 450 }, { round: 3, tick: 600 }]), 600);
  // the row's round stops at its stored end: the next round's start - 1, cut at that + 1
  assert.equal(cutOverStoredRounds(row, [{ number: 1, startTick: 0, roundEndTick: 449 }, { number: 2, startTick: 450, roundEndTick: 999 }]), 450);
  assert.equal(cutOverStoredRounds(row, [{ number: 1, startTick: 0, roundEndTick: 300 }, { number: 2, startTick: 450, roundEndTick: 999 }]), 301);
});

// --- entityEndTick: min(own end, cut) with the fallbacks ----------------------

test('entityEndTick: the own lifetime caps the cut, and vice versa', () => {
  const row = { round: 1, tick: 128 };
  const starts = starts0();
  // own = 128 + 18 s · 64 = 1280; the cut is the next freeze time (450) → the cut wins
  assert.equal(entityEndTick(row, { policy: 'area', lifetimeS: 18, tickRate: 64 }, starts), 450);
  // no cut (last round) → the lifetime alone ends the entity
  assert.equal(entityEndTick(row, { policy: 'area', lifetimeS: 18, tickRate: 64 }, []), 1280);
  // cut shorter than the lifetime: the cut wins
  assert.equal(
    entityEndTick({ round: 1, tick: 420 }, { policy: 'area', lifetimeS: 7, tickRate: 64 }, starts),
    450,
  );
  // no own lifetime (a pop) → the cut alone, or null
  assert.equal(entityEndTick(row, { policy: 'pop' }, starts), 450);
  assert.equal(entityEndTick(row, { policy: 'pop' }, []), null);
  // an invalid tickRate defaults to 64 exactly like killEndTick
  assert.equal(entityEndTick(row, { policy: 'area', lifetimeS: 18, tickRate: 0 }, []), 1280);
});

test('entityEndTick: a NaN-tick row ends at 0 (it can never draw)', () => {
  // Same convention as killEndTick → 0: the draw loops' boundary
  // spelling `tick >= end && tick !== row.tick` skips it forever.
  assert.equal(entityEndTick({ round: 1, tick: NaN }, { policy: 'pop' }, []), 0);
  assert.equal(entityEndTick(null, { policy: 'pop' }, []), 0);
  assert.equal(entityEndTick({ round: 1, tick: NaN }, { policy: 'area', lifetimeS: 18, tickRate: 64 }, []), 0);
  // an unknown/absent policy is P3/P4: no round row ever cuts it, so
  // only an own lifetime the caller supplied can bound the entity
  assert.equal(entityEndTick({ round: 1, tick: 128 }, { lifetimeS: 18, tickRate: 64 }, starts0()), 128 + 18 * 64);
  assert.equal(entityEndTick({ round: 1, tick: 128 }, {}, starts0()), null);
});

test('entityEndTick: a recorded absolute endTick is the own end (beats lifetimeS, still cut)', () => {
  // The owner ruling (2026-11-12): use the DEMO's recorded end per entity
  // when available — world.js stamps it as `areaEndTick` and the renderer
  // passes it as opts.endTick. The seconds-based lifetimeS is the fallback.
  const row = { round: 1, tick: 128 };
  const starts = [{ round: 2, tick: 950 }]; // the next freeze time is the cut
  // no round rows → the recorded end alone, EXACT
  assert.equal(entityEndTick(row, { policy: 'area', endTick: 1540, tickRate: 64 }, []), 1540);
  // endTick PRECEDES the seconds lifetime (128 + 18·64 = 1280): the recorded end wins
  assert.equal(
    entityEndTick(row, { policy: 'area', endTick: 700, lifetimeS: 18, tickRate: 64 }, []),
    700,
    'endTick takes precedence over lifetimeS',
  );
  // a recorded end BEYOND the round is still MIN'd with the round cut
  assert.equal(
    entityEndTick(row, { policy: 'area', endTick: 5000, tickRate: 64 }, starts),
    950,
    'the round cut bounds a recorded end that would outlive the round',
  );
  assert.equal(
    entityEndTick(row, { policy: 'area', endTick: 700, tickRate: 64 }, starts),
    700,
    'a recorded end inside the round wins over the later cut',
  );
  // a NON-finite recorded end is unknown → fall back to lifetimeS
  assert.equal(entityEndTick(row, { policy: 'area', endTick: NaN, lifetimeS: 18, tickRate: 64 }, []), 1280);
  // no recorded end and no lifetime → the cut alone (or null)
  assert.equal(entityEndTick(row, { policy: 'area', endTick: undefined }, starts), 950);
  assert.equal(entityEndTick(row, { policy: 'area', endTick: undefined }, []), null);
  // a NaN row tick still ends at 0 whatever own end is supplied
  assert.equal(entityEndTick({ round: 1, tick: NaN }, { policy: 'area', endTick: 5000 }, []), 0);
});

// --- ROUND_POLICY: the ratified classification -------------------------------

test('ROUND_POLICY: P1 areas and P2 pops are classified; P3/P4 buckets are absent', () => {
  // P1 — the lingering areas (drawn as the area AND as their detonation
  // bloom, hence both rules on the same bucket)
  assert.deepEqual(ROUND_POLICY.smoke, ['area', 'pop']);
  assert.deepEqual(ROUND_POLICY.fire, ['area', 'pop']);
  // P2 — pops/arcs: detonation pops, bomb explode/defuse pops, grenade
  // flight arcs, the decoy rest/noise window
  for (const bucket of ['detonation', 'flash', 'he', 'throw', 'land', 'explode', 'defuse']) {
    assert.deepEqual(ROUND_POLICY[bucket], ['pop'], `${bucket} obeys the P2 rule`);
  }
  // P3 keep and P4 non-consolidations: deliberately ABSENT from the table
  for (const bucket of [
    'kill',
    'plant',
    'drop',
    'pickup',
    'wdrop',
    'wpickup',
    'damage',
    'disconnect',
    'round', // round_end: an event, never a cut
    'start',
    'plant_begin',
    'plant_abort',
    'defuse_start',
    'defuse_abort',
    '',
  ]) {
    assert.equal(ROUND_POLICY[bucket], undefined, `${bucket} is never round-cut here`);
  }
  assert.deepEqual(
    Object.keys(ROUND_POLICY).sort(),
    ['detonation', 'defuse', 'explode', 'fire', 'flash', 'he', 'land', 'smoke', 'throw'].sort(),
  );
});
