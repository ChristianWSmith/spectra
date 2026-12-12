// zoneramp.test.js — the Zones radar's colour maths (lib/components/zoneramp.js).
// Pure numbers in, a ramp position and a CSS colour out: this is where the
// geometry/colour half is pinned, because a jsdom harness gets no pixels from
// a canvas (test/zones-panels.dom.mjs asserts the DRAW CALLS instead).
//
// What is pinned here:
//   * the stops are heatramp's own tables — but since the owner's 2026-12-11
//     ruling (the heatmap/zones batch, items 8/9) the zones ride heatramp's
//     ZONE_STOPS / ZONE_STOPS_CB, NOT HEAT_STOPS: a zone's gradient runs
//     transparent → red and ends on a solid red, never the white-hot core.
//     The same day's item-9 ruling ("the K/D gradient should be red (bad) to
//     green (good)", zones only) then moved the kd BRANCH's tables onto the
//     zones' own halves too — ZONE_KD_BAD_STOPS (red) below the 1.0 split,
//     ZONE_KD_GOOD_STOPS (green) above it, blue/orange under the colorblind
//     flag. This SUPERSEDES the prior ruling this file used to pin ("the
//     stops are heatramp's own tables — the same kinds use the same color
//     scales") FOR ZONES, sequential AND kd alike: the heatmap's raster,
//     legend, CSS fallbacks and heatramp.test.js still pin HEAT_STOPS /
//     HEAT_STOPS_CB / DEATH_STOPS unchanged — heatramp.test.js staying green
//     is the proof those tables did not move;
//   * sequential kinds run the heatmap's sqrt curve over the drawn max;
//   * kd is the RATIO (kills ÷ max(deaths, 1)) split at 1.0, not the
//     heatmap's signed kills − deaths split at 0 — the ratified divergence;
//   * a stored NULL paints nothing (the label's dash has a canvas twin),
//     while a real 0 takes the ramp's worst end;
//   * every fill runs at HALF opacity (owner, 2026-12-11): zoneramp.js
//     halves alpha at its OUTPUT, so these tables keep their own alphas —
//     the discipline pins below are over the TABLES, the rgba pins over
//     what zoneFill returns.
import test from 'node:test';
import assert from 'node:assert/strict';
import { zoneScale, zoneT, zoneFill } from './zoneramp.js';
import {
  ZONE_STOPS_CB,
  ZONE_KD_BAD_STOPS,
  ZONE_KD_GOOD_STOPS,
  ZONE_KD_BAD_STOPS_CB,
  ZONE_KD_GOOD_STOPS_CB,
  HEAT_STOPS,
} from '../heatramp.js';

const rgb = (css) => css.match(/rgba\((\d+), (\d+), (\d+)/).slice(1).map(Number);

// The colorblind discipline check heatramp.test.js runs over
// HEAT_STOPS_CB: composited over the dark stage and the tan map, each
// stop must be lighter than the one before it, so the ramp reads
// without hue.
const relLum = (r, g, b) => {
  const lin = (c) => {
    const v = c / 255;
    return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
};
const compositeOver = ([, r, g, b, a], [br, bg, bb]) => [
  r * a + br * (1 - a),
  g * a + bg * (1 - a),
  b * a + bb * (1 - a),
];
const BACKGROUNDS = [
  [0x0a, 0x0d, 0x12],
  [0x8e, 0x7c, 0x5c],
];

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
  assert.equal(zoneT(4, 'kd', 3), 1); // sqrt(3 / 3), the good (green) end
  assert.ok(zoneT(0.5, 'kd', 3) < 0); // below the split → the bad (red) half
  assert.ok(zoneT(0.5, 'kd', 3) === -Math.sqrt(0.5 / 3));
  // Every drawn zone sitting on the split scales to nothing rather than to
  // full heat, and a lone zone never paints hotter than its own maximum.
  assert.equal(zoneScale([1], 'kd'), 0);
  assert.equal(zoneT(1, 'kd', 0), 0);
  assert.equal(zoneScale([0.5], 'kd'), 0.5);
  assert.equal(zoneT(0.5, 'kd', 0.5), -1);
});

test('zoneFill paints with the zones ramp — transparent to red, no white end — and nothing without a value', () => {
  // A real 0 is a value: it takes the ramp's worst end (the transparent first
  // stop — the same answer the heatmap's curve gives a zero cell).
  assert.equal(zoneFill(0, 'presence', 10), 'rgba(251, 172, 24, 0)');
  // Full heat is the zones ramp's SOLID RED core (the owner's 2026-12-11
  // ruling: alpha → red, never the heatmap's white-hot end) — rendered at
  // HALF opacity, the same day's later ruling (the halving lives in
  // zoneramp.js's output, never in these tables).
  assert.equal(zoneFill(10, 'presence', 10), 'rgba(220, 28, 28, 0.5)');
  // …and it is emphatically NOT the heatmap's end stop: HEAT_STOPS did not move.
  assert.notEqual(zoneFill(10, 'presence', 10), 'rgba(255, 242, 214, 1)');
  assert.equal(HEAT_STOPS.at(-1).slice(1).join(','), '255,242,214,1', 'heatmap core untouched');
  // The colorblind flag takes heatramp's colorblind ZONE table for the same role.
  assert.equal(zoneFill(10, 'presence', 10, true), 'rgba(255, 84, 64, 0.5)');
  // No stored value paints NOTHING — the label's dash has a canvas twin.
  assert.equal(zoneFill(null, 'presence', 10), null);
  assert.equal(zoneFill(NaN, 'presence', 10), null);
  assert.equal(zoneFill(5, 'presence', null), null);
});

