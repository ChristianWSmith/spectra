// zoneramp.test.js — the Zones radar's colour maths (lib/components/zoneramp.js).
// Pure numbers in, a ramp position and a CSS colour out: this is where the
// geometry/colour half is pinned, because a jsdom harness gets no pixels from
// a canvas (test/zones-panels.dom.mjs asserts the DRAW CALLS instead).
//
// What is pinned here:
//   * the stops are heatramp's own tables — the heatmap's colours, never a
//     second table (the owner's "the same kinds use the same color scales");
//   * sequential kinds run the heatmap's sqrt curve over the drawn max;
//   * kd is the RATIO (kills ÷ max(deaths, 1)) split at 1.0, not the
//     heatmap's signed kills − deaths split at 0 — the ratified divergence;
//   * a stored NULL paints nothing (the label's dash has a canvas twin),
//     while a real 0 takes the ramp's worst end.
import test from 'node:test';
import assert from 'node:assert/strict';
import { zoneScale, zoneT, zoneFill } from './zoneramp.js';

const rgb = (css) => css.match(/rgba\((\d+), (\d+), (\d+)/).slice(1).map(Number);

test('zoneScale: sequential kinds normalise over the largest drawn value', () => {
  assert.equal(zoneScale([1, 4, 9], 'presence'), 9);
  assert.equal(zoneScale([0, 0], 'kills'), 0);
  // Nothing drawn with a number → no radius, so nothing paints at full heat.
  assert.equal(zoneScale([], 'presence'), null);
  assert.equal(zoneScale([null, NaN, undefined], 'presence'), null);
});

test('zoneT: sequential kinds run the heatmap sqrt curve over that radius', () => {
  assert.equal(zoneT(0, 'presence', 9), 0);
  assert.equal(zoneT(9, 'presence', 9), 1);
  assert.equal(zoneT(2.25, 'presence', 9), 0.5); // sqrt(2.25 / 9)
  assert.equal(zoneT(100, 'presence', 9), 1); // clamped, never past the end stop
  // No stored value is NOT a zero: it has no position at all.
  assert.equal(zoneT(null, 'presence', 9), null);
  assert.equal(zoneT(NaN, 'presence', 9), null);
  assert.equal(zoneT(1, 'presence', null), null);
});

test('zoneT: kd is the ratio, split at 1.0', () => {
  // The radius is the largest DEVIATION from the split, not the largest ratio.
  assert.equal(zoneScale([0.5, 1, 4], 'kd'), 3);
  assert.equal(zoneT(1, 'kd', 3), 0); // exactly the split
  assert.equal(zoneT(4, 'kd', 3), 1); // sqrt(3 / 3), the kills end
  assert.ok(zoneT(0.5, 'kd', 3) < 0); // below the split → the deaths ramp
  assert.ok(zoneT(0.5, 'kd', 3) === -Math.sqrt(0.5 / 3));
  // Every drawn zone sitting on the split scales to nothing rather than to
  // full heat, and a lone zone never paints hotter than its own maximum.
  assert.equal(zoneScale([1], 'kd'), 0);
  assert.equal(zoneT(1, 'kd', 0), 0);
  assert.equal(zoneScale([0.5], 'kd'), 0.5);
  assert.equal(zoneT(0.5, 'kd', 0.5), -1);
});

test('zoneFill paints with the heatmap stops, and nothing at all without a value', () => {
  // A real 0 is a value: it takes the ramp's worst end (the transparent first
  // stop — the same answer the heatmap's curve gives a zero cell).
  assert.equal(zoneFill(0, 'presence', 10), 'rgba(251, 172, 24, 0)');
  // Full heat is the kills ramp's white-hot core.
  assert.equal(zoneFill(10, 'presence', 10), 'rgba(255, 242, 214, 1)');
  // The colorblind flag takes heatramp's colorblind table for the same role.
  assert.equal(zoneFill(10, 'presence', 10, true), 'rgba(255, 245, 200, 1)');
  // No stored value paints NOTHING — the label's dash has a canvas twin.
  assert.equal(zoneFill(null, 'presence', 10), null);
  assert.equal(zoneFill(NaN, 'presence', 10), null);
  assert.equal(zoneFill(5, 'presence', null), null);
});

test('zoneFill: below the 1.0 split the deaths ramp, above it the kills ramp', () => {
  const scale = zoneScale([0.5, 4], 'kd');
  const below = rgb(zoneFill(0.5, 'kd', scale));
  const above = rgb(zoneFill(4, 'kd', scale));
  // DEATH_STOPS is blue at every stop (its r and g never rise), so the deaths
  // side reads blue however far below the split the zone sits.
  assert.ok(below[2] > below[0], JSON.stringify(below));
  // The kills side rides amber → red → white-hot: the red channel is up.
  assert.ok(above[0] > 150, JSON.stringify(above));
  // Exactly on the split the curve lands on zero — the transparent stop.
  assert.equal(zoneFill(1, 'kd', scale), 'rgba(251, 172, 24, 0)');
});
