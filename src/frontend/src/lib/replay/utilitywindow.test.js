// Unit tests for the utility library's pinned-throw replay rules (utilitywindow.js).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { utilityThrowWindow, parsePinQuery, pinQuery, isolateWorld, utilityFlightTrack, utilityFollowTarget, utilityReplayScreenScale, UTILITY_REPLAY_SPAN_WORLD } from './utilitywindow.js';
import { SMOKE_RADIUS } from '../thresholds.generated.js';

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
    fires: null,
    smokeVoxels: null,
    doors: [1],
    kitEv: new Map(),
    bombActions: [],
    aliveCounts: [],
  };
  const w = isolateWorld(world, { from: 400, to: 600, thrower: 'T' });
  assert.deepEqual(w.rows.map((r) => r.tick), [500, 520]);
  assert.deepEqual([...w.tracks.keys()], ['7']);
  for (const k of ['doors', 'kitEv', 'bombActions', 'aliveCounts']) assert.equal(w[k], null, k);
  assert.equal(isolateWorld(null, { from: 0, to: 1, thrower: 'T' }), null);
});

test('isolateWorld keeps a decoy\'s rest row (the land bucket) so the popup draws its trajectory end', () => {
  const world = {
    rows: [
      { steamId: 'T', tick: 500, bucket: 'throw', entity: 7 },
      { steamId: 'T', tick: 560, bucket: 'land', entity: 7, kind: 'decoy_activated' },
      { steamId: 'T', tick: 900, bucket: 'detonation', entity: 7 },
      { steamId: 'T', tick: 510, bucket: 'kill', entity: 8 },
    ],
    tracks: new Map([['7', [{ tick: 500 }]]]),
    fires: null,
    smokeVoxels: null,
  };
  const w = isolateWorld(world, { from: 400, to: 1000, thrower: 'T' });
  assert.deepEqual(w.rows.map((r) => r.bucket), ['throw', 'land', 'detonation']);
});

test('isolateWorld: the utility sound rows keep the throw, detonation, flash, bounce and fire cues the drawn rows drop', () => {
  const world = {
    rows: [
      { steamId: 'T', tick: 490, bucket: 'throw', kind: 'grenade_throw', weapon: 'Flashbang', entity: 7 },
      { steamId: 'T', tick: 500, bucket: 'flash', kind: 'grenade', weapon: 'Flashbang', entity: 7 },
      // a bounce names no player (attacker ''): its projectile entity ties it to the throw
      { steamId: '', tick: 510, bucket: 'bounce', kind: 'grenade_bounce', weapon: 'HE Grenade', entity: 8 },
      { steamId: 'T', tick: 520, bucket: 'detonation', kind: 'grenade', weapon: 'HE Grenade', entity: 8 },
      // fire cues name no player and no entity the rows keep: the window is their link
      { steamId: '', tick: 525, bucket: '', kind: 'extinguish', entity: 9 },
      { steamId: '', tick: 526, bucket: '', kind: 'fade_out', entity: 9 },
      { steamId: '', tick: 527, bucket: '', kind: 'start_failed', weapon: 'Molotov', entity: 9 },
      // outside the window, another projectile's bounce, and a non-utility kind: never a utility sound row
      { steamId: '', tick: 900, bucket: 'bounce', kind: 'grenade_bounce', weapon: 'HE Grenade', entity: 10 },
      { steamId: '', tick: 505, bucket: 'bounce', kind: 'grenade_bounce', weapon: 'HE Grenade', entity: 11 },
      { steamId: 'T', tick: 506, bucket: 'kill', kind: 'kill', entity: 12 },
      { steamId: 'T', tick: 507, bucket: 'explode', kind: 'bomb_explode', entity: 13 },
    ],
    tracks: null,
    fires: null,
    smokeVoxels: null,
    doors: null,
    kitEv: null,
    bombActions: null,
    aliveCounts: null,
  };
  const w = isolateWorld(world, { from: 400, to: 600, thrower: 'T' });
  // The drawn rows keep the THROW_BUCKETS rule: the bounce and fire-cue rows are not drawn.
  assert.deepEqual(w.rows.map((r) => r.kind), ['grenade_throw', 'grenade', 'grenade']);
  // The sound rows keep every utility sound kind of this throw, in the window, and nothing else.
  assert.deepEqual(w.soundRows.map((r) => r.kind),
    ['grenade_throw', 'grenade', 'grenade_bounce', 'grenade', 'extinguish', 'fade_out', 'start_failed']);
  assert.ok(w.soundRows.every((r) => r.tick >= 400 && r.tick <= 600));
  assert.ok(!w.soundRows.some((r) => r.entity === 11), 'another projectile\'s bounce is not this throw\'s');
});

