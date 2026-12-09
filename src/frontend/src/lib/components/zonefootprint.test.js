import { test } from 'node:test';
import assert from 'node:assert/strict';
import { zoneOutlines, zonesInBand, groupZones, polyArea, finalizeZones, finalZoneGroups, zoneAt, ZONE_PROBE_UP } from './zonefootprint.js';
import { unionRects } from './zoneunion.js';

const square = [[0, 0], [10, 0], [10, 10], [0, 10]];

test('zoneOutlines draws zones that carry a footprint, labelled and centred', () => {
  const out = zoneOutlines({
    places: [
      { name: 'LongDoors', label: 'Long Doors', planes: [[1, 0, 0, 1]], footprint: square, centroid: [5, 5, 40] },
      { name: 'Pit', label: '', planes: [[1, 0, 0, 1]], centroid: [1, 1, 0] },
    ],
  });
  assert.equal(out.status, 'ok');
  assert.equal(out.zones.length, 1);
  assert.equal(out.zones[0].label, 'Long Doors');
  assert.deepEqual([out.zones[0].cx, out.zones[0].cy, out.zones[0].cz], [5, 5, 40]);
  assert.deepEqual(out.zones[0].poly, square);
});

test('zoneOutlines reports a pack with volumes but no footprints as needing re-extraction', () => {
  const out = zoneOutlines({ places: [{ name: 'A', label: 'A', planes: [[1, 0, 0, 1]], centroid: [0, 0, 0] }] });
  assert.equal(out.status, 'reextract');
  assert.deepEqual(out.zones, []);
});

test('zoneOutlines reports a pack with no zone geometry as missing, never inventing zones', () => {
  assert.deepEqual(zoneOutlines({ places: [{ name: 'A', label: 'A', origin: [1, 2, 3] }] }), { status: 'missing', zones: [] });
  assert.deepEqual(zoneOutlines({ transform: {} }), { status: 'missing', zones: [] });
  assert.deepEqual(zoneOutlines(null), { status: 'missing', zones: [] });
});

test('zoneOutlines skips malformed footprints and centroids', () => {
  const out = zoneOutlines({
    places: [
      { name: 'Bad', label: 'Bad', footprint: [[0, 0], ['x', 1], [2, 2]], centroid: [0, 0, 0] },
      { name: 'Short', label: 'Short', footprint: [[0, 0], [1, 1]], centroid: [0, 0, 0] },
      { name: 'NoC', label: 'NoC', footprint: square, centroid: ['a', 0, 0] },
    ],
  });
  assert.equal(out.zones.length, 0);
  // No place carries planes, so there is no volume to re-extract either.
  assert.equal(out.status, 'missing');
});

test('zonesInBand keeps zones on the floor band and zones without a Z', () => {
  const zones = [
    { label: 'upper', cz: 300, poly: square },
    { label: 'lower', cz: -200, poly: square },
    { label: 'noz', cz: null, poly: square },
  ];
  assert.deepEqual(zonesInBand(zones, 100, 500).map((z) => z.label), ['upper', 'noz']);
  assert.equal(zonesInBand(zones, null, null).length, 3);
});

test('zoneOutlines carries the place name apart from the label', () => {
  const out = zoneOutlines({ places: [{ name: 'T Start', label: 'T Spawn', planes: [[1, 0, 0, 1]], footprint: square, centroid: [5, 5, 0] }] });
  assert.equal(out.zones[0].name, 'T Start');
  assert.equal(out.zones[0].label, 'T Spawn');
});

test('groupZones merges same-name pieces that touch, across floors, in first-seen order', () => {
  const zones = [
    { name: 'T Start', label: 'T Start', cz: 0, poly: square, cx: 5, cy: 5 },
    { name: 'Pit', label: 'Pit', cz: 0, poly: [[30, 30], [40, 30], [40, 40], [30, 40]], cx: 35, cy: 35 },
    { name: 'T Start', label: 'T Start 2', cz: 300, poly: [[10, 0], [20, 0], [20, 10], [10, 10]], cx: 15, cy: 5 },
  ];
  const groups = groupZones(zones);
  assert.equal(groups.length, 2);
  assert.deepEqual(groups[0].pieces.map((z) => z.label), ['T Start', 'T Start 2']);
  assert.deepEqual(groups[1].pieces.map((z) => z.label), ['Pit']);
});

