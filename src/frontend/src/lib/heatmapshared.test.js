// The zone click's payload (heatmapshared.js): zoneRegion carries the zone's KEY in the box. Run: node --test src/lib/heatmapshared.test.js (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { zoneRegion, teamIdsFor, regionPad } from './heatmapshared.js';

const SQUARE = [[[0, 0], [10, 0], [10, 20], [0, 20]]];
const zone = (key, loops = SQUARE) => ({ key, label: 'Zone ' + key, loops });

test('zoneRegion: the box is the zone loops bounds and carries the zone key', () => {
  assert.deepEqual(zoneRegion(zone(3)), {
    zone: 3,
    minX: 0,
    minY: 0,
    maxX: 10,
    maxY: 20,
    loops: SQUARE,
  });
});

test('zoneRegion: the box spans every loop of a multi-loop zone', () => {
  const two = [[[0, 0], [4, 0], [4, 4]], [[-2, 5], [6, 5], [6, 9]]];
  const b = zoneRegion(zone(0, two));
  assert.deepEqual([b.minX, b.minY, b.maxX, b.maxY], [-2, 0, 6, 9]);
});

test('zoneRegion: a zone key of 0 is kept (the first zone is a real key, not absent)', () => {
  assert.equal(zoneRegion(zone(0)).zone, 0);
});

test('zoneRegion: no shape (no loops, or no zone) yields no box', () => {
  assert.equal(zoneRegion(zone(1, [])), null);
  assert.equal(zoneRegion({ key: 1 }), null);
  assert.equal(zoneRegion(null), null);
});

test('teamIdsFor: the roster list is the final side only, and undefined with no side', () => {
  const roster = [
    { steamId: 'a', side: 'ct' },
    { steamId: 'b', side: 't' },
    { steamId: 'c', side: 'ct' },
  ];
  assert.deepEqual(teamIdsFor(roster, 'ct'), ['a', 'c']);
  assert.equal(teamIdsFor(roster, ''), undefined);
});

test('regionPad: only a cell emission pads, by the grid reach; a drag and a grid-less cell do not', () => {
  assert.equal(regionPad('cell', { pad: 450 }), 450, 'a cell pads by the grid reach');
  assert.equal(regionPad('drag', { pad: 450 }), 0, 'a drag is queried verbatim');
  assert.equal(regionPad('cell', null), 0, 'no grid, no pad');
});

// The comms kind is a heatmap kind only: the heatmap surfaces list it, the zones
// surfaces do not (zones have no comms population).
test('comms is in the heatmap kind groups and absent from the zones groups', async () => {
  const { KIND_GROUPS, ZONE_KIND_GROUPS } = await import('./heatmapshared.js');
  const kinds = (groups) => groups.flatMap((g) => g.kinds);
  assert.ok(kinds(KIND_GROUPS).includes('comms'), 'heatmap groups list comms');
  assert.equal(kinds(ZONE_KIND_GROUPS).includes('comms'), false, 'zones groups omit comms');
  assert.deepEqual(
    kinds(ZONE_KIND_GROUPS),
    kinds(KIND_GROUPS).filter((k) => k !== 'comms'),
    'the zones list is the heatmap list minus comms',
  );
});
