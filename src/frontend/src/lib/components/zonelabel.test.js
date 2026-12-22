import { test } from 'node:test';
import assert from 'node:assert/strict';
import { placeZoneLabels, placeZoneLabelsCached, translatePlacements } from './zonelabel.js';
import { inPoly } from './zonefootprint.js';

// A label is 0.6 px wide per character and px tall, so the box half sizes are easy to reason about.
const measure = (text, px) => text.length * px * 0.6;
const rect = (x0, y0, x1, y1) => [[x0, y0], [x1, y0], [x1, y1], [x0, y1]];
const L = [[0, 0], [200, 0], [200, 40], [40, 40], [40, 200], [0, 200]];

// The box of a placement, checked on a grid of points: every point must be inside the outer loop and outside the holes.
function boxInside(p, outer, holes = []) {
  const hw = measure('Label', p.px) / 2;
  const hh = p.px / 2;
  for (let i = 0; i <= 8; i++) {
    for (let j = 0; j <= 4; j++) {
      const pt = [p.x - hw + (2 * hw * i) / 8, p.y - hh + (2 * hh * j) / 4];
      if (!inPoly(pt, outer) || holes.some((h) => inPoly(pt, h))) return false;
    }
  }
  return true;
}

test('L-shaped area: a seed whose box would cross the inner corner moves to a box that fits', () => {
  const seed = [30, 36]; // inside the left arm, but its box reaches past the concave corner (40, 40)
  const groups = [{ label: 'Label', holes: [], areas: [{ loops: [L], anchor: seed, size: 1 }] }];
  const out = placeZoneLabels(groups, { measure, dpr: 1 });
  assert.equal(out.length, 1);
  assert.equal(out[0].px, 11);
  assert.ok(boxInside(out[0], L), 'the box is inside the L');
  assert.notDeepEqual([out[0].x, out[0].y], seed);
});

test('a seed whose box already fits is kept', () => {
  const sq = rect(0, 0, 200, 200);
  const groups = [{ label: 'Label', holes: [], areas: [{ loops: [sq], anchor: [100, 100], size: 1 }] }];
  const out = placeZoneLabels(groups, { measure, dpr: 1 });
  assert.deepEqual([out[0].x, out[0].y, out[0].px], [100, 100, 11]);
});

test('thin strip: the font shrinks until the box fits', () => {
  // 8.6 px tall: 11, 10 and 9 px boxes are too tall; 8 px fits.
  const strip = rect(0, 0, 300, 8.6);
  const groups = [{ label: 'Label', holes: [], areas: [{ loops: [strip], anchor: [20, 4.3], size: 1 }] }];
  const out = placeZoneLabels(groups, { measure, dpr: 1 });
  assert.equal(out.length, 1);
  assert.equal(out[0].px, 8);
  assert.ok(boxInside(out[0], strip));
});

test('thin strip that fits no font: the largest area keeps its label at the smallest font', () => {
  const strip = rect(0, 0, 300, 5);
  const groups = [{ label: 'Label', holes: [], areas: [{ loops: [strip], anchor: [20, 2.5], size: 1 }] }];
  const out = placeZoneLabels(groups, { measure, dpr: 1 });
  assert.equal(out.length, 1);
  assert.equal(out[0].px, 8);
});

test('a smaller area that fits no font drops its label; the largest keeps its own', () => {
  const big = rect(0, 0, 200, 200);
  const tiny = rect(90, 90, 110, 110); // 20 px wide: no font of 8 px or more fits "Label"
  const groups = [
    {
      label: 'Label',
      holes: [],
      areas: [
        { loops: [big], anchor: [100, 100], size: 40000 },
        { loops: [tiny], anchor: [100, 100], size: 400 },
      ],
    },
  ];
  const out = placeZoneLabels(groups, { measure, dpr: 1 });
  assert.equal(out.length, 1, 'only the largest area of the group is labelled');
  assert.deepEqual([out[0].x, out[0].y], [100, 100]);
});

test('hole avoidance: a label in a frame-shaped area stays out of the hole', () => {
  const outer = rect(0, 0, 200, 200);
  const hole = rect(40, 40, 160, 160);
  const groups = [{ label: 'Label', holes: [hole], areas: [{ loops: [outer], anchor: [100, 100], size: 1 }] }];
  const out = placeZoneLabels(groups, { measure, dpr: 1 });
  assert.equal(out.length, 1);
  assert.ok(boxInside(out[0], outer, [hole]), 'the box is in the frame, not in the hole');
});

