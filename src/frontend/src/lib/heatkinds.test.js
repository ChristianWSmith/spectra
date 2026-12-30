// Tests for the heatmap kind registry (lib/heatkinds.js): the id list the
// Heatmaps selector renders, its label spellings, the per-kind region-drill
// facts (bbox capability, signed, timed), the region drill's arrival filter
// projection, and — the pin that matters — parity with the Go registry
// (heatmap.go grenadeHeatmapKinds) so a grenade type added on one side
// cannot silently vanish on the other.
// Run: node --test src/lib/heatkinds.test.js   (from frontend/)
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

import {
  HEAT_CORE_KINDS,
  HEAT_TALK_KINDS,
  HEAT_GRENADE_THROW_KINDS,
  HEAT_GRENADE_DET_KINDS,
  heatKindLabel,
  heatKindSigned,
  heatKindTimed,
  heatRegionFilter,
  heatRegionTakesBBox,
  utilKindLabel,
} from './heatkinds.js';

const HEAT_GRENADE_TYPES = HEAT_GRENADE_THROW_KINDS.map((k) => k.replace(/_thrown$/, ''));
const HEAT_KINDS = [
  ...HEAT_CORE_KINDS,
  ...HEAT_TALK_KINDS,
  ...HEAT_GRENADE_THROW_KINDS,
  ...HEAT_GRENADE_DET_KINDS,
];

test('kind registry: core + one thrown/det pair per grenade type, no duplicates', () => {
  assert.deepEqual(HEAT_CORE_KINDS, ['presence', 'kills', 'deaths', 'damage', 'kd']);
  assert.deepEqual(
    HEAT_GRENADE_THROW_KINDS,
    HEAT_GRENADE_TYPES.map((t) => `${t}_thrown`),
  );
  assert.deepEqual(
    HEAT_GRENADE_DET_KINDS,
    HEAT_GRENADE_TYPES.map((t) => `${t}_det`),
  );
  assert.deepEqual(HEAT_TALK_KINDS, ['comms']);
  assert.equal(new Set(HEAT_KINDS).size, HEAT_KINDS.length, 'duplicate kind id');
  for (const k of HEAT_GRENADE_THROW_KINDS.concat(HEAT_GRENADE_DET_KINDS)) {
    const [type, flavor] = [k.slice(0, k.lastIndexOf('_')), k.slice(k.lastIndexOf('_') + 1)];
    assert.ok(HEAT_GRENADE_TYPES.includes(type), `${k}: unknown grenade type`);
    assert.ok(['thrown', 'det'].includes(flavor), `${k}: unknown flavor`);
  }
});

test('grenade ids match the Go registry (heatmap.go grenadeHeatmapKinds)', () => {
  // Source-level pin: the Go map keys are literal "<util>_<flavor>" ids,
  // so the two lists are compared as sets — either side gaining a kind
  // (or splitting Molotov/Incendiary) fails here until the other follows.
  const goSrc = readFileSync(
    fileURLToPath(new URL('../../../heatmap.go', import.meta.url)),
    'utf8',
  );
  const goIds = new Set(goSrc.match(/"[a-z]+_(?:thrown|det)"/g) || []);
  assert.ok(goIds.size > 0, 'no grenade kind ids found in heatmap.go');
  const jsIds = new Set(HEAT_GRENADE_THROW_KINDS.concat(HEAT_GRENADE_DET_KINDS));
  assert.deepEqual(
    [...goIds].map((s) => s.slice(1, -1)).sort(),
    [...jsIds].sort(),
    'frontend and Go grenade kind ids differ',
  );
});

test('labels read as the kind on screen (title case)', () => {
  // DELIBERATE RE-PIN (2026-11-16, match-view V8d): the kind dropdown
  // entries are title-cased now — 'presence' → 'Presence', 'HE thrown'
  // → 'HE Thrown' — so the selector reads as English instead of raw ids.
  // 'K/D' keeps its slash form (an abbreviation is never case-touched)
  // and unknown ids still pass through verbatim (never blank).
  assert.equal(heatKindLabel('kd'), 'K/D');
  const core = { presence: 'Presence', kills: 'Kills', deaths: 'Deaths', damage: 'Damage' };
  for (const k of HEAT_CORE_KINDS) {
    if (k === 'kd') continue;
    assert.equal(heatKindLabel(k), core[k], `${k} title-cases`);
  }
  assert.equal(heatKindLabel('he_thrown'), 'HE Thrown');
  assert.equal(heatKindLabel('he_det'), 'HE Detonation');
  assert.equal(heatKindLabel('flash_thrown'), 'Flash Thrown');
  assert.equal(heatKindLabel('smoke_det'), 'Smoke Detonation');
  // Molotov ≡ Incendiary: the one option is the union, "fire".
  assert.equal(heatKindLabel('molotov_thrown'), 'Fire Thrown');
  assert.equal(heatKindLabel('molotov_det'), 'Fire Detonation');
  // The utility log's chip/filter text is the lowercase form of the same map.
  assert.equal(utilKindLabel('molotov'), 'fire');
  assert.equal(utilKindLabel('he'), 'he');
  assert.equal(utilKindLabel('incendiary'), 'incendiary');
  // 'decoy' here is the STORED utility-kind vocabulary (models.UtilityWeaponKind
  // → heatmap.go grenadeHeatmapKinds) — a DIFFERENT vocabulary from the
  // replay's detonation buckets, where 'decoy' was removed (a decoy
  // detonation buckets 'he' now). Inert w.r.t. that change: decoy rows
  // still store kind 'grenade' + weapon 'Decoy Grenade', so the decoy_det
  // heatmaps keep working.
  assert.equal(heatKindLabel('decoy_det'), 'Decoy Detonation');
  // Unknown ids pass through instead of rendering blank.
  assert.equal(heatKindLabel('mystery'), 'mystery');
});

