import { test } from 'node:test';
import assert from 'node:assert/strict';
import { zoneOutlines, zonesInBand } from './zonefootprint.js';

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
