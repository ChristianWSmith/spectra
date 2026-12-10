// zoneedit.test.js — outline and zone-list edits (zoneedit.js). Run:
// node --test src/lib/zoneedit.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  MIN_POINTS,
  hitVertex,
  addVertex,
  moveVertex,
  removeVertex,
  canClose,
  vertexMean,
  areaOf,
  zoneProblem,
  withLabel,
  nextZoneName,
  zoneOriginWord,
} from './zoneedit.js';

const SQUARE = [
  [0, 0],
  [10, 0],
  [10, 10],
  [0, 10],
];

test('hitVertex finds the nearest vertex within tolerance, else -1', () => {
  assert.equal(hitVertex(SQUARE, { x: 9, y: 1 }, 2), 1);
  assert.equal(hitVertex(SQUARE, { x: 5, y: 5 }, 2), -1);
});

test('addVertex appends; moveVertex replaces one point; both leave the input alone', () => {
  const added = addVertex(SQUARE, { x: 20, y: 20 });
  assert.equal(added.length, 5);
  assert.equal(SQUARE.length, 4);
  assert.deepEqual(moveVertex(SQUARE, 2, { x: 11, y: 12 })[2], [11, 12]);
  assert.deepEqual(moveVertex(SQUARE, 9, { x: 1, y: 1 }), SQUARE);
});

test('removeVertex never drops below MIN_POINTS', () => {
  assert.equal(MIN_POINTS, 3);
  assert.equal(removeVertex(SQUARE, 0).length, 3);
  const tri = removeVertex(SQUARE, 0);
  assert.equal(removeVertex(tri, 0), tri);
  assert.equal(canClose([[0, 0], [1, 0]]), false);
  assert.equal(canClose(tri), true);
});

test('vertexMean and areaOf', () => {
  assert.deepEqual(vertexMean(SQUARE), { x: 5, y: 5 });
  assert.equal(vertexMean([]), null);
  assert.equal(areaOf(SQUARE), 100);
  assert.equal(areaOf([[0, 0], [5, 5], [10, 10]]), 0);
});

test('zoneProblem: name, duplicate, points, area in that order', () => {
  assert.equal(zoneProblem({ name: ' ', polygon: SQUARE }), 'nameRequired');
  assert.equal(zoneProblem({ name: 'A', polygon: SQUARE }, ['A']), 'nameTaken');
  assert.equal(zoneProblem({ name: 'A', polygon: [[0, 0], [1, 1]] }), 'tooFewPoints');
  assert.equal(zoneProblem({ name: 'A', polygon: [[0, 0], [5, 5], [10, 10]] }), 'noArea');
  assert.equal(zoneProblem({ name: 'A', polygon: SQUARE }, ['B']), null);
});

test('withLabel defaults the label to the trimmed name', () => {
  assert.deepEqual(withLabel({ name: ' Palace ', label: '', polygon: SQUARE }), {
    name: 'Palace',
    label: 'Palace',
    polygon: SQUARE,
  });
  assert.equal(withLabel({ name: 'A', label: 'Alpha' }).label, 'Alpha');
});

test('nextZoneName picks the first unused "Zone n"', () => {
  assert.equal(nextZoneName([]), 'Zone 1');
  assert.equal(nextZoneName(['Zone 1', 'Zone 3']), 'Zone 2');
});

test('zoneOriginWord: all, none, or the canonical subset', () => {
  assert.equal(zoneOriginWord({ extracted: true, user: true, plugin: true }), '');
  assert.equal(zoneOriginWord({ extracted: false, user: false, plugin: false }), 'none');
  assert.equal(zoneOriginWord({ extracted: true, user: false, plugin: true }), 'extracted,plugin');
  assert.equal(zoneOriginWord({ extracted: false, user: true, plugin: false }), 'user');
});

// filterZoneSets: the set list shows the sets whose origin is checked, whose map is not hidden and
// that match the search; nothing is excluded by default.
test('filterZoneSets: defaults show every set; origin, map and search narrow it', async () => {
  const { filterZoneSets } = await import('./zoneedit.js');
  const sets = [
    { id: 1, name: 'Mirage (extracted)', map: 'de_mirage', origin: 'extracted' },
    { id: 2, name: 'Tight lanes', map: 'de_mirage', origin: 'user' },
    { id: 3, name: 'Dust plugin', map: 'de_dust2', origin: 'plugin' },
  ];
  const all = { extracted: true, user: true, plugin: true };
  assert.deepEqual(filterZoneSets(sets, { origins: all }).map((s) => s.id), [1, 2, 3]);
  assert.deepEqual(filterZoneSets(sets, { origins: { ...all, plugin: false } }).map((s) => s.id), [1, 2]);
  assert.deepEqual(filterZoneSets(sets, { origins: all, hiddenMaps: ['de_mirage'] }).map((s) => s.id), [3]);
  assert.deepEqual(filterZoneSets(sets, { origins: all, query: '  DUST ' }).map((s) => s.id), [3]);
  assert.deepEqual(filterZoneSets(sets, { origins: all, query: 'de_mirage' }).map((s) => s.id), [1, 2]);
  assert.deepEqual(filterZoneSets(sets, { origins: {} }), []);
});
