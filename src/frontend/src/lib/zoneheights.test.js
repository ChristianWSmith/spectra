// zoneheights.test.js — the height primitives' math (zoneheights.js). Run:
// node --test src/lib/zoneheights.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  JUMP_UNITS,
  CROUCH_JUMP_UNITS,
  boundOffset,
  adjustBound,
  decomposeOffset,
  describeBound,
  describeOffset,
  rangeWords,
  zRange,
  boundsFromZ,
  validateRange,
  floorCandidates,
  floorLabels,
  seedFloor,
  nearestFloor,
  stepBase,
  stepZ,
  parseBound,
} from './zoneheights.js';

test('the step sizes are the ratified CS2 movement heights', () => {
  assert.equal(JUMP_UNITS, 56);
  assert.equal(CROUCH_JUMP_UNITS, 65);
});

test('a bound offset is the jump counts times their step', () => {
  assert.equal(boundOffset({ jumps: 0, crouches: 0 }), 0);
  assert.equal(boundOffset({ jumps: 1, crouches: 0 }), 56);
  assert.equal(boundOffset({ jumps: 0, crouches: 1 }), 65);
  assert.equal(boundOffset({ jumps: -1, crouches: 0 }), -56);
  assert.equal(boundOffset({ jumps: 0, crouches: -1 }), -65);
  assert.equal(boundOffset({ jumps: 1, crouches: 1 }), 121);
});

test('the four primitives step the bound by one jump or crouch jump, up or down', () => {
  const b0 = { jumps: 0, crouches: 0 };
  assert.deepEqual(adjustBound(b0, 'jump-up'), { jumps: 1, crouches: 0, exact: true });
  assert.deepEqual(adjustBound(b0, 'crouch-up'), { jumps: 0, crouches: 1, exact: true });
  assert.deepEqual(adjustBound(b0, 'jump-down'), { jumps: -1, crouches: 0, exact: true });
  assert.deepEqual(adjustBound(b0, 'crouch-down'), { jumps: 0, crouches: -1, exact: true });
  assert.throws(() => adjustBound(b0, 'teleport'), /unknown height primitive/);
});

test('an inexact stored height restarts from the floor when a primitive is pressed', () => {
  const stored = { exact: false, units: 22.5, jumps: 0, crouches: 0 };
  assert.deepEqual(adjustBound(stored, 'crouch-up'), { jumps: 0, crouches: 1, exact: true });
});

test('palace: floor + 2 crouch jumps is floor + 130', () => {
  const twoCrouch = { jumps: 0, crouches: 2 };
  assert.equal(boundOffset(twoCrouch), 130);
  assert.equal(describeBound(twoCrouch), 'floor +2 crouch jumps (+130 units)');
  assert.equal(zRange(-160, { jumps: 0, crouches: 0 }, twoCrouch).zMax, -30);
});

test('decomposeOffset finds the fewest steps and refuses non-combinations', () => {
  assert.deepEqual(decomposeOffset(130), { jumps: 0, crouches: 2 });
  assert.deepEqual(decomposeOffset(56), { jumps: 1, crouches: 0 });
  assert.deepEqual(decomposeOffset(0), { jumps: 0, crouches: 0 });
  assert.equal(decomposeOffset(22.5), null);
  assert.equal(decomposeOffset(Number.NaN), null);
});

test('describe wording: zero, mixed, negative, and unit fallback', () => {
  assert.equal(describeBound({ jumps: 0, crouches: 0 }), 'floor + 0');
  assert.equal(describeBound({ jumps: -1, crouches: 0 }), 'floor −1 jump (−56 units)');
  assert.equal(describeBound({ jumps: 1, crouches: 1 }), 'floor +1 crouch jump +1 jump (+121 units)');
  assert.equal(describeOffset(22.5), 'floor + 22.5 units');
});

test('rangeWords reads both bounds, and open sides', () => {
  assert.equal(
    rangeWords({ jumps: 0, crouches: 0 }, { jumps: 0, crouches: 2 }),
    'from floor + 0 to floor +2 crouch jumps (+130 units)',
  );
  assert.equal(rangeWords(null, null), 'No height limit');
  assert.equal(rangeWords(null, { jumps: 1, crouches: 0 }), 'from no lower limit to floor +1 jump (+56 units)');
});

test('zRange: absolute bounds from a floor, null stays unbounded', () => {
  assert.deepEqual(zRange(100, { jumps: 0, crouches: 0 }, { jumps: 1, crouches: 0 }), { zMin: 100, zMax: 156 });
  assert.deepEqual(zRange(100, null, { jumps: 0, crouches: 1 }), { zMin: null, zMax: 165 });
});

test('boundsFromZ round-trips a jump-combination zone and keeps others honest', () => {
  const b = boundsFromZ(-160, -160, -30);
  assert.deepEqual(b.bottom, { jumps: 0, crouches: 0, units: 0, exact: true });
  assert.deepEqual(b.top, { jumps: 0, crouches: 2, units: 130, exact: true });
  const odd = boundsFromZ(0, 22.5, null);
  assert.equal(odd.bottom.exact, false);
  assert.equal(odd.top, null);
  assert.equal(describeBound(odd.bottom), 'floor + 22.5 units');
  assert.equal(boundOffset(odd.bottom), 22.5);
});

test('validateRange refuses a top below the bottom only', () => {
  assert.equal(validateRange(0, 10), null);
  assert.equal(validateRange(null, -5), null);
  assert.equal(validateRange(10, 0), 'topBelowBottom');
});

