// The zone click's payload (heatmapshared.js): zoneRegion carries the zone's KEY in the
// box, and zoneDrill is the arrival filter the heatmap's own region click would send for
// that box. Run: node --test src/lib/heatmapshared.test.js (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { zoneRegion, zoneDrill, teamIdsFor, regionFilter } from './heatmapshared.js';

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

test('zoneDrill: a K/D zone click with no value drills kills AND deaths, boxed by the zone', () => {
  const d = zoneDrill({ kind: 'kd', player: '', team: '', roundFrom: -1, roundTo: -1 }, zone(2));
  assert.equal(d.bbox.zone, 2);
  assert.deepEqual(d.filter.cats, ['kills', 'deaths']);
  assert.equal('steamId' in d.filter, false);
  assert.equal('roundFrom' in d.filter, false, 'the all-rounds sentinel is omitted');
});

test('zoneDrill: a kills zone click drills kills only', () => {
  const d = zoneDrill({ kind: 'kills', player: '', team: '', roundFrom: -1, roundTo: -1 }, zone(1));
  assert.deepEqual(d.filter.cats, ['kills']);
});

test('zoneDrill: the generating player, side, round range and roster are the filter', () => {
  const d = zoneDrill(
    {
      kind: 'kills',
      player: '76561198000000001',
      team: 'ct',
      roundFrom: 4,
      roundTo: 9,
      steamIds: ['76561198000000001', '76561198000000002'],
    },
    zone(0),
  );
  assert.equal(d.filter.steamId, '76561198000000001');
  assert.equal(d.filter.side, 'ct');
  assert.equal(d.filter.roundFrom, 4);
  assert.equal(d.filter.roundTo, 9);
  assert.deepEqual(d.filter.steamIds, ['76561198000000001', '76561198000000002']);
});

test('zoneDrill: a zone with no shape yields no drill (the click opens nothing)', () => {
  assert.equal(zoneDrill({ kind: 'kd', player: '', team: '', roundFrom: -1, roundTo: -1 }, zone(1, [])), null);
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

test('regionFilter: an unknown kind projects no categories and is never signed-split', () => {
  const src = { kind: 'voice_loud', player: '', team: '', roundFrom: -1, roundTo: -1, steamIds: undefined };
  const { filter, pad } = regionFilter(src, -3, 'cell', { pad: 450 });
  assert.equal(filter.cats, undefined, 'no cats key: the arrival keeps the sparse default');
  assert.equal(pad, 450, 'a cell pads by the grid reach like any kind');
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
