import { test } from 'node:test';
import assert from 'node:assert/strict';
import { placeZoneLabels } from './zonelabel.js';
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