test('isolateWorld keeps this throw\'s fire and smoke cells and drops every other entity\'s', () => {
  const world = {
    rows: [
      { steamId: 'T', tick: 500, bucket: 'smoke', entity: 7, round: 2, smokeEntity: 31 },
      { steamId: 'T', tick: 520, bucket: 'fire', entity: 8, round: 2, fireEntity: 44 },
      // another smoke and fire by the same thrower, outside this window
      { steamId: 'T', tick: 900, bucket: 'smoke', entity: 9, round: 2, smokeEntity: 32 },
      { steamId: 'T', tick: 910, bucket: 'fire', entity: 10, round: 2, fireEntity: 45 },
      // a smoke of another player inside the window
      { steamId: 'X', tick: 510, bucket: 'smoke', entity: 11, round: 2, smokeEntity: 33 },
      // the same entity number in another round, outside the window: not this throw's cells
      { steamId: 'T', tick: 100, bucket: 'fire', entity: 12, round: 1, fireEntity: 44 },
    ],
    tracks: null,
    fires: new Map([['2:44', [{ tick: 520 }]], ['2:45', [{ tick: 910 }]], ['1:44', [{ tick: 1 }]]]),
    smokeVoxels: new Map([['2:31', [{ tick: 500 }]], ['2:32', [{ tick: 900 }]], ['2:33', [{ tick: 510 }]]]),
    doors: null,
    kitEv: null,
    bombActions: null,
    aliveCounts: null,
  };
  const w = isolateWorld(world, { from: 400, to: 600, thrower: 'T' });
  assert.notEqual(w.fires, null, 'fires is no longer null for a throw that has fire');
  assert.notEqual(w.smokeVoxels, null, 'smokeVoxels is no longer null for a throw that has smoke');
  assert.deepEqual([...w.fires.keys()], ['2:44']);
  assert.deepEqual([...w.smokeVoxels.keys()], ['2:31']);
  // a throw with no smoke or fire of its own gets an empty stream, not the whole match's
  const none = isolateWorld({ ...world, rows: [] }, { from: 400, to: 600, thrower: 'T' });
  assert.equal(none.fires.size, 0);
  assert.equal(none.smokeVoxels.size, 0);
  // no stream at all stays null: the renderer's fixed-radius fallback
  const bare = isolateWorld({ ...world, fires: null, smokeVoxels: null }, { from: 400, to: 600, thrower: 'T' });
  assert.equal(bare.fires, null);
  assert.equal(bare.smokeVoxels, null);
});

test('the flight track is the one whose first sample is nearest the throw', () => {
  const near = [{ tick: 1010, x: 1, y: 1, z: 0 }, { tick: 1020, x: 2, y: 2, z: 0 }];
  const far = [{ tick: 5000, x: 9, y: 9, z: 0 }, { tick: 5010, x: 8, y: 8, z: 0 }];
  assert.equal(utilityFlightTrack(new Map([['a', far], ['b', near]]), 1000), near);
  assert.equal(utilityFlightTrack(new Map([['a', []]]), 1000), null);
  assert.equal(utilityFlightTrack(null, 1000), null);
});

test('the follow target is the thrower before the throw, the utility in flight, its rest point after, and holds through the loop end', () => {
  const track = [
    { tick: 1010, x: 10, y: 10, z: 0 },
    { tick: 1020, x: 20, y: 20, z: 5 },
    { tick: 1030, x: 30, y: 30, z: 5 }, // comes to rest here
  ];
  const w = { throwTick: 1000, to: 1400 };
  // before the throw: no point, the view keeps the player
  assert.deepEqual(utilityFollowTarget(track, w, 999), { kind: 'player' });
  // no flight track for this throw: keep following the player, never a crash
  assert.deepEqual(utilityFollowTarget(null, w, 1200), { kind: 'player' });
  // at the throw and in flight: the sample at or before the tick
  assert.deepEqual(utilityFollowTarget(track, w, 1000), { kind: 'point', x: 10, y: 10, z: 0 });
  assert.deepEqual(utilityFollowTarget(track, w, 1015), { kind: 'point', x: 10, y: 10, z: 0 });
  assert.deepEqual(utilityFollowTarget(track, w, 1020), { kind: 'point', x: 20, y: 20, z: 5 });
  // after the last sample (rest): hold the last point to the loop end and past it
  assert.deepEqual(utilityFollowTarget(track, w, 1300), { kind: 'point', x: 30, y: 30, z: 5 });
  assert.deepEqual(utilityFollowTarget(track, w, 1400), { kind: 'point', x: 30, y: 30, z: 5 });
  assert.deepEqual(utilityFollowTarget(track, w, 1500), { kind: 'point', x: 30, y: 30, z: 5 });
});

// The replay's fixed zoom: the canvas is six smoke diameters wide (12 * SMOKE_RADIUS world units).
test('the replay width spans six fallback smoke diameters', () => {
  assert.equal(UTILITY_REPLAY_SPAN_WORLD, 12 * SMOKE_RADIUS);
  // 1920 px over 1728 world units: 1920 / 1728 canvas px per world unit.
  const scale = 5; // world units per image px (a map's transform scale)
  const s = utilityReplayScreenScale(1920, scale);
  const pxPerWorld = s / scale;
  assert.ok(Math.abs(pxPerWorld - 1920 / 1728) < 1e-9);
  // A smoke's canvas diameter is its world diameter times canvas px per world: six of them span the width.
  assert.ok(Math.abs(2 * SMOKE_RADIUS * 6 * pxPerWorld - 1920) < 1e-6);
});

test('the zoom formula: cam.zoom = screen scale / fit, and it scales with the viewport width', () => {
  const fit = 0.8;
  const scale = 5;
  const zoom = utilityReplayScreenScale(1920, scale) / fit;
  // The renderer's smoke radius on canvas is SMOKE_RADIUS / scale * fit * zoom: at this zoom it is 160 px.
  assert.ok(Math.abs((SMOKE_RADIUS / scale) * fit * zoom - 160) < 1e-6);
  // Half the width, half the scale: the two-diameter span follows the canvas.
  assert.ok(Math.abs(utilityReplayScreenScale(960, scale) - utilityReplayScreenScale(1920, scale) / 2) < 1e-9);
});

test('the zoom needs a positive width and map scale', () => {
  assert.equal(utilityReplayScreenScale(0, 5), null);
  assert.equal(utilityReplayScreenScale(1920, 0), null);
  assert.equal(utilityReplayScreenScale(1920, NaN), null);
});