test('groupZones keeps same-name pieces apart when another name lies between them', () => {
  const zones = [
    { name: 'Mid', label: 'Mid', cz: 0, poly: square, cx: 5, cy: 5 },
    { name: 'Mid', label: 'Mid', cz: 0, poly: [[50, 0], [60, 0], [60, 10], [50, 10]], cx: 55, cy: 5 },
    { name: 'Pit', label: 'Pit', cz: 0, poly: [[20, 0], [40, 0], [40, 10], [20, 10]], cx: 30, cy: 5 },
  ];
  assert.equal(groupZones(zones).length, 3);
});

test('groupZones merges same-name pieces across a gap with no other name between', () => {
  const zones = [
    { name: 'Upper', label: 'Upper', cz: 0, poly: square, cx: 5, cy: 5 },
    { name: 'Upper', label: 'Upper', cz: 0, poly: [[14, 0], [24, 0], [24, 10], [14, 10]], cx: 19, cy: 5 },
  ];
  const groups = groupZones(zones);
  assert.equal(groups.length, 1);
  assert.equal(groups[0].pieces.length, 2);
});

test('groupZones keeps the same gap apart when a piece of another name sits in it', () => {
  const zones = [
    { name: 'Upper', label: 'Upper', cz: 0, poly: square, cx: 5, cy: 5 },
    { name: 'Upper', label: 'Upper', cz: 0, poly: [[14, 0], [24, 0], [24, 10], [14, 10]], cx: 19, cy: 5 },
    { name: 'Ramp', label: 'Ramp', cz: 0, poly: [[11, 2], [13, 2], [13, 8], [11, 8]], cx: 12, cy: 5 },
  ];
  const groups = groupZones(zones);
  assert.equal(groups.length, 3);
  assert.deepEqual(groups.map((g) => g.label), ['Upper', 'Upper', 'Ramp']);
});

test('groupZones still merges same-name pieces that overlap, whatever lies beside them', () => {
  const zones = [
    { name: 'Mid', label: 'Mid', cz: 0, poly: square, cx: 5, cy: 5 },
    { name: 'Mid', label: 'Mid', cz: 0, poly: [[5, 5], [15, 5], [15, 15], [5, 15]], cx: 10, cy: 10 },
    { name: 'Pit', label: 'Pit', cz: 0, poly: [[30, 0], [40, 0], [40, 10], [30, 10]], cx: 35, cy: 5 },
  ];
  const groups = groupZones(zones);
  assert.equal(groups.length, 2);
  assert.deepEqual(groups[0].pieces.map((z) => z.label), ['Mid', 'Mid']);
});

test('groupZones gap test: a piece of another name that only touches the gap does not block', () => {
  // The gap box spans x 10..14, y 0..10; Ramp sits at x 14..16, beside it.
  const zones = [
    { name: 'Upper', label: 'Upper', cz: 0, poly: square, cx: 5, cy: 5 },
    { name: 'Upper', label: 'Upper', cz: 0, poly: [[14, 0], [24, 0], [24, 10], [14, 10]], cx: 19, cy: 5 },
    { name: 'Ramp', label: 'Ramp', cz: 0, poly: [[14, 0], [16, 0], [16, 10], [14, 10]], cx: 15, cy: 5 },
  ];
  assert.equal(groupZones(zones).length, 2);
});

test('groupZones merges separated same-name pieces that are apart on both axes when nothing lies between', () => {
  // Diagonal pieces: the gap box is the rectangle between their nearest corners (x 10..20, y 10..20).
  const zones = [
    { name: 'Diag', label: 'Diag', cz: 0, poly: square, cx: 5, cy: 5 },
    { name: 'Diag', label: 'Diag', cz: 0, poly: [[20, 20], [30, 20], [30, 30], [20, 30]], cx: 25, cy: 25 },
  ];
  assert.equal(groupZones(zones).length, 1);
});

test('groupZones keys on the name, not the label', () => {
  const zones = [
    { name: 'A', label: 'Shared', cz: null, poly: square, cx: 0, cy: 0 },
    { name: 'B', label: 'Shared', cz: null, poly: square, cx: 0, cy: 0 },
  ];
  assert.equal(groupZones(zones).length, 2);
});

