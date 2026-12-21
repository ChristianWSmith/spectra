import { test } from 'node:test';
import assert from 'node:assert/strict';
import { zoneOutlines, zonesInBand, polyArea, finalizeZones, finalZoneShapes } from './zonefootprint.js';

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

test('zonesInBand is half-open [zMin, zMax): the low bound is in, the high bound is out', () => {
  const at = (cz) => ({ label: String(cz), cz, poly: square });
  // A centroid exactly on the band's low bound belongs to the band; exactly on the high bound it does not.
  assert.deepEqual(zonesInBand([at(100), at(500)], 100, 500).map((z) => z.label), ['100']);
  assert.deepEqual(zonesInBand([at(499.9), at(500)], 100, 500).map((z) => z.label), ['499.9']);
});

test('zonesInBand: a planeless zone overlaps a band only when the half-open intervals meet', () => {
  const flat = (zMin, zMax) => ({ label: `${zMin}-${zMax}`, cz: null, zMin, zMax, volume: false, poly: square });
  // [0,100) touches the band [100,500) only at 100, which is not shared: no overlap.
  assert.deepEqual(zonesInBand([flat(0, 100)], 100, 500).map((z) => z.label), []);
  // [400,600) overlaps the band [100,500).
  assert.deepEqual(zonesInBand([flat(400, 600)], 100, 500).map((z) => z.label), ['400-600']);
  // [500,600) starts at the band's exclusive high bound: no overlap.
  assert.deepEqual(zonesInBand([flat(500, 600)], 100, 500).map((z) => z.label), []);
  // A zero-height zone at 300 sits in [100,500); one at 500 does not.
  assert.deepEqual(zonesInBand([flat(300, 300)], 100, 500).map((z) => z.label), ['300-300']);
  assert.deepEqual(zonesInBand([flat(500, 500)], 100, 500).map((z) => z.label), []);
});

test('zoneOutlines carries the place name apart from the label', () => {
  const out = zoneOutlines({ places: [{ name: 'T Start', label: 'T Spawn', planes: [[1, 0, 0, 1]], footprint: square, centroid: [5, 5, 0] }] });
  assert.equal(out.zones[0].name, 'T Start');
  assert.equal(out.zones[0].label, 'T Spawn');
});

test('polyArea is the absolute area of an outline', () => {
  assert.equal(polyArea(square), 100);
  assert.equal(polyArea([[0, 0], [0, 10], [10, 10], [10, 0]]), 100);
  assert.equal(polyArea([[0, 0], [4, 0], [0, 3]]), 6);
});

const rect = (x0, y0, x1, y1) => [[x0, y0], [x1, y0], [x1, y1], [x0, y1]];

test('finalizeZones draws each zone as its own outline, in order', () => {
  const groups = finalizeZones([zone('Solo', rect(0, 0, 10, 10)), zone('Other', rect(20, 0, 30, 10))]);
  assert.deepEqual(groups.map((g) => g.name), ['Solo', 'Other']);
  assert.deepEqual(groups.map((g) => g.loops.length), [1, 1]);
  assert.equal(groups[0].loops[0].length, 4);
});

test('finalizeZones: two zones of one name on a floor (not merged by extraction) keep two outlines and one label', () => {
  const a = { ...zone('Mid', rect(0, 0, 10, 10)), label: 'Mid' };
  const b = { ...zone('Mid', rect(50, 0, 60, 10)), label: 'Mid' };
  const groups = finalizeZones([a, b]);
  assert.equal(groups.length, 2);
  assert.deepEqual(groups.map((g) => g.loops.length), [1, 1]);
  assert.equal(groups[0].anchors.length + groups[1].anchors.length, 1);
  assert.equal(groups[0].anchors.length, 1, 'the first of the two (equal area, first in order) carries the label');
});

test('finalizeZones: the label goes to the largest zone of a name', () => {
  const groups = finalizeZones([zone('Mid', rect(0, 0, 4, 4)), zone('Mid', rect(50, 0, 60, 10))]);
  assert.equal(groups[0].anchors.length, 0);
  assert.equal(groups[1].anchors.length, 1);
});

test('finalizeZones keys labels on the label: two zones with one label on a floor get one label', () => {
  const groups = finalizeZones([
    { name: 'A', label: 'Shared', cz: null, poly: rect(0, 0, 10, 10), cx: 5, cy: 5 },
    { name: 'B', label: 'Shared', cz: null, poly: rect(50, 0, 60, 10), cx: 55, cy: 5 },
  ]);
  assert.deepEqual(groups.map((g) => g.anchors.length), [1, 0]);
});