test('two overlapping labels: the smaller moves away from the larger one', () => {
  const sq = rect(0, 0, 200, 200);
  const groups = [
    { label: 'Label', holes: [], areas: [{ loops: [sq], anchor: [100, 100], size: 40000 }] },
    { label: 'Label', holes: [], areas: [{ loops: [sq], anchor: [100, 100], size: 39999 }] },
  ];
  const out = placeZoneLabels(groups, { measure, dpr: 1 });
  assert.equal(out.length, 2);
  const [a, b] = out;
  assert.equal(a.px, 11);
  assert.deepEqual([a.x, a.y], [100, 100]);
  const apart = Math.abs(a.x - b.x) >= (measure('Label', a.px) + measure('Label', b.px)) / 2
    || Math.abs(a.y - b.y) >= (a.px + b.px) / 2;
  assert.ok(apart, 'the two boxes do not overlap');
});

test('determinism: the same input gives the same placements', () => {
  const groups = [
    { label: 'A', holes: [rect(40, 40, 60, 60)], areas: [{ loops: [rect(0, 0, 100, 100)], anchor: [50, 50], size: 10000 }] },
    { label: 'B', holes: [], areas: [{ loops: [L], anchor: [30, 36], size: 8000 }, { loops: [rect(300, 0, 330, 8.6)], anchor: [315, 4.3], size: 240 }] },
  ];
  const first = placeZoneLabels(groups, { measure, dpr: 2 });
  assert.deepEqual(placeZoneLabels(groups, { measure, dpr: 2 }), first);
  assert.ok(first.length >= 2);
});

test('empty input and unlabelled groups place nothing', () => {
  assert.deepEqual(placeZoneLabels([], { measure, dpr: 1 }), []);
  const groups = [{ label: '', holes: [], areas: [{ loops: [rect(0, 0, 100, 100)], anchor: [50, 50], size: 1 }] }];
  assert.deepEqual(placeZoneLabels(groups, { measure, dpr: 1 }), []);
});

// --- translation invariance ---------------------------------------------------
// The pan fast path's foundation: a pan shifts EVERY input (loops, holes,
// anchors) by the same (dx, dy) and must shift every placement by exactly
// that — the grid search, the fit tests and the placed-box avoidance are all
// bbox-relative, so nothing but the translation changes. placeZoneLabelsCached
// places once and translates on a pan-only move because THIS holds.
const shiftLoop = (loop, dx, dy) => loop.map(([x, y]) => [x + dx, y + dy]);
const fixtureAt = (dx, dy) => [
  {
    label: 'Alpha',
    holes: [shiftLoop(rect(40, 40, 60, 60), dx, dy)],
    areas: [{ loops: [shiftLoop(rect(0, 0, 200, 200), dx, dy)], anchor: [50 + dx, 50 + dy], size: 10000 }],
  },
  {
    label: 'Beta',
    holes: [],
    areas: [
      { loops: [shiftLoop(L, dx, dy)], anchor: [30 + dx, 36 + dy], size: 8000 },
      { loops: [shiftLoop(rect(300, 0, 330, 8.6), dx, dy)], anchor: [315 + dx, 4.3 + dy], size: 240 },
    ],
  },
];

test('translation invariance: shifting every input shifts every placement by the same delta', () => {
  const base = placeZoneLabels(fixtureAt(0, 0), { measure, dpr: 1 });
  assert.ok(base.length >= 2, `placements: ${base.length}`);
  for (const [dx, dy] of [
    [137.5, -42.25],
    [-900.4, 613.75],
  ]) {
    const moved = placeZoneLabels(fixtureAt(dx, dy), { measure, dpr: 1 });
    assert.equal(moved.length, base.length, `(${dx}, ${dy}): a placement dropped or appeared`);
    moved.forEach((m, i) => {
      assert.equal(m.g, base[i].g, `(${dx}, ${dy}): group ${i}`);
      assert.equal(m.px, base[i].px, `(${dx}, ${dy}): font of group ${i}`);
      // Not bit-exact (the search re-runs its arithmetic on shifted
      // coordinates), but the delta must round-trip to sub-pixel error.
      assert.ok(Math.abs(m.x - (base[i].x + dx)) < 1e-6, `(${dx}, ${dy}): x ${m.x} vs ${base[i].x + dx}`);
      assert.ok(Math.abs(m.y - (base[i].y + dy)) < 1e-6, `(${dx}, ${dy}): y ${m.y} vs ${base[i].y + dy}`);
    });
  }
});