test('groupZones keeps a zone without a name as a group of its own', () => {
  const zones = [
    { name: '', label: 'x', cz: null, poly: square, cx: 0, cy: 0 },
    { name: '', label: 'x', cz: null, poly: square, cx: 0, cy: 0 },
  ];
  assert.equal(groupZones(zones).length, 2);
});

test('a group is tinted and labelled by its first in-band piece', () => {
  const zones = [
    { name: 'T Start', label: 'T Start', cz: 0, poly: square, cx: 5, cy: 5 },
    { name: 'T Start', label: 'T Start (upper)', cz: 300, poly: square, cx: 6, cy: 6 },
  ];
  const [g] = groupZones(zones);
  assert.equal(g.label, 'T Start');
});

test('a group is anchored at the centroid of its largest piece by area', () => {
  const small = [[20, 10], [22, 10], [22, 12], [20, 12]];
  const big = [[10, 10], [20, 10], [20, 20], [10, 20]];
  const zones = [
    { name: 'Mid', label: 'Mid', cz: 0, poly: small, cx: 21, cy: 11 },
    { name: 'Mid', label: 'Mid', cz: 0, poly: big, cx: 15, cy: 15 },
  ];
  const [g] = groupZones(zones);
  assert.deepEqual([g.cx, g.cy], [15, 15]);
});

test('polyArea is the absolute area of an outline', () => {
  assert.equal(polyArea(square), 100);
  assert.equal(polyArea([[0, 0], [0, 10], [10, 10], [10, 0]]), 100);
  assert.equal(polyArea([[0, 0], [4, 0], [0, 3]]), 6);
});

const rect = (x0, y0, x1, y1) => [[x0, y0], [x1, y0], [x1, y1], [x0, y1]];

test('groupZones stretches the smaller of a gap-bridged pair until it touches the bigger, drawn as one loop', () => {
  // Small piece first in the list; the gap is x 100..110, the small piece spans y 40..50.
  const zones = [
    { name: 'Long', label: 'Long', cz: 0, poly: rect(110, 40, 120, 50), cx: 115, cy: 45 },
    { name: 'Long', label: 'Long', cz: 0, poly: rect(0, 0, 100, 100), cx: 50, cy: 50 },
  ];
  const [g] = groupZones(zones);
  assert.equal(g.pieces.length, 2);
  assert.deepEqual(g.outlines[0], rect(100, 40, 120, 50));
  const loops = unionRects(g.outlines);
  assert.equal(loops.length, 1, 'the stretched group is one outline');
  assert.equal(polyArea(loops[0]), 100 * 100 + 20 * 10);
});

test('groupZones leaves the bigger piece of a gap-bridged pair unchanged', () => {
  const zones = [
    { name: 'Long', label: 'Long', cz: 0, poly: rect(0, 0, 100, 100), cx: 50, cy: 50 },
    { name: 'Long', label: 'Long', cz: 0, poly: rect(110, 40, 120, 50), cx: 115, cy: 45 },
  ];
  const [g] = groupZones(zones);
  assert.deepEqual(g.outlines[0], zones[0].poly);
  assert.deepEqual(g.outlines[1], rect(100, 40, 120, 50));
  assert.deepEqual(g.cx, 50);
  assert.deepEqual(g.cy, 50);
});

test('groupZones stretches a gap-bridged piece when another name already overlaps it', () => {
  // The gap box (x 100..110) is free. The stretch strip (x 100..120) covers Ramp at x 112..115, but
  // Ramp already lies over the small Long piece, so the stretch adds no new collision there.
  const zones = [
    { name: 'Long', label: 'Long', cz: 0, poly: rect(0, 0, 100, 100), cx: 50, cy: 50 },
    { name: 'Long', label: 'Long', cz: 0, poly: rect(110, 40, 120, 50), cx: 115, cy: 45 },
    { name: 'Ramp', label: 'Ramp', cz: 0, poly: rect(112, 42, 115, 48), cx: 113, cy: 45 },
  ];
  const groups = groupZones(zones);
  const long = groups.find((g) => g.label === 'Long');
  assert.deepEqual(long.outlines, [zones[0].poly, rect(100, 40, 120, 50)]);
  assert.equal(groups.length, 2);
});

