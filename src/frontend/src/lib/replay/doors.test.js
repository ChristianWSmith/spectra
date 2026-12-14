// Pins the pure door math the replay renderer draws from
// (lib/replay/doors.js): document parsing, the occluder's identity
// match, the yaw step function and the hull rotation.
// Run from src/frontend: node --test src/lib/replay/doors.test.js
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  DOOR_ORIGIN_TOLERANCE,
  parseDoorSpans,
  withDoorSpans,
  composeDoorDraws,
  doorDamagedAt,
  doorDestroyedAt,
  doorLeafPoints,
  doorLeafSegment,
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

// --- doorLeafSegment --------------------------------------------------------

// near — |a - b| ≤ 1e-9 per coordinate (the segment's ends, order-free).
const near = (a, b) => Math.abs(a[0] - b[0]) < 1e-9 && Math.abs(a[1] - b[1]) < 1e-9;

test('doorLeafSegment: a closed leaf is its midline along the long axis', () => {
  // 64 × 10 leaf hinged at the origin: the long axis is x, the midline y = 5.
  const hull = [[0, 0], [64, 0], [64, 10], [0, 10]];
  assert.deepEqual(doorLeafSegment(hull), [[0, 5], [64, 5]]);
});

test('doorLeafSegment: the midline is the same at any yaw (rigid, never an AABB)', () => {
  const hull = [[0, 0], [64, 0], [64, 10], [0, 10]];
  for (const deg of [0, 17, 45, 90, 135, -30, 180, 270]) {
    const posed = doorLeafPoints({ o: [0, 0, 0], p: hull }, deg);
    const [a, b] = doorLeafSegment(posed);
    // Length is the leaf's long side, the midpoint is the rotated centre
    // of the rectangle (32, 5) — exact for any rotation.
    assert.ok(Math.abs(Math.hypot(b[0] - a[0], b[1] - a[1]) - 64) < 1e-9, `len @${deg}`);
    const mid = [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2];
    const want = doorLeafPoints({ o: [0, 0, 0], p: [[32, 5]] }, deg)[0];
    assert.ok(near(mid, want), `mid @${deg}: ${mid} vs ${want}`);
    // Direction is the rotated long axis, up to sign.
    const r = (deg * Math.PI) / 180;
    const ux = Math.cos(r);
    const uy = Math.sin(r);
    const dx = (b[0] - a[0]) / 64;
    const dy = (b[1] - a[1]) / 64;
    assert.ok(Math.abs(Math.abs(dx * ux + dy * uy) - 1) < 1e-9, `axis @${deg}`);
  }
});

test('doorLeafSegment: ends are ordered by x then y, so they never swap as the leaf turns', () => {
  const posed = doorLeafPoints({ o: [100, 200, 0], p: [[0, 0], [64, 0], [64, 10], [0, 10]] }, 90);
  const [a, b] = doorLeafSegment(posed);
  assert.ok(a[0] < b[0] || (a[0] === b[0] && a[1] <= b[1]), `${a} ${b}`);
  // Swung 90°: a vertical midline at x = 95 from y 200 to y 264.
  assert.ok(near(a, [95, 200]) && near(b, [95, 264]), `${a} ${b}`);
});

test('doorLeafSegment: a rotated rectangle has its long axis, not the box diagonal', () => {
  // A 40 × 4 leaf at 30°: the midline must be parallel to the leaf's
  // long side, which an axis-aligned box of the rotated leaf would not give.
  const posed = doorLeafPoints({ o: [0, 0, 0], p: [[0, 0], [40, 0], [40, 4], [0, 4]] }, 30);
  const [a, b] = doorLeafSegment(posed);
  const len = Math.hypot(b[0] - a[0], b[1] - a[1]);
  assert.ok(Math.abs(len - 40) < 1e-9, `len ${len}`);
  const ux = Math.cos(Math.PI / 6);
  const uy = Math.sin(Math.PI / 6);
  assert.ok(Math.abs(Math.abs(((b[0] - a[0]) * ux + (b[1] - a[1]) * uy) / len) - 1) < 1e-9);
});

test('doorLeafSegment: a triangle hull works (3+ points, any shape)', () => {
  // Right triangle, long side along x.
  const [a, b] = doorLeafSegment([[0, 0], [10, 0], [0, 2]]);
  // The long side (x, length 10) spans the segment; both ends stay inside
  // the triangle's box.
  assert.ok(b[0] - a[0] > 9, `${a} ${b}`);
  for (const [x, y] of [a, b]) assert.ok(x > -0.5 && x < 10.5 && y > -0.5 && y < 2.5, `${x},${y}`);
});

