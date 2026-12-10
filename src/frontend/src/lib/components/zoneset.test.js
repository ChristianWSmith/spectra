import { test } from 'node:test';
import assert from 'node:assert/strict';
import { placesOfZoneSet, withActiveZones } from './zoneset.js';
import { zoneOutlines, zonesInBand, zoneAt } from './zonefootprint.js';

const square = [[0, 0], [10, 0], [10, 10], [0, 10]];

test('placesOfZoneSet maps a polygon zone to a footprint with a vertex-mean centroid and no planes', () => {
  const [p] = placesOfZoneSet({ zones: [{ name: 'user_a', label: 'Alpha', polygon: square }] });
  assert.equal(p.name, 'user_a');
  assert.equal(p.label, 'Alpha');
  assert.deepEqual(p.footprint, square);
  assert.deepEqual(p.planes, []);
  assert.deepEqual(p.centroid, [5, 5]);
  assert.equal('zMin' in p, false);
});

test('placesOfZoneSet carries the planes and centroid of an extracted zone and its label fallback', () => {
  const planes = [[1, 0, 0, 10], [-1, 0, 0, 0], [0, 1, 0, 10], [0, -1, 0, 0], [0, 0, 1, 50], [0, 0, -1, 0]];
  const [p] = placesOfZoneSet({ zones: [{ name: 'TSpawn', label: '', polygon: square, planes, centroid: [5, 5, 25] }] });
  assert.equal(p.label, 'TSpawn');
  assert.deepEqual(p.planes, planes);
  assert.deepEqual(p.centroid, [5, 5, 25]);
});

test('placesOfZoneSet carries height bounds only when they are numbers', () => {
  const [p, q] = placesOfZoneSet({ zones: [{ name: 'a', polygon: square, zMin: 0, zMax: 50 }, { name: 'b', polygon: square, zMin: null }] });
  assert.equal(p.zMin, 0);
  assert.equal(p.zMax, 50);
  assert.equal('zMin' in q, false);
});

test('placesOfZoneSet of no set, or a set without zones, is empty', () => {
  assert.deepEqual(placesOfZoneSet(null), []);
  assert.deepEqual(placesOfZoneSet({}), []);
  assert.deepEqual(placesOfZoneSet({ zones: [] }), []);
});

test('withActiveZones replaces the places outright, keeping the other meta fields', () => {
  const pack = { places: [{ name: 'Extracted', label: 'Extracted', footprint: square, centroid: [0, 0, 0] }], layers: [{ name: 'l' }] };
  const meta = withActiveZones(pack, { zones: [{ name: 'user', label: 'User', polygon: square }] });
  assert.deepEqual(meta.places.map((p) => p.label), ['User']);
  assert.deepEqual(meta.layers, [{ name: 'l' }]);
  assert.equal(pack.places[0].label, 'Extracted', 'the pack is not mutated');
});

test('withActiveZones with no set gives a map with no zones, never the pack places', () => {
  const pack = { places: [{ name: 'Extracted', label: 'Extracted', footprint: square, centroid: [0, 0, 0] }] };
  const meta = withActiveZones(pack, null);
  assert.deepEqual(meta.places, []);
  assert.deepEqual(zoneOutlines(meta), { status: 'missing', zones: [] });
  assert.equal(zoneAt(meta, 5, 5, 0), null);
});

test('an empty set is a map with no zones', () => {
  assert.deepEqual(zoneOutlines(withActiveZones(null, { zones: [] })), { status: 'missing', zones: [] });
});

test('zoneOutlines draws a polygon zone of the active set (footprint, label, centre)', () => {
  const meta = withActiveZones(null, { zones: [{ name: 'user', label: 'Room', polygon: square, zMin: 0, zMax: 50 }] });
  const out = zoneOutlines(meta);
  assert.equal(out.status, 'ok');
  assert.deepEqual(out.zones.map((z) => [z.label, z.cx, z.cy, z.cz]), [['Room', 5, 5, null]]);
});

test('zoneAt applies a planeless zone height bounds when z is known', () => {
  const meta = withActiveZones(null, {
    zones: [
      { name: 'low', label: 'low', polygon: square, zMin: 0, zMax: 50 },
      { name: 'high', label: 'high', polygon: square, zMin: 60, zMax: 100 },
    ],
  });
  assert.equal(zoneAt(meta, 5, 5, 20), 'low');
  assert.equal(zoneAt(meta, 5, 5, 80), 'high');
  assert.equal(zoneAt(meta, 5, 5, undefined), 'low', 'no z: the footprint alone, first zone wins the tie');
});

test('zonesInBand keeps a planeless bounded zone whose height range overlaps the floor band', () => {
  const zones = [
    { label: 'ground', cz: null, volume: false, zMin: 0, zMax: 50 },
    { label: 'upper', cz: null, volume: false, zMin: 300, zMax: 400 },
    { label: 'spanning', cz: null, volume: false, zMin: 0, zMax: 500 },
    { label: 'unbounded', cz: null, volume: false, zMin: null, zMax: null },
  ];
  assert.deepEqual(zonesInBand(zones, 0, 100).map((z) => z.label), ['ground', 'spanning', 'unbounded']);
  assert.deepEqual(zonesInBand(zones, 250, 450).map((z) => z.label), ['upper', 'spanning', 'unbounded']);
});

test('zonesInBand bands an extracted zone (with planes) by its centroid Z, as before', () => {
  const zones = [{ label: 'hull', cz: 300, volume: true, zMin: 0, zMax: 50, poly: square }];
  assert.deepEqual(zonesInBand(zones, 0, 100).map((z) => z.label), []);
  assert.deepEqual(zonesInBand(zones, 250, 350).map((z) => z.label), ['hull']);
});