test('groupZones does not join a gap-bridged pair when the gap brings new ground under another name', () => {
  // Ramp reaches into the stretch's new ground (x 100..110) as well as over the small piece: the
  // part in the new ground is a new collision, so the pair stays apart.
  const zones = [
    { name: 'Long', label: 'Long', cz: 0, poly: rect(0, 0, 100, 100), cx: 50, cy: 50 },
    { name: 'Long', label: 'Long', cz: 0, poly: rect(110, 40, 120, 50), cx: 115, cy: 45 },
    { name: 'Ramp', label: 'Ramp', cz: 0, poly: rect(104, 42, 115, 48), cx: 110, cy: 45 },
  ];
  const groups = groupZones(zones);
  assert.equal(groups.length, 3, 'the two Long pieces stay apart');
  assert.deepEqual(groups[0].outlines, [zones[0].poly]);
  assert.deepEqual(groups[1].outlines, [zones[1].poly]);
});

test('groupZones keeps a stretch apart when its new ground reaches another name, though the gap is free', () => {
  // Diagonal pieces: the gap box (x 100..110, y 100..110) is free of Ramp, but the stretch also
  // adds x 110..120, y 100..110, where Ramp at x 112..116 sits: a new collision, so no stretch.
  const zones = [
    { name: 'Long', label: 'Long', cz: 0, poly: rect(0, 0, 100, 100), cx: 50, cy: 50 },
    { name: 'Long', label: 'Long', cz: 0, poly: rect(110, 110, 120, 120), cx: 115, cy: 115 },
    { name: 'Ramp', label: 'Ramp', cz: 0, poly: rect(112, 102, 116, 106), cx: 114, cy: 104 },
  ];
  const [long] = groupZones(zones).filter((g) => g.label === 'Long');
  assert.deepEqual(long.outlines, [zones[0].poly, zones[1].poly]);
});

test('groupZones keeps a sliver of another name that touches the new ground from blocking a join', () => {
  // Ramp reaches 0.1 units into the gap (x 100..110), over 6 units tall: 0.6 square units, no collision.
  const zones = [
    { name: 'Long', label: 'Long', cz: 0, poly: rect(0, 0, 100, 100), cx: 50, cy: 50 },
    { name: 'Long', label: 'Long', cz: 0, poly: rect(110, 40, 120, 50), cx: 115, cy: 45 },
    { name: 'Ramp', label: 'Ramp', cz: 0, poly: rect(109.9, 42, 115, 48), cx: 112, cy: 45 },
  ];
  const [long] = groupZones(zones).filter((g) => g.label === 'Long');
  assert.deepEqual(long.outlines[1], rect(100, 40, 120, 50));
});

test('groupZones leaves a single piece unchanged', () => {
  const zones = [{ name: 'Solo', label: 'Solo', cz: 0, poly: rect(0, 0, 10, 10), cx: 5, cy: 5 }];
  const [g] = groupZones(zones);
  assert.deepEqual(g.outlines, [zones[0].poly]);
});

// Even-odd membership of a point in a loop set, the way the canvas fills it.
function inLoops(loops, [x, y]) {
  let hits = 0;
  for (const loop of loops) {
    for (let i = 0, j = loop.length - 1; i < loop.length; j = i++) {
      const [xi, yi] = loop[i];
      const [xj, yj] = loop[j];
      if (yi > y !== yj > y && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) hits++;
    }
  }
  return hits % 2 === 1;
}

const zone = (name, poly) => ({ name, label: name, cz: 0, poly, cx: poly[0][0], cy: poly[0][1] });

// Counts, over a grid, the zones that contain each point: the rule is at most one.
function maxOverlapCount(groups, x0, x1, y0, y1, step) {
  let max = 0;
  for (let x = x0 + 0.37; x <= x1; x += step) {
    for (let y = y0 + 0.37; y <= y1; y += step) {
      const n = groups.filter((g) => inLoops(g.loops, [x, y])).length;
      if (n > max) max = n;
    }
  }
  return max;
}

test('finalizeZones: a partly overlapping larger zone is cut by the smaller one, so no point is in both', () => {
  const groups = finalizeZones([zone('Big', rect(0, 0, 100, 100)), zone('Small', rect(80, 0, 120, 10))]);
  const big = groups.find((g) => g.name === 'Big');
  const small = groups.find((g) => g.name === 'Small');
  assert.equal(inLoops(big.loops, [90, 5]), false);
  assert.equal(inLoops(big.loops, [50, 5]), true);
  assert.equal(inLoops(small.loops, [90, 5]), true);
  assert.equal(maxOverlapCount(groups, -10, 130, -10, 110, 2.7), 1);
});

