// Pins the pure door math the replay renderer draws from
// (lib/replay/doors.js): document parsing, the occluder's identity
// match, the yaw step function and the hull rotation.
// Run from src/frontend: node --test src/lib/replay/doors.test.js
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  DOOR_ORIGIN_TOLERANCE,
  composeDoorDraws,
  doorLeafPoints,
  doorYawAt,
  parseDoorGeom,
  parseDoorRuns,
  wrapYaw,
} from './doors.js';

// --- parseDoorGeom ----------------------------------------------------------

test('parseDoorGeom: a valid door keeps class, closed pose and hull; junk is dropped', () => {
  const doors = parseDoorGeom({
    doors: [
      { c: 'prop_door_rotating', o: [100, 200, -495], y: 37.5, p: [[0, 0], [2, 0], [0, 1]] },
      { c: 'prop_door_rotating', o: [1, 2, 3], y: 0, p: [[0, 0], [1, 0]] }, // hull < 3
      { c: 'prop_door_rotating', o: [1, 2, 3], y: 0, p: [[0, 0], [1, 0], 'x'] }, // bad point
      { c: 'prop_door_rotating', o: [1, 2], y: 0, p: [[0, 0], [1, 0], [0, 1]] }, // origin not 3d
      { o: [1, 2, 3], y: 0, p: [[0, 0], [1, 0], [0, 1]] }, // no class
      { c: 'func_door', o: [1, 2, 3], y: Number.NaN, p: [[0, 0], [1, 0], [0, 1]] }, // bad yaw
      null,
    ],
  });
  assert.equal(doors.length, 1, 'only the drawable door survives');
  assert.deepEqual(doors[0], {
    c: 'prop_door_rotating',
    o: [100, 200, -495],
    y: 37.5,
    p: [
      [0, 0],
      [2, 0],
      [0, 1],
    ],
  });
});

test('parseDoorGeom: an absent or empty document is null (no doors to draw)', () => {
  assert.equal(parseDoorGeom(null), null);
  assert.equal(parseDoorGeom(undefined), null);
  assert.equal(parseDoorGeom({}), null);
  assert.equal(parseDoorGeom({ doors: [] }), null);
  assert.equal(parseDoorGeom({ doors: [{ c: 'x', o: [0, 0, 0], y: 0, p: [[0, 0]] }] }), null);
});

// --- parseDoorRuns ----------------------------------------------------------

test('parseDoorRuns: runs keep their fields, sort by start, and drop nonsense', () => {
  const tracks = parseDoorRuns({
    doors: [
      {
        c: 'prop_door_rotating',
        o: [10, 20, 0],
        r: [
          [500, 512, 1, -45.25],
          [100, 140, 0, 90],
          [70, 60, 0, 0], // end < start → dropped
          [1, 2, 0], // wrong arity → dropped
          'x',
        ],
      },
      { c: 'prop_door_rotating', o: [10, 20, 0], r: [] }, // no runs → dropped
      { c: 'prop_door_rotating', r: [[1, 2, 0, 0]] }, // no origin → dropped
    ],
  });
  assert.equal(tracks.length, 1);
  assert.deepEqual(tracks[0].runs, [
    { s: 100, e: 140, st: 0, y: 90 },
    { s: 500, e: 512, st: 1, y: -45.25 },
  ]);
  assert.equal(parseDoorRuns({ doors: [{ c: 'x', o: [0, 0, 0], r: [[0, 0, 0, 0]] }] }).length, 1);
  assert.equal(parseDoorRuns(null), null);
  assert.equal(parseDoorRuns({ doors: [] }), null);
});

// --- composeDoorDraws (the occluder's matchTracks) --------------------------

