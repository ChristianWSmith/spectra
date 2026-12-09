import { test } from 'node:test';
import assert from 'node:assert/strict';
import { unionRects, unionPieces, convexMinus, convexOverlap, convexContains, areaOf, pointInConvex } from './zoneunion.js';

const rect = (x0, y0, x1, y1) => [[x0, y0], [x1, y0], [x1, y1], [x0, y1]];

// Rotate a loop so it starts at its lowest-left vertex, for stable compares.
function normalise(loop) {
  let k = 0;
  loop.forEach((p, i) => {
    const q = loop[k];
    if (p[0] < q[0] || (p[0] === q[0] && p[1] < q[1])) k = i;
  });
  return [...loop.slice(k), ...loop.slice(0, k)];
}

test('two overlapping rectangles give one L-shaped loop with the expected corners', () => {
  const loops = unionRects([rect(0, 0, 10, 10), rect(5, 5, 15, 15)]);
  assert.equal(loops.length, 1);
  assert.deepEqual(normalise(loops[0]), [
    [0, 0],
    [10, 0],
    [10, 5],
    [15, 5],
    [15, 15],
    [5, 15],
    [5, 10],
    [0, 10],
  ]);
});

test('a plus-shaped overlap gives one cross loop with twelve corners', () => {
  const loops = unionRects([rect(0, 4, 12, 8), rect(4, 0, 8, 12)]);
  assert.equal(loops.length, 1);
  assert.equal(loops[0].length, 12);
});

test('two touching rectangles give one loop around both', () => {
  const loops = unionRects([rect(0, 0, 10, 10), rect(10, 0, 20, 10)]);
  assert.equal(loops.length, 1);
  assert.deepEqual(normalise(loops[0]), [
    [0, 0],
    [20, 0],
    [20, 10],
    [0, 10],
  ]);
});

test('two separated rectangles give two loops', () => {
  const loops = unionRects([rect(0, 0, 10, 10), rect(20, 0, 30, 10)]);
  assert.equal(loops.length, 2);
  assert.deepEqual(loops.map((l) => l.length), [4, 4]);
});

test('a single rectangle gives one loop', () => {
  const loops = unionRects([rect(2, 3, 7, 9)]);
  assert.equal(loops.length, 1);
  assert.deepEqual(normalise(loops[0]), [
    [2, 3],
    [7, 3],
    [7, 9],
    [2, 9],
  ]);
});

test('a rectangle inside another gives one loop, with no hole', () => {
  const loops = unionRects([rect(0, 0, 10, 10), rect(2, 2, 4, 4)]);
  assert.equal(loops.length, 1);
  assert.equal(loops[0].length, 4);
});

test('a footprint that is not axis-aligned returns null, so the caller draws pieces apart', () => {
  const diamond = [[5, 0], [10, 5], [5, 10], [0, 5]];
  assert.equal(unionRects([rect(0, 0, 10, 10), diamond]), null);
});

test('no footprints give no loops', () => {
  assert.deepEqual(unionRects([]), []);
});

const tri = (...pts) => pts;
const sumArea = (polys) => polys.reduce((s, p) => s + areaOf(p), 0);

test('convexMinus: a square with an inner square cut out leaves the ring area, as convex pieces', () => {
  const pieces = convexMinus(rect(0, 0, 10, 10), rect(4, 4, 6, 6));
  assert.equal(sumArea(pieces), 96);
  assert.ok(pieces.length >= 2);
});

test('convexMinus: partial overlap removes only the shared area', () => {
  const pieces = convexMinus(rect(0, 0, 10, 10), rect(5, 5, 15, 15));
  assert.equal(sumArea(pieces), 75);
});

test('convexMinus: a non-convex result is a set of convex pieces (triangle minus corner square)', () => {
  const pieces = convexMinus(tri([0, 0], [10, 0], [0, 10]), rect(0, 0, 5, 5));
  assert.equal(sumArea(pieces), 50 - 25);
  for (const p of pieces) assert.ok(convexContains(tri([0, 0], [10, 0], [0, 10]), p));
});

test('convexMinus: disjoint gives the outline itself, a fully covered outline gives nothing, touching is not overlap', () => {
  assert.deepEqual(convexMinus(rect(0, 0, 10, 10), rect(20, 0, 30, 10)).map((p) => areaOf(p)), [100]);
  assert.deepEqual(convexMinus(rect(2, 2, 4, 4), rect(0, 0, 10, 10)), []);
  assert.equal(convexOverlap(rect(0, 0, 10, 10), rect(10, 0, 20, 10)), false);
  assert.equal(convexOverlap(rect(0, 0, 10, 10), rect(9, 9, 20, 20)), true);
});

test('convexMinus pieces cover a minus b exactly: no sampled point is in two pieces, and a point is in a-minus-b iff it is in one piece', () => {
  const a = tri([0, 0], [100, 0], [0, 100]);
  const b = rect(40, 10, 120, 30);
  const pieces = convexMinus(a, b);
  const inA = (x, y) => pointInConvex(a, [x, y]);
  const inB = (x, y) => pointInConvex(b, [x, y]);
  for (let x = 0.3; x <= 125; x += 3.7) {
    for (let y = 0.3; y <= 105; y += 3.7) {
      const n = pieces.filter((p) => pointInConvex(p, [x, y])).length;
      const want = inA(x, y) && !inB(x, y) ? 1 : 0;
      assert.equal(n, want, `point ${x},${y}`);
    }
  }
});

test('unionPieces: touching pieces at any angle are one loop, with no border between them', () => {
  const loops = unionPieces([
    [[0, 0], [10, 0], [10, 10], [0, 10]],
    [[10, 2], [16, 5], [10, 8]], // its edge lies along part of the square's side
  ]);
  assert.equal(loops.length, 1);
  assert.ok(Math.abs(areaOf(loops[0]) - 118) < 1e-6);
  assert.equal(loops[0].length, 7);
});

test('unionPieces: a cut octagon corner leaves no inner lines, and apart pieces stay apart', () => {
  const cut = convexMinus([[0, 0], [20, 0], [20, 20], [0, 20]], [[15, 25], [25, 15], [30, 30]]);
  assert.ok(cut.length >= 1);
  const loops = unionPieces([...cut, [[40, 0], [50, 0], [45, 10]]]);
  assert.equal(loops.length, 2);
});

test('unionPieces: a ring of pieces keeps its hole as a loop', () => {
  const ring = convexMinus([[0, 0], [30, 0], [30, 30], [0, 30]], [[10, 10], [20, 10], [15, 20]]);
  const loops = unionPieces(ring);
  assert.deepEqual(loops.map((l) => Math.round(areaOf(l))).sort((a, b) => a - b), [50, 900]);
});