test('region drills: every kind drills with its bbox except presence and comms', () => {
  // presence is a sampled position grid with no event counterpart, and comms
  // has no zone population: neither has a bbox to drill with.
  assert.equal(heatRegionTakesBBox('presence'), false);
  assert.equal(heatRegionTakesBBox('comms'), false);
  for (const k of HEAT_KINDS) {
    if (k === 'presence' || k === 'comms') continue;
    assert.equal(heatRegionTakesBBox(k), true, `${k} drills with its bbox`);
  }
});

test('heatRegionFilter: player + round range, sentinels omitted', () => {
  // No settings → a plain arrival ({}).
  assert.deepEqual(heatRegionFilter({}), {});
  // The player selector: '' (All players) omits, a steam id maps to the
  // filter's steamId key.
  assert.deepEqual(heatRegionFilter({ player: '' }), {});
  assert.deepEqual(heatRegionFilter({ player: '76561198012345678' }), {
    steamId: '76561198012345678',
  });
  // The heatmap's `-1 = all` sentinel and the filter's `0 = open` bound both
  // omit the key.
  assert.deepEqual(heatRegionFilter({ roundFrom: -1, roundTo: -1 }), {});
  assert.deepEqual(heatRegionFilter({ roundFrom: 0, roundTo: 0 }), {});
  // A real range keeps BOTH bounds (partial ranges are legal).
  assert.deepEqual(heatRegionFilter({ roundFrom: 7, roundTo: -1 }), { roundFrom: 7 });
  assert.deepEqual(heatRegionFilter({ roundFrom: 3, roundTo: 12 }), { roundFrom: 3, roundTo: 12 });
  // Absent / junk settings never throw and never invent a bound.
  assert.deepEqual(heatRegionFilter(), {});
  assert.deepEqual(heatRegionFilter({ roundFrom: 'x', roundTo: NaN, player: null }), {});
  // Side and team never ride the drill filter: the side-at-round selector and
  // the team identity are not part of the arrival the events popup reads.
  assert.deepEqual(heatRegionFilter({ side: 'ct', team: 'ct', player: '1', roundFrom: 1, roundTo: 2 }), {
    steamId: '1',
    roundFrom: 1,
    roundTo: 2,
  });
});

test('heatRegionFilter: the team roster list rides only when given (All teams keeps the single-player shape)', () => {
  const ids = ['76561198000000001', '76561198000000002'];
  const team = heatRegionFilter({ player: '', steamIds: ids });
  assert.deepEqual(team.steamIds, ids);
  assert.equal(team.steamId, undefined);
  assert.equal(heatRegionFilter({ player: '76561198000000001' }).steamIds, undefined);
  assert.equal(heatRegionFilter({ player: '', steamIds: [] }).steamIds, undefined);
  assert.equal(heatRegionFilter({ steamIds: ['', null] }).steamIds, undefined, 'blanks drop');
});

test('descriptors: signed is the kd combine only; presence is the no-drill kind', () => {
  for (const k of HEAT_KINDS) {
    assert.equal(heatKindSigned(k), k === 'kd', `${k}: signed`);
  }
  assert.equal(heatRegionTakesBBox('presence'), false);
  for (const k of HEAT_KINDS.filter((k) => k !== 'presence' && k !== 'comms')) {
    assert.equal(heatRegionTakesBBox(k), true, `${k}: drills`);
  }
});

test('comms is a timed kind with no drill and no categories, labelled Comms', () => {
  assert.equal(heatRegionTakesBBox('comms'), false);
  assert.equal(heatKindSigned('comms'), false);
  assert.equal(heatKindTimed('comms'), true);
  assert.equal(heatKindTimed('presence'), true);
  for (const k of ['kills', 'deaths', 'damage', 'kd', 'he_thrown', 'molotov_det']) {
    assert.equal(heatKindTimed(k), false, `${k}: not timed`);
  }
  assert.equal(heatKindLabel('comms'), 'Comms');
});

test('an unknown kind has no drill and no signed cells', () => {
  const unknown = 'voice_loud';
  assert.equal(heatRegionTakesBBox(unknown), false);
  assert.equal(heatKindSigned(unknown), false);
  assert.equal(heatRegionTakesBBox('constructor'), false, 'prototype keys are not kinds');
  assert.equal(heatRegionTakesBBox('__proto__'), false);
  assert.equal(heatKindLabel(unknown), unknown, 'an unknown id renders verbatim');
});
