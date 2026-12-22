// Unit tests for the utility library's pinned-throw replay rules (utilitywindow.js).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { utilityThrowWindow, parsePinQuery, pinQuery, isolateWorld } from './utilitywindow.js';

test('the loop runs from 5 s before the throw to 5 s after detonation, at the stored tick rate', () => {
  assert.deepEqual(utilityThrowWindow(10000, 10400, 64), { from: 10000 - 320, to: 10400 + 320 });
  assert.deepEqual(utilityThrowWindow(10000, 10400, 128), { from: 10000 - 640, to: 10400 + 640 });
});

test('a missing or zero tick rate falls back to 64 ticks a second', () => {
  assert.deepEqual(utilityThrowWindow(1000, 1100, 0), { from: 1000 - 320, to: 1100 + 320 });
  assert.deepEqual(utilityThrowWindow(1000, 1100, undefined), { from: 1000 - 320, to: 1100 + 320 });
});

test('the window starts at tick 0 when the throw is near the match start', () => {
  assert.deepEqual(utilityThrowWindow(100, 150, 64), { from: 0, to: 150 + 320 });
});

test('no window without a detonation, or when the detonation precedes the throw', () => {
  assert.equal(utilityThrowWindow(1000, null, 64), null);
  assert.equal(utilityThrowWindow(1000, undefined, 64), null);
  assert.equal(utilityThrowWindow(1000, 900, 64), null);
});

test('the pin query round-trips the triple and rejects anything else', () => {
  const q = { matchId: 42, throwTick: 1234, thrower: '76561198000000001' };
  assert.equal(pinQuery(q), '42:1234:76561198000000001');
  assert.deepEqual(parsePinQuery(pinQuery(q)), q);
  assert.equal(parsePinQuery(''), null);
  assert.equal(parsePinQuery(undefined), null);
  assert.equal(parsePinQuery('42:1234'), null);
  assert.equal(parsePinQuery('a:1:2'), null);
});

test('isolateWorld keeps only this thrower\'s throw-bucket rows inside the window', () => {
  const world = {
    rows: [
      { steamId: 'T', tick: 500, bucket: 'flash', entity: 7 },
      { steamId: 'T', tick: 520, bucket: 'detonation', entity: 7 },
      { steamId: 'T', tick: 900, bucket: 'flash', entity: 8 },
      { steamId: 'X', tick: 510, bucket: 'flash', entity: 9 },
      { steamId: 'T', tick: 510, bucket: 'kill', entity: 10 },
    ],
    tracks: new Map([['7', [{ tick: 500 }]], ['8', [{ tick: 900 }]], ['9', []]]),
    fires: [1],
    smokeVoxels: [1],
    doors: [1],
    kitEv: new Map(),
    bombActions: [],
    aliveCounts: [],
  };
  const w = isolateWorld(world, { from: 400, to: 600, thrower: 'T' });
  assert.deepEqual(w.rows.map((r) => r.tick), [500, 520]);
  assert.deepEqual([...w.tracks.keys()], ['7']);
  for (const k of ['fires', 'smokeVoxels', 'doors', 'kitEv', 'bombActions', 'aliveCounts']) assert.equal(w[k], null, k);
  assert.equal(isolateWorld(null, { from: 0, to: 1, thrower: 'T' }), null);
});
