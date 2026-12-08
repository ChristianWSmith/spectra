// Tests for the pure layer-assignment rule (lib/replay/layers.js): the
// half-open Z-band convention (adjacent sections share a boundary value
// and exactly one claims it) and the default-layer fallback for
// missing/invalid Z. The T/⊥ elevation rule is elevation.test.js.
// Run: node --test src/lib/layers.test.js   (from frontend/; the lib
// test glob src/lib/*.test.js picks it up too).
import test from 'node:test';
import assert from 'node:assert/strict';

import { layerIndexForZ } from './replay/layers.js';

// de_nuke's real bands (CS2.md "verticalsections" — verified 2026-06
// build): default (upper) [-495, 10000], lower [-10000, -495). The two
// bands SHARE the boundary value -495 — the case the convention pins.
const nukeLayers = [
  { id: 'default', zMin: -495, zMax: 10000 },
  { id: 'lower', zMin: -10000, zMax: -495 },
];

// --- layerIndexForZ --------------------------------------------------------

test('layerIndexForZ: band containment with the half-open [zMin, zMax) convention', () => {
  // Inside each band.
  assert.equal(layerIndexForZ(0, nukeLayers), 0); // upper floor
  assert.equal(layerIndexForZ(-600, nukeLayers), 1); // lower floor
  // THE shared boundary -495: claimed by the band whose zMin it is
  // (default), never by lower's exclusive zMax — adjacent ranges must
  // not both claim an entity.
  assert.equal(layerIndexForZ(-495, nukeLayers), 0);
  // One ulp below the boundary → lower.
  assert.equal(layerIndexForZ(-495.0001, nukeLayers), 1);
  // Band edges: zMin inclusive, zMax exclusive.
  assert.equal(layerIndexForZ(-10000, nukeLayers), 1); // lower's zMin — inclusive
  assert.equal(layerIndexForZ(10000, nukeLayers), 0); // default's zMax — exclusive → outside → fallback 0
});

test('layerIndexForZ: missing/invalid/out-of-band Z falls back to the default layer', () => {
  assert.equal(layerIndexForZ(null, nukeLayers), 0);
  assert.equal(layerIndexForZ(undefined, nukeLayers), 0);
  assert.equal(layerIndexForZ(NaN, nukeLayers), 0);
  assert.equal(layerIndexForZ(Infinity, nukeLayers), 0);
  assert.equal(layerIndexForZ(-10001, nukeLayers), 0); // below every band
  assert.equal(layerIndexForZ(10001, nukeLayers), 0); // above every band
  // No layers at all (single-layer pack) → the only layer.
  assert.equal(layerIndexForZ(-500, []), 0);
  assert.equal(layerIndexForZ(0, null), 0);
});

test('layerIndexForZ: a layer with missing/non-finite bounds never claims', () => {
  const layers = [{ id: 'a', zMin: null, zMax: null }, { id: 'b', zMin: 5, zMax: 10 }];
  // The unbounded layer claims nothing; the bounded one still works.
  assert.equal(layerIndexForZ(7, layers), 1);
  assert.equal(layerIndexForZ(1, layers), 0); // outside b → fallback
  // Inverted bounds (zMin > zMax) match nothing — no crash.
  const bad = [{ id: 'x', zMin: 10, zMax: 5 }];
  assert.equal(layerIndexForZ(7, bad), 0);
});
