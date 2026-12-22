// Unit tests for the viewport-relative attenuation math (spatialgain.js).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  SPATIAL_CONSTANTS,
  attenuationAt,
  rhoFor,
  normalizeSpatialMode,
  isDiegeticBucket,
  DIEGETIC_BUCKETS,
  FLAT_BUCKETS,
  BOMB_SONG_BUCKET,
  UNITY,
} from './spatialgain.js';

const near = (a, b, eps = 1e-9) => assert.ok(Math.abs(a - b) <= eps, `${a} != ${b}`);

test('rho is zero for any point inside the viewport, including edges and centre', () => {
  assert.equal(rhoFor({ x: 0, y: 0 }, 1600, 900), 0);
  assert.equal(rhoFor({ x: 800, y: 450 }, 1600, 900), 0);
  assert.equal(rhoFor({ x: 1600, y: 900 }, 1600, 900), 0);
  assert.equal(rhoFor({ x: 1599.5, y: 10 }, 1600, 900), 0);
});

test('rho is zero for a missing position (treated as inside)', () => {
  assert.equal(rhoFor(null, 1600, 900), 0);
  assert.equal(rhoFor(undefined, 1600, 900), 0);
  assert.equal(rhoFor({ x: NaN, y: 3 }, 1600, 900), 0);
  assert.equal(rhoFor({ x: 3, y: Infinity }, 1600, 900), 0);
});

test('rho is euclidean distance to the rectangle over min(W, H)', () => {
  // 100 px right of a 1000x500 viewport: 100 / 500
  near(rhoFor({ x: 1100, y: 250 }, 1000, 500), 0.2);
  // corner distance: dx=300, dy=400 -> 500 px, over min 500
  near(rhoFor({ x: 1300, y: 900 }, 1000, 500), 1);
  // above the top edge
  near(rhoFor({ x: 500, y: -250 }, 1000, 500), 0.5);
});

test('rho is symmetric between landscape and portrait for the same relative offset', () => {
  // Same offset in viewport units, mirrored across the aspect swap.
  const landscape = rhoFor({ x: 1600 + 90, y: 450 }, 1600, 900); // 90 px beyond right edge
  const portrait = rhoFor({ x: 450, y: 1600 + 90 }, 900, 1600); // 90 px beyond bottom edge
  near(landscape, portrait);
  near(landscape, 0.1);
});

test('rho is isotropic: a corner offset equals an edge offset of the same euclidean length', () => {
  const edge = rhoFor({ x: 1000 + 30, y: 200 }, 1000, 400);
  const corner = rhoFor({ x: 1000 + 30 * Math.SQRT1_2, y: 400 + 30 * Math.SQRT1_2 }, 1000, 400);
  near(edge, corner, 1e-12);
});

test('unusable viewport falls back to inside', () => {
  assert.equal(rhoFor({ x: 10, y: 10 }, 0, 900), 0);
  assert.equal(rhoFor({ x: 10, y: 10 }, 1600, -4), 0);
});

test('attenuationAt is unity at and inside the boundary', () => {
  const at0 = attenuationAt(0);
  assert.equal(at0.gain, 1);
  assert.equal(at0.cutoffHz, SPATIAL_CONSTANTS.CUTOFF_TOP_HZ);
  assert.equal(attenuationAt(-0.3).gain, 1);
  assert.deepEqual(UNITY, at0);
});

test('gain is -9 dB at one viewport unit (the anchor)', () => {
  near(20 * Math.log10(attenuationAt(1).gain), -9, 1e-9);
});

test('gain curve has zero slope at the boundary (eases in)', () => {
  const eps = 1e-4;
  const slopeDb = (20 * Math.log10(attenuationAt(eps).gain)) / eps;
  assert.ok(Math.abs(slopeDb) < 1e-2, `slope ${slopeDb} dB per unit`);
});

test('gain and cutoff are continuous at the boundary (no step)', () => {
  const a = attenuationAt(0);
  const b = attenuationAt(1e-9);
  near(a.gain, b.gain, 1e-6);
  near(a.cutoffHz, b.cutoffHz, 1e-2);
});

test('gain is monotonically non-increasing with distance', () => {
  let prev = 1;
  for (let r = 0; r <= 6; r += 0.05) {
    const g = attenuationAt(r).gain;
    assert.ok(g <= prev + 1e-12, `rose at rho=${r}`);
    prev = g;
  }
});

test('gain never goes below the -36 dB floor', () => {
  const floor = Math.pow(10, SPATIAL_CONSTANTS.GAIN_FLOOR_DB / 20);
  near(attenuationAt(50).gain, floor, 1e-12);
  assert.ok(attenuationAt(50).gain > 0);
});

test('cutoff is one octave per unit and clamps at the 900 Hz floor', () => {
  near(attenuationAt(1).cutoffHz, 10000, 1e-6);
  near(attenuationAt(2).cutoffHz, 5000, 1e-6);
  assert.equal(attenuationAt(50).cutoffHz, SPATIAL_CONSTANTS.CUTOFF_FLOOR_HZ);
});

test('constants block holds the provisional values from the direction file', () => {
  assert.equal(SPATIAL_CONSTANTS.GAIN_A, 0.5);
  assert.equal(SPATIAL_CONSTANTS.GAIN_ANCHOR_DB, -9);
  assert.equal(SPATIAL_CONSTANTS.GAIN_FLOOR_DB, -36);
  assert.equal(SPATIAL_CONSTANTS.CUTOFF_TOP_HZ, 20000);
  assert.equal(SPATIAL_CONSTANTS.CUTOFF_FLOOR_HZ, 900);
  assert.equal(SPATIAL_CONSTANTS.FILTER_Q, 0.707);
});

test('mode normalizes to off unless exactly attenuated', () => {
  assert.equal(normalizeSpatialMode('attenuated'), 'attenuated');
  assert.equal(normalizeSpatialMode('off'), 'off');
  assert.equal(normalizeSpatialMode(undefined), 'off');
  assert.equal(normalizeSpatialMode(null), 'off');
  assert.equal(normalizeSpatialMode('Attenuated'), 'off');
  assert.equal(normalizeSpatialMode(true), 'off');
});

test('category map: gunfire, utility, footsteps, drops and C4 are diegetic; voice and announcer are flat', () => {
  for (const b of ['guns', 'utility', 'footsteps', 'c4', 'drops']) assert.ok(isDiegeticBucket(b), b);
  for (const b of ['voice', 'announcer']) assert.ok(!isDiegeticBucket(b), b);
  assert.deepEqual([...DIEGETIC_BUCKETS].sort(), ['c4', 'drops', 'footsteps', 'guns', 'utility']);
  assert.deepEqual([...FLAT_BUCKETS].sort(), ['announcer', 'voice']);
});

test('the C4 10-second music is on the announcer bucket, so it is never diegetic', () => {
  assert.equal(BOMB_SONG_BUCKET, 'announcer');
  assert.ok(!isDiegeticBucket(BOMB_SONG_BUCKET));
});