test('finalizeZones: a fully contained zone is a hole in the outer zone (one path, inner subpath)', () => {
  const groups = finalizeZones([zone('Outer', rect(0, 0, 100, 100)), zone('Inner', rect(40, 40, 60, 60))]);
  const outer = groups.find((g) => g.name === 'Outer');
  const inner = groups.find((g) => g.name === 'Inner');
  assert.equal(inLoops(outer.loops, [50, 50]), false);
  assert.equal(inLoops(outer.loops, [10, 10]), true);
  assert.equal(inLoops(inner.loops, [50, 50]), true);
  assert.equal(maxOverlapCount(groups, -10, 110, -10, 110, 2.7), 1);
});

test('finalizeZones: a non-rectangular zone cut by a smaller one keeps each point in one zone', () => {
  const groups = finalizeZones([
    zone('Tri', [[0, 0], [100, 0], [0, 100]]),
    zone('Slab', rect(40, 40, 120, 50)),
  ]);
  assert.equal(maxOverlapCount(groups, -10, 130, -10, 110, 2.7), 1);
  const tri = groups.find((g) => g.name === 'Tri');
  assert.equal(inLoops(tri.loops, [45, 45]), false);
  assert.equal(inLoops(tri.loops, [20, 20]), true);
});

test('finalizeZones: a zone nested inside a hole is not drawn twice (only the innermost fills)', () => {
  const groups = finalizeZones([
    zone('A', rect(0, 0, 100, 100)),
    zone('B', rect(20, 20, 80, 80)),
    zone('C', rect(40, 40, 60, 60)),
  ]);
  assert.equal(maxOverlapCount(groups, -10, 110, -10, 110, 2.7), 1);
  assert.equal(inLoops(groups.find((g) => g.name === 'C').loops, [50, 50]), true);
  assert.equal(inLoops(groups.find((g) => g.name === 'B').loops, [30, 30]), true);
});

// A label anchor lies on the group's zone: inside its loops (even-odd).
const onZone = (group, pt) => inLoops(group.loops, pt);

test('finalizeZones: pieces that touch are one area, so the name is drawn once', () => {
  const groups = finalizeZones([
    zone('Row', rect(0, 0, 50, 10)),
    zone('Row', rect(50, 0, 100, 10)),
    zone('Row', rect(50, 10, 60, 40)),
  ]);
  assert.equal(groups.length, 1);
  assert.equal(groups[0].anchors.length, 1);
  assert.equal(onZone(groups[0], groups[0].anchors[0]), true);
});

test('finalizeZones: a group split into separate areas gets one anchor in each area', () => {
  // A wide zone cut through its middle by a smaller zone: two areas, west (x 0..40) and east (x 60..200).
  const groups = finalizeZones([
    zone('Long', rect(0, 0, 200, 10)),
    zone('Cut', rect(40, -20, 60, 30)),
  ]);
  const long = groups.find((g) => g.name === 'Long');
  assert.equal(long.anchors.length, 2);
  const xs = long.anchors.map(([x]) => x).sort((a, b) => a - b);
  assert.ok(xs[0] > 0 && xs[0] < 40, `west anchor ${xs[0]}`);
  assert.ok(xs[1] > 60 && xs[1] < 200, `east anchor ${xs[1]}`);
  for (const a of long.anchors) assert.equal(onZone(long, a), true);
});

test('finalizeZones: an anchor is never inside a hole (a contained zone)', () => {
  const groups = finalizeZones([zone('Outer', rect(0, 0, 100, 100)), zone('Inner', rect(10, 10, 90, 90))]);
  const outer = groups.find((g) => g.name === 'Outer');
  assert.equal(outer.anchors.length, 1);
  const [ax, ay] = outer.anchors[0];
  assert.equal(ax >= 10 && ax <= 90 && ay >= 10 && ay <= 90, false, `anchor ${ax},${ay} inside the hole`);
  assert.equal(onZone(outer, outer.anchors[0]), true);
});