test('finalizeZones: zones that share a name but not a label are each labelled', () => {
  const groups = finalizeZones([
    { name: 'Same', label: 'One', cz: null, poly: rect(0, 0, 10, 10), cx: 5, cy: 5 },
    { name: 'Same', label: 'Two', cz: null, poly: rect(50, 0, 60, 10), cx: 55, cy: 5 },
  ]);
  assert.deepEqual(groups.map((g) => g.anchors.length), [1, 1]);
});

test('finalizeZones: a zone without a name is labelled on its own', () => {
  const groups = finalizeZones([
    { name: '', label: 'x', cz: null, poly: rect(0, 0, 10, 10), cx: 5, cy: 5 },
    { name: '', label: 'x', cz: null, poly: rect(50, 0, 60, 10), cx: 55, cy: 5 },
  ]);
  assert.equal(groups.length, 2);
});

test('a zone takes its label from the zone, and its anchor is its centroid', () => {
  const groups = finalizeZones([{ name: 'Mid', label: 'Mid Label', cz: 0, poly: rect(10, 10, 20, 20), cx: 15, cy: 15 }]);
  assert.equal(groups[0].label, 'Mid Label');
  assert.deepEqual(groups[0].anchors, [[15, 15]]);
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

test('finalizeZones: a zone that is one area gets one label anchor, inside it', () => {
  const groups = finalizeZones([zone('Row', rect(0, 0, 100, 10))]);
  assert.equal(groups[0].anchors.length, 1);
  assert.equal(onZone(groups[0], groups[0].anchors[0]), true);
});

test('finalizeZones: a zone split into separate areas gets one anchor in each area', () => {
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

test('finalZoneShapes: a repeat lookup with equal meta content is served from the cache, and changed content is not', () => {
  const meta = (x1) => ({
    places: [
      { name: 'A', label: 'A', planes: [[1, 0, 0, 1]], footprint: rect(0, 0, 10, 10), centroid: [5, 5, 0] },
      { name: 'B', label: 'B', planes: [[1, 0, 0, 1]], footprint: rect(5, 5, x1, 15), centroid: [8, 8, 0] },
    ],
  });
  const first = finalZoneShapes('/maps/cachetest', meta(15), null, null);
  const again = finalZoneShapes('/maps/cachetest', JSON.parse(JSON.stringify(meta(15))), null, null);
  assert.equal(again, first);
  const changed = finalZoneShapes('/maps/cachetest', meta(12), null, null);
  assert.notEqual(changed, first);
  assert.equal(finalZoneShapes('/maps/cachetest', null, null, null).length, 0);
});

test('zone shapes carry their place index — the zone_key a stored figure is dimmed by', () => {
  // zoneOutlines skips a place with no drawable geometry, so a shape's position
  // in the shapes array is NOT its position in meta.places: the index rides
  // along, or a zone's figure could land on the wrong zone (and a label match
  // would break on the duplicate names zone sets carry freely).
  const meta = {
    places: [
      { name: 'Skip', label: 'Skip', footprint: [[0, 0], ['x', 1], [2, 2]], centroid: [0, 0, 0] },
      { name: 'A', label: 'A', footprint: rect(0, 0, 10, 10), centroid: [5, 5, 0] },
      { name: 'B', label: 'B', footprint: rect(20, 0, 30, 10), centroid: [25, 5, 0] },
    ],
  };
  const shapes = finalZoneShapes('test:place-key', meta, null, null);
  assert.deepEqual(shapes.map((s) => [s.key, s.name]), [[1, 'A'], [2, 'B']]);
});

// The zone hit test reads a zone's loops (region plus holes), so a hole is outside.
test('inLoops: the region is in, a hole cut out of it is out (even-odd over loops)', async () => {
  const { inLoops, zoneAt, loopsBounds } = await import('./zonefootprint.js');
  const outer = [[0, 0], [100, 0], [100, 100], [0, 100]];
  const hole = [[40, 40], [60, 40], [60, 60], [40, 60]];
  const loops = [outer, hole];
  assert.equal(inLoops([10, 10], loops), true);
  assert.equal(inLoops([50, 50], loops), false, 'inside the hole');
  assert.equal(inLoops([150, 10], loops), false, 'outside the zone');
  assert.deepEqual(loopsBounds(loops), { minX: 0, minY: 0, maxX: 100, maxY: 100 });
  assert.equal(loopsBounds([]), null);
});

test('zoneAt: the drawn zone a point falls in, or null off every zone', async () => {
  const { zoneAt } = await import('./zonefootprint.js');
  const a = { key: 0, label: 'A', loops: [[[0, 0], [10, 0], [10, 10], [0, 10]]] };
  const b = { key: 1, label: 'B', loops: [[[20, 0], [30, 0], [30, 10], [20, 10]]] };
  assert.equal(zoneAt([a, b], [5, 5]), a);
  assert.equal(zoneAt([a, b], [25, 5]), b);
  assert.equal(zoneAt([a, b], [15, 5]), null);
  assert.equal(zoneAt([], [5, 5]), null);
});
