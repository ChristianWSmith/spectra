// Tests for the defuse-kit lookup (lib/replay/kits.js). The rule runs in the
// producer (internal/analytics/defusekits.go, pinned by its Go tests and the
// golden equivalence fixture); these tests pin the lookup over the stream's
// kits block: the held intervals, the drop windows keyed by row identity, the
// open ends, the unknown answer and the malformed-block tolerance.
// Run: node --test src/lib/kits.test.js   (from frontend/).
import test from 'node:test';
import assert from 'node:assert/strict';

import { buildKitEvidence } from './replay/kits.js';

const kits = {
  holds: [
    ['111', 100, 300],
    ['111', 400, null],
    ['222', 50, 60],
  ],
  windows: [
    [-7, 200, 500],
    [-8, 250, null],
  ],
};

const drop = (id, extra = {}) => ({ id, kind: 'weapon_drop', tick: 200, round: 1, steamId: '111', ...extra });

test('no kits block is the unknown answer (null), not a fabricated false', () => {
  assert.equal(buildKitEvidence([], null), null);
  assert.equal(buildKitEvidence([], undefined), null);
  assert.equal(buildKitEvidence([], { holds: [] }), null, 'a block without windows is malformed');
});

test('hasKitAt: held intervals are half-open [from, to)', () => {
  const ev = buildKitEvidence([], kits);
  assert.equal(ev.hasKitAt('111', 99), false);
  assert.equal(ev.hasKitAt('111', 100), true, 'visible at from');
  assert.equal(ev.hasKitAt('111', 299), true);
  assert.equal(ev.hasKitAt('111', 300), false, 'gone at to');
  assert.equal(ev.hasKitAt('111', 350), false, 'between intervals');
  assert.equal(ev.hasKitAt('111', 400), true);
  assert.equal(ev.hasKitAt('111', 1e9), true, 'an open end runs to the match end');
});

test('hasKitAt: an unknown player is false, a call with no key or tick is null', () => {
  const ev = buildKitEvidence([], kits);
  assert.equal(ev.hasKitAt('999', 150), false, 'a player with no holds never holds a kit');
  assert.equal(ev.hasKitAt('222', 55), true);
  assert.equal(ev.hasKitAt('', 150), null, 'no player key');
  assert.equal(ev.hasKitAt(null, 150), null, 'no player key');
  assert.equal(ev.hasKitAt('111', NaN), null, 'a non-finite tick');
});

test('drops: a kit drop row maps to its window, keyed by the row object', () => {
  const a = drop(-7);
  const b = drop(-8);
  const other = { id: -9, kind: 'weapon_drop', tick: 200, round: 1, steamId: '111' };
  const ev = buildKitEvidence([a, b, other], kits);
  assert.deepEqual(ev.drops.get(a), { from: 200, to: 500 });
  assert.deepEqual(ev.drops.get(b), { from: 250, to: Infinity }, 'an open end is Infinity');
  assert.equal(ev.drops.has(other), false, 'an id with no window is never drawn');
});

test('drops: only weapon_drop rows are windowed, even when the id matches', () => {
  const pickup = { id: -7, kind: 'weapon_pickup', tick: 200, round: 1, steamId: '111' };
  const ev = buildKitEvidence([pickup], kits);
  assert.equal(ev.drops.size, 0);
});

test('malformed stream entries are skipped, never guessed', () => {
  const ev = buildKitEvidence([drop(-7)], {
    holds: [['111', 10, 20], ['111', 'x', 30], 'junk', [42, 1, 2]],
    windows: [[-7, 200, 500], [-8, 'x', 3], null],
  });
  assert.equal(ev.hasKitAt('111', 15), true);
  assert.equal(ev.hasKitAt('111', 25), false);
  assert.equal(ev.drops.size, 1);
});