function payload(columns) {
  return { cell: 16, offX: 8, offY: 8, columns };
}

test('floorCandidates: distinct heights of columns near the point, sorted', () => {
  // Column (0,0) centre (8,8); (1,0) centre (24,8); (50,50) is far away.
  const p = payload([
    [0, 0, [-160, -30]],
    [1, 0, [-160]],
    [50, 50, [400]],
  ]);
  const got = floorCandidates(p, { x: 10, y: 10 }, 128);
  assert.deepEqual(got.map((c) => c.z), [-160, -30]);
});

test('floorCandidates collapses heights closer than a crouch height into one floor', () => {
  const p = payload([[0, 0, [-160, -150, -30]]]);
  assert.deepEqual(floorCandidates(p, { x: 8, y: 8 }, 64).map((c) => c.z), [-160, -30]);
});

test('floorCandidates: unusable body or no point gives an empty list', () => {
  assert.deepEqual(floorCandidates(null, { x: 0, y: 0 }), []);
  assert.deepEqual(floorCandidates({ cell: 0, offX: 0, offY: 0, columns: [] }, { x: 0, y: 0 }), []);
  assert.deepEqual(floorCandidates(payload([[0, 0, [1]]]), null), []);
});

test('floorLabels numbers floors from the lowest; nearestFloor picks the floor at or below', () => {
  const labels = floorLabels([{ z: -160 }, { z: -30 }]);
  assert.equal(labels[0].label, 'Floor 1 (z≈-160)');
  assert.equal(labels[1].label, 'Floor 2 (z≈-30)');
  assert.equal(nearestFloor(labels, -20).z, -30);
  assert.equal(nearestFloor(labels, -200).z, -160);
  assert.equal(nearestFloor([], 0), null);
});

// --- Seeding a drawn zone: the floor its Bottom and Top start from -------------
test('seedFloor: a floor inside the layer band seeds, else the lowest overall', () => {
  const cands = [{ z: -850 }, { z: -780 }, { z: 425 }];
  // The band on screen holds a floor: it seeds, above the lower floors.
  assert.equal(seedFloor(cands, { zMin: 300, zMax: 500 }).z, 425);
  // Several floors inside the band: the lowest of them.
  assert.equal(seedFloor([{ z: 425 }, { z: 460 }], { zMin: 300, zMax: 500 }).z, 425);
  // A band that holds none of them: the lowest overall (the pre-band behaviour).
  assert.equal(seedFloor(cands, { zMin: -1000, zMax: -500 }).z, -850);
  // No band (a single-layer pack), and a band whose bounds are not finite: the lowest overall.
  assert.equal(seedFloor(cands, null).z, -850);
  assert.equal(seedFloor(cands, { zMin: null, zMax: null }).z, -850);
  // No candidates at all: nothing to seed from.
  assert.equal(seedFloor([], { zMin: 300, zMax: 500 }), null);
  assert.equal(seedFloor(null, null), null);
});

test('seedFloor: the band is half-open [zMin, zMax), the layer convention', () => {
  // The shared boundary belongs to the band whose zMin it is (replay/layers.js).
  assert.equal(seedFloor([{ z: -495 }, { z: -30 }], { zMin: -495, zMax: -30 }).z, -495);
  // A floor exactly at the band's zMax belongs to the next band, so it does not seed:
  // the lowest overall does.
  assert.equal(seedFloor([{ z: -1000 }, { z: -30 }], { zMin: -495, zMax: -30 }).z, -1000);
});

test('hullZRange: the height span of an exact hull (a box from z -416 to -309)', async () => {
  const { hullZRange } = await import('./zoneheights.js');
  // Outward planes of the box x,y in [0,10], z in [-416,-309]: n.p <= d.
  const box = [
    [1, 0, 0, 10],
    [-1, 0, 0, 0],
    [0, 1, 0, 10],
    [0, -1, 0, 0],
    [0, 0, 1, -309],
    [0, 0, -1, 416],
  ];
  assert.deepEqual(hullZRange(box), { zMin: -416, zMax: -309 });
  assert.equal(hullZRange(box.slice(0, 3)), null);
});

// --- Bound stepping (the Bottom and Top rows: a step is one jump or crouch jump from the base) ---
test('stepBase: the own bound, else the other bound, else the floor, else none', () => {
  assert.equal(stepBase(100, 300, 0), 100);
  assert.equal(stepBase(null, 300, 0), 300);
  assert.equal(stepBase(null, null, -160), -160);
  assert.equal(stepBase(null, null, null), null);
  assert.equal(stepBase(0, 300, 0), 0);
});

test('stepZ: a jump is 56 units and a crouch jump 65, signed by the step', () => {
  assert.equal(stepZ(100, 'jump-up'), 156);
  assert.equal(stepZ(100, 'jump-down'), 44);
  assert.equal(stepZ(100, 'crouch-up'), 165);
  assert.equal(stepZ(100, 'crouch-down'), 35);
  assert.equal(stepZ(null, 'jump-up'), null);
  assert.throws(() => stepZ(0, 'bogus'));
});

test('parseBound: empty is no limit, a number is itself, other text is refused', () => {
  assert.equal(parseBound(''), null);
  assert.equal(parseBound('   '), null);
  assert.equal(parseBound(' -160 '), -160);
  assert.equal(parseBound('12.5'), 12.5);
  assert.equal(parseBound('abc'), undefined);
  assert.equal(parseBound('Infinity'), undefined);
});