test('ZONE_STOPS_CB follows heatramp\'s colorblind discipline: lightness rises monotonically over both backgrounds', () => {
  // The same check heatramp.test.js runs over HEAT_STOPS_CB (helpers at
  // the top of this file). The zero stop starts transparent and the last
  // stop is opaque red.
  assert.equal(ZONE_STOPS_CB[0][4], 0, 'the zero stop is transparent');
  assert.equal(ZONE_STOPS_CB.at(-1)[4], 1, 'the last stop is opaque');
  const last = ZONE_STOPS_CB.at(-1);
  assert.ok(last[1] > last[3] * 3, `the end stop rgb(${last[1]},${last[2]},${last[3]}) reads red`);
  for (const bg of BACKGROUNDS) {
    const lum = ZONE_STOPS_CB.map((s) => relLum(...compositeOver(s, bg)));
    for (let i = 1; i < lum.length; i++) {
      assert.ok(lum[i] > lum[i - 1], `lightness rises at stop ${i} over bg ${bg.join(',')}`);
    }
  }
});

test('zoneFill: below the 1.0 split the zones\' red K/D half, above it the green half', () => {
  const scale = zoneScale([0.5, 4], 'kd');
  const below = rgb(zoneFill(0.5, 'kd', scale));
  const above = rgb(zoneFill(4, 'kd', scale));
  // The bad half is the RED family: red is the dominant channel however far
  // below the split the zone sits (item-9 ruling: bad K/D reads red).
  assert.ok(below[0] > below[1] && below[0] > below[2], JSON.stringify(below));
  // …and emphatically NOT the deaths ramp the kd branch used to ride: the
  // heatmap's blue pole stays put but the zones no longer paint it.
  assert.notEqual(zoneFill(0.5, 'kd', 0.5), 'rgba(26, 80, 237, 1)');
  // The good half is the GREEN family: green is the dominant channel, and
  // the pole is the solid green the ramp ends on (no white, no amber).
  assert.ok(above[1] > above[0] && above[1] > above[2], JSON.stringify(above));
  assert.equal(zoneFill(4, 'kd', 3), 'rgba(30, 160, 70, 0.5)', 'the good pole is the zones\' green');
  assert.equal(zoneFill(0.5, 'kd', 0.5), 'rgba(220, 28, 28, 0.5)', 'the bad pole is the zones\' red');
  // Exactly on the split the curve lands on zero — the green half's
  // transparent center stop (the split itself never moves off 1.0).
  assert.equal(zoneFill(1, 'kd', scale), 'rgba(178, 235, 190, 0)');
  // Colorblind takes the blue/orange substitute halves: blue below the
  // split (red's bad role), orange above it (green's good role).
  const belowCb = rgb(zoneFill(0.5, 'kd', scale, true));
  const aboveCb = rgb(zoneFill(4, 'kd', scale, true));
  assert.ok(belowCb[2] > belowCb[0] && belowCb[2] > belowCb[1], JSON.stringify(belowCb));
  assert.ok(aboveCb[0] > aboveCb[1] && aboveCb[0] > aboveCb[2], JSON.stringify(aboveCb));
  assert.equal(zoneFill(0.5, 'kd', 0.5, true), 'rgba(243, 250, 255, 0.5)', 'the bad CB pole reads blue');
  assert.equal(zoneFill(4, 'kd', 3, true), 'rgba(255, 248, 215, 0.5)', 'the good CB pole reads orange');
});

test('ZONE_KD_*_STOPS_CB follow heatramp\'s colorblind discipline: lightness rises monotonically over both backgrounds', () => {
  // The same check heatramp.test.js runs over HEAT_STOPS_CB and this file
  // runs over ZONE_STOPS_CB: composited over the dark stage and the tan
  // map, each stop must be lighter than the one before it, so each half
  // reads without hue. Both kd halves start transparent at the split and
  // end on an opaque pole.
  for (const stops of [ZONE_KD_BAD_STOPS_CB, ZONE_KD_GOOD_STOPS_CB]) {
    assert.equal(stops[0][4], 0, 'the center stop is transparent');
    assert.equal(stops.at(-1)[4], 1, 'the pole stop is opaque');
    for (const bg of BACKGROUNDS) {
      const lum = stops.map((s) => relLum(...compositeOver(s, bg)));
      for (let i = 1; i < lum.length; i++) {
        assert.ok(lum[i] > lum[i - 1], `lightness rises at stop ${i} over bg ${bg.join(',')}`);
      }
    }
  }
  // The semantics survive the substitute: the bad pole is blue-dominant,
  // the good pole orange (red-dominant, blue well below red) — and in
  // normal vision the same roles read red / green.
  const badCb = ZONE_KD_BAD_STOPS_CB.at(-1);
  assert.ok(badCb[3] > badCb[1], `the bad CB pole rgb(${badCb[1]},${badCb[2]},${badCb[3]}) reads blue`);
  const goodCb = ZONE_KD_GOOD_STOPS_CB.at(-1);
  assert.ok(goodCb[1] > goodCb[3] * 1.1, `the good CB pole rgb(${goodCb[1]},${goodCb[2]},${goodCb[3]}) reads orange`);
  const bad = ZONE_KD_BAD_STOPS.at(-1);
  assert.ok(bad[1] > bad[2] * 3, `the bad pole rgb(${bad[1]},${bad[2]},${bad[3]}) reads red`);
  const good = ZONE_KD_GOOD_STOPS.at(-1);
  assert.ok(good[2] > good[1] * 2 && good[2] > good[3] * 2, `the good pole rgb(${good[1]},${good[2]},${good[3]}) reads green`);
});
