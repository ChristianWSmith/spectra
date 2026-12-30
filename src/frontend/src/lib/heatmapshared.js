// The heatmap card's shared logic: pure functions and constants with no DOM, so the
// Match Heatmaps panel and the Profile career heatmap read one definition. The card
// (components/HeatmapCard.svelte) owns the state; these functions only compute from it.
import * as S from './strings/index.js';
import {
  HEAT_CORE_KINDS,
  HEAT_GRENADE_DET_KINDS,
  HEAT_GRENADE_THROW_KINDS,
  HEAT_TALK_KINDS,
  heatKindSigned,
  heatRegionFilter,
} from './heatkinds.js';
import { loopsBounds } from './components/zonefootprint.js';

// The kind registry groups (lib/heatkinds.js, pinned to Go's grenadeHeatmapKinds by its
// test): core kinds and the talk kind (comms), then one option per grenade type in each
// flavor. These are the HEATMAP surfaces' groups (match, profile, map).
export const KIND_GROUPS = [
  { label: S.heatmaps.kindOverview, kinds: [...HEAT_CORE_KINDS, ...HEAT_TALK_KINDS] },
  { label: S.heatmaps.kindGrenadeThrown, kinds: HEAT_GRENADE_THROW_KINDS },
  { label: S.heatmaps.kindGrenadeDetonation, kinds: HEAT_GRENADE_DET_KINDS },
];

// The ZONES panels' groups: the same registry minus the talk kind, which has no zone
// population (the zones read rejects it, zonevalues.go validZoneValuesKind).
export const ZONE_KIND_GROUPS = [
  { label: S.heatmaps.kindOverview, kinds: HEAT_CORE_KINDS },
  { label: S.heatmaps.kindGrenadeThrown, kinds: HEAT_GRENADE_THROW_KINDS },
  { label: S.heatmaps.kindGrenadeDetonation, kinds: HEAT_GRENADE_DET_KINDS },
];

// The control defaults a heatmap card starts from (and restores to on a key change).
// `gen` is the generating settings stored WITH the raster; null until the first Generate.
// K/D is the default kind (owner, 2026-12-11 — the positioning batch): every
// surface that starts a raster or a zone read opens on it.
// `showZones` — the zones OVERLAY on the radar — is OFF by default (owner,
// 2026-12-12): zones are a viewing choice the user asks for, never part of the
// fetch, so every heatmap surface (match, profile, maps) opens with them off.
// This record is the ONE spelling of that default; the card seeds and
// remembers it, so a session keeps the toggle's value and a fresh launch
// starts off (a stored record without the key takes this default).
export function heatDefaults() {
  return {
    kind: 'kd',
    player: '',
    team: '',
    finalTeam: '',
    roundFrom: -1,
    roundTo: -1,
    layer: 0,
    grid: null,
    gridLayer: 0,
    lastKey: '',
    gen: null,
    showZones: false,
  };
}

// The key the raster's controls are compared under (dirty / stale gate).
export function filterKey(k, p, t, ft, from, to, l) {
  return `${k}|${p}|${t}|${ft}|${from}|${to}|${l}`;
}

// The control defaults a ZONES panel starts from (and restores to on a key
// change) — the heatmap's control record plus the panel's own read: `unit`
// is the generated figures (null until the first Generate) and `lastKey` /
// `readEpoch` are what `dirty` compares against, so a restored panel comes
// back with the controls AND the read they were generated under (the same
// record shape HeatmapCard keeps for its raster). The kind defaults to K/D
// with the heatmap card's (owner, 2026-12-11): both Positioning surfaces
// open on it.
export function zoneDefaults() {
  return {
    kind: 'kd',
    player: '',
    team: '',
    finalTeam: '',
    roundFrom: -1,
    roundTo: -1,
    layer: 0,
    unit: null,
    lastKey: '',
    readEpoch: 0,
  };
}

// The steamIds of the roster rows on a chosen FINAL side (bots included). Undefined when no
// team is picked, so the wire omits the key.
export function teamIdsFor(roster, finalTeam) {
  return finalTeam ? roster.filter((p) => p.side === finalTeam).map((p) => p.steamId) : undefined;
}

// The fetch filter for one Generate. `band` is the pack's own z band for the selected floor
// (zMin/zMax, half-open [zMin, zMax) — the convention layerIndexForZ applies, lib/replay/layers.js);
// `sel` is the floor index. A missing Z belongs to the default layer (index 0), hence
// includeUnknownZ only for layer 0.
export function fetchFilter(ctl, band, sel) {
  return {
    roundFrom: ctl.roundFrom,
    roundTo: ctl.roundTo,
    steamId: ctl.player,
    team: ctl.team,
    steamIds: ctl.steamIds,
    zMin: band ? band.zMin : null,
    zMax: band ? band.zMax : null,
    includeUnknownZ: sel === 0,
  };
}

// zoneRegion(zone) — a zones-radar click's region: the zone's drawn loops (its carved
// region plus its holes, world space), their bounds, and its zone key, the bbox every region
// drill and list read carries. It is the zone's SHAPE, so a hole is not in the region. Null when the
// zone has no loops.
// The list read (GetMapHeatmapEvents / GetCareerHeatmapEvents) selects the zone by its key
// (`zone`, the zone-set index the count is stored under): the backend resolves membership with
// the same carved rule the event linkage used, so the click and the count agree. The bounds and
// loops stay for the client-side region drills (rowfilter, landmarks).
export function zoneRegion(zone) {
  const b = loopsBounds(zone && zone.loops);
  return b
    ? { zone: zone.key, minX: b.minX, minY: b.minY, maxX: b.maxX, maxY: b.maxY, loops: zone.loops }
    : null;
}

// zoneDrill(src, zone) — a zone click's drill: the zone's region as the bbox and the
// arrival filter the heatmap's own click would send for that same region (regionFilter
// with no value and no cell pad: a zone click names no endpoint, so K/D takes both
// kills and deaths). Null when the zone has no shape.
export function zoneDrill(src, zone) {
  const bbox = zoneRegion(zone);
  if (!bbox) return null;
  return { bbox, filter: regionFilter(src, undefined, 'drag', null).filter };
}

// The region drill's arrival filter from the raster's generating settings `src` and the
// clicked value. Returns the filter (the heatmap settings mirrored, see heatRegionFilter) and
// the pad the drill's bbox expands by. Only a 'cell' emission is padded; a drag is queried
// verbatim. A grid without a pad expands by 0.
export function regionFilter(src, value, source, grid) {
  const filter = heatRegionFilter(src.kind, {
    player: src.player,
    side: src.team,
    roundFrom: src.roundFrom,
    roundTo: src.roundTo,
    steamIds: src.steamIds,
  });
  // KD is signed: the emitted value picks the endpoint (value > 0 kills, < 0 deaths, 0 either).
  if (heatKindSigned(src.kind)) {
    const v = Number(value);
    filter.cats = Number.isFinite(v) && v !== 0 ? (v > 0 ? ['kills'] : ['deaths']) : ['kills', 'deaths'];
  }
  const pad = source === 'cell' && grid && Number.isFinite(grid.pad) ? grid.pad : 0;
  return { filter, pad };
}