test('doorLeafSegment: a square (no long axis) is deterministic', () => {
  const sq = [[0, 0], [10, 0], [10, 10], [0, 10]];
  assert.deepEqual(doorLeafSegment(sq), doorLeafSegment(sq));
  const [a, b] = doorLeafSegment(sq);
  assert.ok(near(a, [0, 5]) && near(b, [10, 5]), `${a} ${b}`);
});

// --- destroyed spans ----------------------------------------------------------

test('doorDestroyedAt: destroyed over [s, e) and a pure function of tick (scrubbing backwards)', () => {
  const gone = [{ s: 100, e: 200 }];
  // Scrub forwards, then backwards: the answer depends on the tick alone.
  const ticks = [150, 50, 199, 200, 100, 99, 250, 150];
  const want = [true, false, true, false, true, false, false, true];
  ticks.forEach((t, i) => assert.equal(doorDestroyedAt(gone, t), want[i], `tick ${t}`));
  assert.equal(doorDestroyedAt([], 150), false);
  assert.equal(doorDestroyedAt(null, 150), false);
  assert.equal(doorDestroyedAt(gone, Number.NaN), false);
});

// --- damaged spans ------------------------------------------------------------

test('doorDamagedAt: a span [s, e) is damaged and the answer is a pure function of tick', () => {
  const damaged = [{ s: 61959, e: 63893 }];
  const ticks = [63000, 61958, 61959, 63892, 63893, 62125, 61959];
  const want = [true, false, true, true, false, true, true];
  ticks.forEach((t, i) => assert.equal(doorDamagedAt(damaged, t), want[i], `tick ${t}`));
  assert.equal(doorDamagedAt([], 62000), false);
  assert.equal(doorDamagedAt(undefined, 62000), false);
});

// --- analysis door state (the analysis `doors` block) -----------------------

test('parseDoorSpans: rows keep their identity and spans; junk rows and spans are dropped', () => {
  const spans = parseDoorSpans([
    ['prop_door_rotating', 1, 2, 3, [[30, 40], [50, 50], ['x', 60], [70, 80]], [[15, 18]]],
    ['prop_door_rotating', 7, 8, 9, 'nope', null],
    ['prop_door_rotating', 1, 2],
    ['', 0, 0, 0, [], []],
  ]);
  assert.equal(spans.length, 2);
  assert.deepEqual(spans[0].gone, [{ s: 30, e: 40 }, { s: 70, e: 80 }]);
  assert.deepEqual(spans[0].damaged, [{ s: 15, e: 18 }]);
  assert.deepEqual(spans[1].gone, []);
  assert.deepEqual(spans[1].damaged, []);
  assert.deepEqual(parseDoorSpans(null), []);
});

test('withDoorSpans: spans join the pose track of their door by identity', () => {
  const runs = parseDoorRuns({
    doors: [{ c: 'prop_door_rotating', o: [0.5, 0, 0], r: [[10, 20, 0, 0]] }],
  });
  const merged = withDoorSpans(runs, parseDoorSpans([
    ['prop_door_rotating', 0, 0, 0, [[100, 200]], [[300, 310]]],
  ]));
  const geom = parseDoorGeom({
    doors: [{ c: 'prop_door_rotating', o: [0, 0, 0], y: 0, p: [[0, 0], [10, 0], [10, 2]] }],
  });
  const [door] = composeDoorDraws(geom, merged);
  assert.deepEqual(door.gone, [{ s: 100, e: 200 }]);
  assert.deepEqual(door.damaged, [{ s: 300, e: 310 }]);
  assert.equal(door.runs.length, 1, 'the pose runs still come from the timeline');
});

test('withDoorSpans: a span row with no pose track still draws its door state', () => {
  const merged = withDoorSpans(null, parseDoorSpans([['prop_door_rotating', 9, 9, 9, [[5, 6]], []]]));
  assert.equal(merged.length, 1);
  assert.deepEqual(merged[0].runs, []);
  assert.deepEqual(merged[0].gone, [{ s: 5, e: 6 }]);
});

test('withDoorSpans: nothing in, nothing out (pending: no door state)', () => {
  assert.equal(withDoorSpans(null, []), null);
  assert.equal(withDoorSpans(null, parseDoorSpans([])), null);
});
