// Pins the elevation-mark rule (elevation.js): level splitting, the
// 18-unit step floor, the 24-unit touch box, the nearest-column pick,
// layer separation, negative indices and fail-soft malformed input.
// Run: node --test src/lib/replay/elevation.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { buildElevation, elevationAt, LEVEL_GAP, STEP_HEIGHT, TOUCH_RADIUS } from './elevation.js';

// Two radar layers, the nuke shape: upper [-495, 10000), lower [-10000, -495).
const LAYERS = [
  { zMin: -495, zMax: 10000 },
  { zMin: -10000, zMax: -495 },
];

// payload(cols) — a 16-unit grid with no offset unless given.
function payload(columns, extra = {}) {
  return { cell: 16, offX: 0, offY: 0, columns, ...extra };
}

test('constants are the CS2 engine facts the rule is justified by', () => {
  assert.equal(LEVEL_GAP, 54); // crouched player height
  assert.equal(STEP_HEIGHT, 18); // step height
  assert.equal(TOUCH_RADIUS, 24); // (32 + 16) / 2
});

// --- levels ----------------------------------------------------------------

test('two levels: the top floor is above, the bottom floor is below', () => {
  const ix = buildElevation(payload([[0, 0, [0, 100]]]), null);
  assert.equal(elevationAt(ix, 0, 0, 100), 'above');
  assert.equal(elevationAt(ix, 0, 0, 0), 'below');
});

test('three levels: only the top and bottom mark, the middle marks nothing', () => {
  const ix = buildElevation(payload([[0, 0, [0, 100, 200]]]), null);
  assert.equal(elevationAt(ix, 0, 0, 0), 'below');
  assert.equal(elevationAt(ix, 0, 0, 100), null);
  assert.equal(elevationAt(ix, 0, 0, 200), 'above');
});

test('four levels: the middle two mark nothing, the ends still mark', () => {
  const ix = buildElevation(payload([[0, 0, [0, 100, 200, 300]]]), null);
  assert.equal(elevationAt(ix, 0, 0, 0), 'below');
  assert.equal(elevationAt(ix, 0, 0, 100), null);
  assert.equal(elevationAt(ix, 0, 0, 200), null);
  assert.equal(elevationAt(ix, 0, 0, 300), 'above');
});

test('one level makes no mark at all', () => {
  assert.equal(buildElevation(payload([[0, 0, [0]]]), null), null);
});

test('heights closer than the crouch height are one level (no mark)', () => {
  // A ramp: every neighbour 40 apart, all inside one 54-unit level.
  const ix = buildElevation(payload([[0, 0, [0, 40, 80, 120]]]), null);
  assert.equal(ix, null);
});

test('a gap of exactly the crouch height splits the levels', () => {
  const ix = buildElevation(payload([[0, 0, [0, LEVEL_GAP]]]), null);
  assert.equal(elevationAt(ix, 0, 0, LEVEL_GAP), 'above');
  assert.equal(elevationAt(ix, 0, 0, 0), 'below');
});

test('layer split: floors on different radar layers never make a mark', () => {
  // -600 is in the lower layer, -100 in the upper: one level each.
  const ix = buildElevation(payload([[0, 0, [-600, -100]]]), LAYERS);
  assert.equal(ix, null);
  // A stacked pair inside the upper layer still marks there only.
  const ix2 = buildElevation(payload([[0, 0, [-600, -100, 0]]]), LAYERS);
  assert.equal(elevationAt(ix2, 0, 0, 0), 'above');
  assert.equal(elevationAt(ix2, 0, 0, -600), null); // lower layer: one level
});

// --- floor choice (step height) --------------------------------------------

test('mid-jump: someone just above the top floor is still on it', () => {
  const ix = buildElevation(payload([[0, 0, [0, 100]]]), null);
  assert.equal(elevationAt(ix, 0, 0, 110), 'above');
});

test('step: the floor is the highest one at or below z + 18', () => {
  const ix = buildElevation(payload([[0, 0, [0, 100]]]), null);
  assert.equal(elevationAt(ix, 0, 0, 81), 'below'); // 100 > 81 + 18: floor 0
  assert.equal(elevationAt(ix, 0, 0, 82), 'above'); // 100 <= 82 + 18: floor 100
});

test('a candidate with no floor at or below z + 18 is skipped', () => {
  // Floors at 100 and 200; an entity at z = 0 is under both.
  const ix = buildElevation(payload([[0, 0, [100, 200]]]), null);
  assert.equal(elevationAt(ix, 0, 0, 0), null);
});

// --- columns and the touch box ----------------------------------------------

test('touch box is strict: centres exactly 24 apart do not touch', () => {
  const ix = buildElevation(payload([[0, 0, [0, 100]]]), null);
  assert.equal(elevationAt(ix, 23.9, 0, 100), 'above');
  assert.equal(elevationAt(ix, 24, 0, 100), null);
  assert.equal(elevationAt(ix, 0, -24, 100), null);
  assert.equal(elevationAt(ix, 0, 23.9, 100), 'above');
});