test('placeZoneLabelsCached: a zoom reuses the placement and only scales its centres (no re-search)', () => {
  const cache = { sig: null, dpr: 0, placed: [] };
  let measures = 0;
  const counting = (text, px) => {
    measures++;
    return measure(text, px);
  };
  const sig = ['set-a', 'tf-1', 1];
  const base = placeZoneLabelsCached(fixtureAt(0, 0), { measure: counting, dpr: 1, sig }, cache);
  const placedOnce = measures;
  // A zoom step: the zoom is NOT in the sig, so no re-place and no re-measure.
  // The centres scale about the origin, then translate; the font size is a
  // screen size and comes back unchanged.
  const z = 1.6;
  const tx = 31.5;
  const ty = -12;
  const zoomed = placeZoneLabelsCached(fixtureAt(0, 0), { measure: counting, dpr: 1, tx, ty, scale: z, sig }, cache);
  assert.equal(measures, placedOnce, 'a zoom step runs no measureText');
  assert.equal(zoomed.length, base.length);
  zoomed.forEach((p, i) => {
    assert.ok(Math.abs(p.x - (base[i].x * z + tx)) < 1e-9, `label ${i}: x ${p.x} vs ${base[i].x * z + tx}`);
    assert.ok(Math.abs(p.y - (base[i].y * z + ty)) < 1e-9, `label ${i}: y ${p.y} vs ${base[i].y * z + ty}`);
    assert.equal(p.px, base[i].px, `label ${i}: the font stays at its screen size`);
    assert.equal(p.g, base[i].g);
  });
  // The cached slot is not mutated by a zoom: the next unzoomed draw is the base.
  const back = placeZoneLabelsCached(fixtureAt(0, 0), { measure: counting, dpr: 1, sig }, cache);
  assert.deepEqual(back, base);
  assert.equal(measures, placedOnce, 'returning to zoom 1 still runs no search');
  // A zone-shape change (a different sig element) still re-places at any zoom.
  placeZoneLabelsCached(fixtureAt(0, 0), { measure: counting, dpr: 1, scale: z, sig: ['set-b', 'tf-1', 1] }, cache);
  assert.ok(measures > placedOnce, 'a zone-set change re-runs the search');
});

test('placeZoneLabelsCached: a pan-only move reuses the placement and only translates it', () => {
  const cache = { sig: null, dpr: 0, placed: [] };
  let measures = 0;
  const counting = (text, px) => {
    measures++;
    return measure(text, px);
  };
  const sig = ['set-a', 'tf-1', 1];
  const base = placeZoneLabelsCached(fixtureAt(0, 0), { measure: counting, dpr: 1, sig }, cache);
  const placedOnce = measures;
  assert.ok(placedOnce > 0, 'the first call runs the search');
  // The cached placement IS the direct placement (nothing was skipped).
  assert.deepEqual(base, placeZoneLabels(fixtureAt(0, 0), { measure, dpr: 1 }));
  // A pan-only move: same sig, new translation — no re-place, no
  // re-measure; the result is the base translated, and it matches a
  // FRESH placement of the shifted geometry (the invariance pin).
  const dx = 137.5;
  const dy = -42.25;
  const panned = placeZoneLabelsCached(fixtureAt(0, 0), { measure: counting, dpr: 1, tx: dx, ty: dy, sig }, cache);
  assert.equal(measures, placedOnce, 'a pan-only move runs no measureText');
  assert.deepEqual(panned, translatePlacements(base, dx, dy));
  const fresh = placeZoneLabels(fixtureAt(dx, dy), { measure, dpr: 1 });
  panned.forEach((p, i) => {
    assert.ok(Math.abs(p.x - fresh[i].x) < 1e-6 && Math.abs(p.y - fresh[i].y) < 1e-6, `placement ${i} drifts from a fresh one`);
  });
  // A change in ANY sig element re-places (and re-measures). The output
  // below is identical — the geometry did not change — so the pin is the
  // measure COUNT: sig is the cache key, never an input to the search.
  placeZoneLabelsCached(fixtureAt(0, 0), { measure: counting, dpr: 1, sig: ['set-b', 'tf-1', 1] }, cache);
  assert.ok(measures > placedOnce, 'a sig change re-runs the search');
  // A dpr change re-places too (the font ladder changes with it).
  const hi = placeZoneLabelsCached(fixtureAt(0, 0), { measure: counting, dpr: 2, sig: ['set-b', 'tf-1', 1] }, cache);
  assert.ok(measures > placedOnce + 1, 'a dpr change re-runs the search');
  assert.notDeepEqual(hi, base);
  // No cache slot: a plain placement, translation applied (cache-less
  // callers — or a null slot — degrade to the direct call).
  const slotless = placeZoneLabelsCached(fixtureAt(0, 0), { measure, dpr: 1, tx: dx, ty: dy }, null);
  assert.deepEqual(slotless, translatePlacements(placeZoneLabels(fixtureAt(0, 0), { measure, dpr: 1 }), dx, dy));
});
