import { test } from 'node:test';
import assert from 'node:assert/strict';
import { unionRects } from './zoneunion.js';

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