test('nearest column by centre distance decides', () => {
  // A: floors 0/100. B (16 east): floors 50/150.
  // At z = 100: A's floor is 100 (top → above); B's is 50 (bottom → below).
  const ix = buildElevation(
    payload([
      [0, 0, [0, 100]],
      [1, 0, [50, 150]],
    ]),
    null,
  );
  assert.equal(elevationAt(ix, 2, 0, 100), 'above'); // 2 from A, 14 from B
  assert.equal(elevationAt(ix, 14, 0, 100), 'below'); // 14 from A, 2 from B
});

test('a nearer middle level wins over a farther top level (null)', () => {
  // Near column: three levels, z = 100 is the middle. Far column: top at 100.
  const ix = buildElevation(
    payload([
      [0, 0, [0, 100, 200]],
      [1, 0, [0, 100]],
    ]),
    null,
  );
  assert.equal(elevationAt(ix, 2, 0, 100), null);
});

test('a column whose layer has one level does not vote', () => {
  // Column B has one level only in the upper layer; A decides alone.
  const ix = buildElevation(
    payload([
      [0, 0, [0, 100]],
      [1, 0, [100]],
    ]),
    null,
  );
  assert.equal(elevationAt(ix, 14, 0, 100), 'above');
});

test('offsets: centres are gx * cell + offX, gy * cell + offY', () => {
  const ix = buildElevation(payload([[2, 3, [0, 100]]], { offX: 8, offY: -4 }), null);
  // centre (40, 44)
  assert.equal(elevationAt(ix, 40, 44, 100), 'above');
  assert.equal(elevationAt(ix, 16, 44, 100), null);
});

test('negative indices: grid cells west and south of the origin', () => {
  const ix = buildElevation(payload([[-3, -2, [0, 100]]], { offX: 8, offY: 8 }), null);
  // centre (-40, -24)
  assert.equal(elevationAt(ix, -40, -24, 100), 'above');
  assert.equal(elevationAt(ix, -40, -24, 0), 'below');
  assert.equal(elevationAt(ix, 40, 24, 100), null);
});

test('negative and positive keys never collide', () => {
  // (0, -1) and (-1, 0) and (0, 1) are three distinct columns.
  const ix = buildElevation(
    payload([
      [0, -1, [0, 100]],
      [-1, 0, [0, 100]],
      [0, 1, [0, 100]],
    ]),
    null,
  );
  assert.equal(elevationAt(ix, 0, -16, 100), 'above');
  assert.equal(elevationAt(ix, -16, 0, 100), 'above');
  assert.equal(elevationAt(ix, 0, 16, 100), 'above');
});

// --- fail-soft inputs ------------------------------------------------------

test('non-finite or null x, y or z gives null', () => {
  const ix = buildElevation(payload([[0, 0, [0, 100]]]), null);
  assert.equal(elevationAt(ix, 0, 0, null), null);
  assert.equal(elevationAt(ix, 0, 0, undefined), null);
  assert.equal(elevationAt(ix, 0, 0, NaN), null);
  assert.equal(elevationAt(ix, null, 0, 100), null);
  assert.equal(elevationAt(ix, 0, Infinity, 100), null);
});

test('no index (no data, 404) gives null everywhere', () => {
  assert.equal(elevationAt(null, 0, 0, 100), null);
  assert.equal(elevationAt(undefined, 0, 0, 100), null);
});

test('missing or empty data builds no index', () => {
  assert.equal(buildElevation(null, null), null);
  assert.equal(buildElevation(undefined, null), null);
  assert.equal(buildElevation('nope', null), null);
  assert.equal(buildElevation({}, null), null);
  assert.equal(buildElevation(payload([]), null), null);
});

test('malformed data builds no index (whole payload fails)', () => {
  const good = [0, 0, [0, 100]];
  assert.equal(buildElevation({ cell: 0, offX: 0, offY: 0, columns: [good] }, null), null);
  assert.equal(buildElevation({ cell: 16, offX: NaN, offY: 0, columns: [good] }, null), null);
  assert.equal(buildElevation(payload([[0, 0]]), null), null); // short column
  assert.equal(buildElevation(payload([[0.5, 0, [0, 100]]]), null), null); // fractional
  assert.equal(buildElevation(payload([[40000, 0, [0, 100]]]), null), null); // out of range
  assert.equal(buildElevation(payload([[0, 0, 'x']]), null), null); // heights not an array
  assert.equal(buildElevation(payload([[0, 0, [0, 'x', 100]]]), null), null); // bad height
  assert.equal(buildElevation(payload([good, 'junk']), null), null);
  assert.equal(buildElevation(payload([good, [0, 0, [0, NaN]]]), null), null);
});

test('heights in any order are sorted before the split', () => {
  const ix = buildElevation(payload([[0, 0, [200, 0, 100]]]), null);
  assert.equal(elevationAt(ix, 0, 0, 200), 'above');
  assert.equal(elevationAt(ix, 0, 0, 100), null);
  assert.equal(elevationAt(ix, 0, 0, 0), 'below');
});