test('finalizeZones: a sliver under 2% of the group area gets no label when the group has another', () => {
  // A 1000 x 10 zone whose west end (x 0..12 under the blocker) is split off as a 0.16% sliver.
  const groups = finalizeZones([
    zone('Strip', rect(0, 0, 1000, 10)),
    zone('Blocker', rect(4, -5, 12, 15)),
  ]);
  const strip = groups.find((g) => g.name === 'Strip');
  assert.equal(strip.anchors.length, 1);
  assert.ok(strip.anchors[0][0] > 12, `label kept on the big area, anchor ${strip.anchors[0][0]}`);
});

test('finalizeZones: a single small zone keeps its label', () => {
  const groups = finalizeZones([zone('Tiny', rect(0, 0, 4, 4))]);
  assert.equal(groups[0].anchors.length, 1);
});

test('finalizeZones: zones that do not overlap are drawn as they are', () => {
  const groups = finalizeZones([zone('A', rect(0, 0, 10, 10)), zone('B', rect(20, 0, 30, 10))]);
  assert.deepEqual(groups.map((g) => g.loops.length), [1, 1]);
  assert.equal(groups[0].loops[0].length, 4);
});

test('finalZoneGroups: a repeat lookup with equal meta content is served from the cache, and changed content is not', () => {
  const meta = (x1) => ({
    places: [
      { name: 'A', label: 'A', planes: [[1, 0, 0, 1]], footprint: rect(0, 0, 10, 10), centroid: [5, 5, 0] },
      { name: 'B', label: 'B', planes: [[1, 0, 0, 1]], footprint: rect(5, 5, x1, 15), centroid: [8, 8, 0] },
    ],
  });
  const first = finalZoneGroups('/maps/cachetest', meta(15), null, null);
  const again = finalZoneGroups('/maps/cachetest', JSON.parse(JSON.stringify(meta(15))), null, null);
  assert.equal(again, first);
  const changed = finalZoneGroups('/maps/cachetest', meta(12), null, null);
  assert.notEqual(changed, first);
  assert.equal(finalZoneGroups('/maps/cachetest', null, null, null).length, 0);
});

// zoneAt: an axis-aligned box [0,w]x[0,w]x[z0,z1] as a place (planes n·p <= d, footprint its XY square).
function boxPlace(name, w, z0, z1, cx = w / 2) {
  return {
    name,
    label: name,
    centroid: [cx, w / 2, (z0 + z1) / 2],
    footprint: [[0, 0], [w, 0], [w, w], [0, w]],
    planes: [[1, 0, 0, w], [-1, 0, 0, 0], [0, 1, 0, w], [0, -1, 0, 0], [0, 0, 1, z1], [0, 0, -1, -z0]],
  };
}

test('zoneAt tests the hull a little above the point and returns the smallest zone containing it', () => {
  const meta = { places: [boxPlace('Big', 100, 0, 100), boxPlace('Small', 20, 0, 50)] };
  assert.equal(zoneAt(meta, 10, 10, 0), 'Small');
  assert.equal(zoneAt(meta, 50, 50, 0), 'Big');
});

test('zoneAt lifts the point by ZONE_PROBE_UP: a point on the floor of a box is inside it', () => {
  const meta = { places: [boxPlace('Floor', 10, 0, 40)] };
  assert.equal(zoneAt(meta, 5, 5, -ZONE_PROBE_UP + 1), 'Floor');
  assert.equal(zoneAt(meta, 5, 5, -ZONE_PROBE_UP - 1), 'Floor'); // outside the box: nearest centroid answers
});

test('zoneAt returns the zone with the nearest centroid when no zone contains the point', () => {
  const meta = { places: [boxPlace('West', 10, 0, 10, 0), boxPlace('East', 10, 0, 10, 500)] };
  assert.equal(zoneAt(meta, 300, 5, 0), 'East');
});

test('zoneAt with no z tests the footprint in 2D', () => {
  const meta = { places: [boxPlace('Wide', 100, 0, 10), boxPlace('Tight', 10, 0, 10)] };
  assert.equal(zoneAt(meta, 5, 5, undefined), 'Tight');
  assert.equal(zoneAt(meta, 50, 50, null), 'Wide');
});

test('zoneAt is null with no named zones, no point, or no meta', () => {
  assert.equal(zoneAt({ places: [] }, 1, 1, 1), null);
  assert.equal(zoneAt(null, 1, 1, 1), null);
  assert.equal(zoneAt({ places: [boxPlace('A', 10, 0, 10)] }, NaN, 1, 1), null);
});