test('composeDoorDraws: matches by class + origin within the 1 u tolerance, deltas wrap', () => {
  const geom = [
    { c: 'prop_door_rotating', o: [100, 200, -495], y: 180, p: [[0, 0], [2, 0], [0, 1]] },
    { c: 'func_door', o: [0, 0, 0], y: 0, p: [[0, 0], [1, 0], [0, 1]] },
  ];
  const runs = [
    // Same class, origin 0.5 u off (inside tolerance): two runs
    // delivered out of order — merged AND sorted.
    { c: 'prop_door_rotating', o: [100.5, 200, -495], runs: [
      { s: 500, e: 512, st: 1, y: -90 },
      { s: 100, e: 140, st: 0, y: 179 },
    ] },
    // Same class, but 2 u away (outside tolerance): ignored.
    { c: 'prop_door_rotating', o: [102, 200, -495], runs: [{ s: 1, e: 2, st: 0, y: 0 }] },
    // Right origin, wrong class: ignored.
    { c: 'func_door', o: [100, 200, -495], runs: [{ s: 1, e: 2, st: 0, y: 0 }] },
    // Matches door 2 (class + origin exact).
    { c: 'func_door', o: [0, 0, 0], runs: [{ s: 7, e: 9, st: 2, y: 90 }] },
  ];
  const list = composeDoorDraws(geom, runs);
  assert.equal(list.length, 2);
  const d0 = list[0];
  assert.deepEqual(d0.runs, [
    // delta = wrap(observed − closed): wrap(179 − 180) = −1
    { s: 100, e: 140, dy: wrapYaw(179 - 180) },
    // wrap(−90 − 180) = wrap(−270) = 90
    { s: 500, e: 512, dy: wrapYaw(-90 - 180) },
  ]);
  assert.deepEqual(list[1].runs, [{ s: 7, e: 9, dy: 90 }]);
  assert.equal(DOOR_ORIGIN_TOLERANCE, 1);
});

test('composeDoorDraws: no timeline (null) → every door at its closed pose', () => {
  const geom = [{ c: 'prop_door_rotating', o: [0, 0, 0], y: 45, p: [[0, 0], [1, 0], [0, 1]] }];
  const list = composeDoorDraws(geom, null);
  assert.deepEqual(list[0].runs, []);
  assert.equal(doorYawAt(list[0].runs, 1234), 0, 'an unmatched tick reads the closed pose');
  assert.deepEqual(composeDoorDraws(null, null), [], 'no geometry → nothing to draw');
  assert.deepEqual(composeDoorDraws([], []), []);
});

// --- doorYawAt (encounter poseAt — the step function) -----------------------

test('doorYawAt: a covered tick reads its run; every gap reads 0 (closed pose)', () => {
  const runs = [
    { s: 100, e: 140, dy: 90 },
    { s: 200, e: 260, dy: -45.5 },
  ];
  assert.equal(doorYawAt(runs, 99), 0, 'before the first run');
  assert.equal(doorYawAt(runs, 100), 90, 'the run boundary (inclusive start)');
  assert.equal(doorYawAt(runs, 140), 90, 'inclusive end');
  assert.equal(doorYawAt(runs, 141), 0, 'the PVS gap between runs → closed pose');
  assert.equal(doorYawAt(runs, 199), 0, 'still the gap');
  assert.equal(doorYawAt(runs, 260), -45.5, 'second run');
  assert.equal(doorYawAt(runs, 261), 0, 'after the last run');
  assert.equal(doorYawAt(runs, Number.NaN), 0, 'an unusable tick is never covered');
  assert.equal(doorYawAt([], 5), 0);
  assert.equal(doorYawAt(null, 5), 0);
});

// --- wrapYaw / doorLeafPoints ------------------------------------------------

test('wrapYaw: differences wrap into (-180, 180]', () => {
  assert.equal(wrapYaw(0), 0);
  assert.equal(wrapYaw(180), 180);
  assert.equal(wrapYaw(-180), 180); // the two ends of one rotation
  assert.equal(wrapYaw(360), 0);
  assert.equal(wrapYaw(-190), 170);
  assert.equal(wrapYaw(270), -90);
});

test('doorLeafPoints: spins the closed-pose hull about the hinge, Source yaw signs', () => {
  const door = { o: [100, 200, 0], p: [[0, 0], [2, 0], [2, 1]] };
  // Closed (delta 0): pure translation by the hinge.
  assert.deepEqual(doorLeafPoints(door, 0), [
    [100, 200],
    [102, 200],
    [102, 201],
  ]);
  // +90° (positive yaw turns +X toward +Y): (2,0) → (0,2) about the hinge.
  const open = doorLeafPoints(door, 90);
  assert.ok(Math.abs(open[1][0] - 100) < 1e-9 && Math.abs(open[1][1] - 202) < 1e-9, `${open[1]}`);
  // −90°: the OTHER way — the same door swings both directions
  // (encounter/doors.go: pose is truth, never a state→pose rule).
  const other = doorLeafPoints(door, -90);
  assert.ok(Math.abs(other[1][0] - 100) < 1e-9 && Math.abs(other[1][1] - 198) < 1e-9, `${other[1]}`);
  // The hinge vertex itself never moves.
  assert.deepEqual(open[0], [100, 200]);
});
