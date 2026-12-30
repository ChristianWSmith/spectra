// Heatmap kind registry (frontend twin of Go's heatmap.go —
// grenadeHeatmapKinds — plus the core kinds AnalyticsService.GetHeatmap
// accepts): THE one list the Heatmaps kind selector renders, the one
// label spelling, and the one region-drill filter projection
// (heatRegionCats / heatRegionTakesBBox / heatRegionFilter). Unit
// tested by heatkinds.test.js, which pins the grenade ids to the Go
// registry so the two lists can never drift.
//
// Grenade ids are "<util>_<flavor>":
//   *_thrown → where the grenade was thrown (events.grenade_throw pos_*)
//   *_det    → where it detonated     (events.grenade pos_*)
// The util half is the stored utility kind (models.UtilityWeaponKind):
// "molotov" covers Molotov AND Incendiary Grenade — one type, one pair of
// heatmaps — and "decoy" is the fifth stored kind.

// Core kinds: the kd id is the signed combine (its own Go entry point,
// GetHeatmapKD); everything else shares GetHeatmap.
import { sideVal } from './replay/landmarks.js';

export const HEAT_CORE_KINDS = ['presence', 'kills', 'deaths', 'damage', 'kd'];

// The talk kinds: where players are when they talk (comms, the voice facts placed
// at each speaker's position). They are heatmap-only: the zones views do not take them.
export const HEAT_TALK_KINDS = ['comms'];

export const HEAT_GRENADE_TYPES = ['he', 'flash', 'smoke', 'molotov', 'decoy'];
export const HEAT_GRENADE_THROW_KINDS = HEAT_GRENADE_TYPES.map((t) => `${t}_thrown`);
export const HEAT_GRENADE_DET_KINDS = HEAT_GRENADE_TYPES.map((t) => `${t}_det`);

export const HEAT_KINDS = [
  ...HEAT_CORE_KINDS,
  ...HEAT_TALK_KINDS,
  ...HEAT_GRENADE_THROW_KINDS,
  ...HEAT_GRENADE_DET_KINDS,
];

// Display names for the grenade types — "molotov" is the union the
// player calls "fire" (Molotov ≡ Incendiary, one stored kind).
const TYPE_LABELS = {
  he: 'HE',
  flash: 'Flash',
  smoke: 'Smoke',
  molotov: 'Fire',
  decoy: 'Decoy',
};

// utilKindLabel — the lowercase chip/filter text for a stored utility kind
// (the utility log's kind chips and kind filter), read from TYPE_LABELS so
// the grenade names have one spelling: "molotov" reads "fire", "he" reads
// "he". A kind not listed here passes through verbatim.
export function utilKindLabel(kind) {
  return (TYPE_LABELS[kind] ?? kind).toLowerCase();
}

// Display names for the core kinds — TITLE CASE selector text (the
// dropdown reads as English, not raw ids). An id not listed here passes
// through verbatim (see heatKindLabel), so an unknown/future id renders
// as itself rather than blank.
const CORE_LABELS = {
  presence: 'Presence',
  kills: 'Kills',
  deaths: 'Deaths',
  damage: 'Damage',
  comms: 'Comms',
};

// heatKindLabel — selector text for a raw kind id, title-cased: "kd"
// reads "K/D" (an abbreviation — its slash form is never case-touched),
// grenade ids read "<Type> Thrown" / "<Type> Detonation", the core kinds
// read their title-cased name (presence → Presence, …), anything else
// reads as-is (an unknown id renders verbatim, never blank).
export function heatKindLabel(kind) {
  if (kind === 'kd') return 'K/D';
  const i = kind.lastIndexOf('_');
  if (i > 0) {
    const type = TYPE_LABELS[kind.slice(0, i)];
    const flavor = kind.slice(i + 1);
    if (type && (flavor === 'thrown' || flavor === 'det')) {
      return `${type} ${flavor === 'thrown' ? 'Thrown' : 'Detonation'}`;
    }
  }
  return CORE_LABELS[kind] ?? kind;
}

// Per-kind descriptors: the one record each kind's facts live in, so a new
// positional source is added by supplying a descriptor, never by a kind-name
// switch elsewhere. Fields:
//   cats    — landmark categories (lib/replay/landmarks.js CATEGORIES ids) a
//             region drill of the kind opens; undefined = no projection (the
//             arrival keeps the feed's sparse default categories).
//   drill   — whether the kind has a region drill at all: it takes a cell bbox.
//             A kind without one does not navigate (HeatmapLayer and
//             Heatmaps.onRegion gate on this predicate, never a kind name).
//   signed  — the signed combine: cells read net kills (+) / net deaths (−).
//   timed   — the cells are seconds of time (presence dwell, comms talk): the
//             legend reads a decimal maximum and the unit names the seconds.
//
// The event kinds project onto the categories their rows carry, so the drill's
// bbox arrives with POSITION-BEARING rows (round-start rows store no position,
// so a bbox on top of the sparse default excluded everything). DEATHS projects
// onto the DEATHS category (the enabled-claim flip, landmarks.rowCategory); a
// death IS a kill row. Damage keeps the kills+damage pairing. kd spans both
// views but keeps the kills projection (owner ruling). Presence has NO event
// counterpart (a sampled position grid), so it has no drill.
const HEAT_NO_DRILL = Object.freeze({ cats: undefined, drill: false, signed: false, timed: false });

const HEAT_DESCRIPTORS = {
  presence: { ...HEAT_NO_DRILL, timed: true },
  kills: { cats: ['kills'], drill: true, signed: false, timed: false },
  deaths: { cats: ['deaths'], drill: true, signed: false, timed: false },
  damage: { cats: ['kills', 'damage'], drill: true, signed: false, timed: false },
  kd: { cats: ['kills'], drill: true, signed: true, timed: false },
  comms: { ...HEAT_NO_DRILL, timed: true },
};
for (const k of HEAT_GRENADE_THROW_KINDS) {
  HEAT_DESCRIPTORS[k] = { cats: ['grenade_throws'], drill: true, signed: false, timed: false };
}
for (const k of HEAT_GRENADE_DET_KINDS) {
  HEAT_DESCRIPTORS[k] = { cats: ['grenade_dets'], drill: true, signed: false, timed: false };
}

// heatKindDescriptor — the descriptor of a kind id. An id with no descriptor
// (unknown or future) reads the no-drill default: no categories, no bbox, not
// signed, so it renders and never opens a region drill.
export function heatKindDescriptor(kind) {
  return Object.hasOwn(HEAT_DESCRIPTORS, kind) ? HEAT_DESCRIPTORS[kind] : HEAT_NO_DRILL;
}

// heatRegionCats — the landmark categories a region drill of this kind opens
// (the descriptor's cats; undefined = no projection).
export function heatRegionCats(kind) {
  return heatKindDescriptor(kind).cats;
}

// heatRegionTakesBBox — whether this kind may DRILL (the descriptor's drill):
// a bbox-less kind does not navigate at all, and an unknown id has no drill.
export function heatRegionTakesBBox(kind) {
  return heatKindDescriptor(kind).drill;
}

// heatKindTimed — whether the kind's cells are seconds of time (presence dwell,
// comms talk): the legend's maximum reads a decimal and the unit names seconds.
export function heatKindTimed(kind) {
  return heatKindDescriptor(kind).timed;
}

// heatKindSigned — whether the kind's cells are signed (the kd combine): the
// legend, the renderer and the region drill's endpoint pick read this.
export function heatKindSigned(kind) {
  return heatKindDescriptor(kind).signed;
}

// heatRegionFilter — THE heatmap-settings → landmark-filter projection:
// what the Heatmaps view's OWN selectors become in a region drill's
// arrival filter (lib/heatkinds.js is the canonical home — it already
// owns the heat→category mapping). Pure, no DOM — unit-tested by
// heatkinds.test.js.
//
//   kind      → cats via heatRegionCats (the fixed table above); no
//               projection = no cats key (the arrival keeps the feed's
//               sparse default categories).
//   settings  → { player, side, roundFrom, roundTo }:
//                 player    — the heatmap's player selector; '' (All
//                             players) → omitted.
//                 side      — the heatmap's SIDE selector (the UI label
//                             said "Team" — the misnomer the relabel
//                             fixed): the value is side-AT-ROUND
//                             (GetRoundPlayerSides), which maps to the
//                             filter's `side` key — NOT `team`: team
//                             IDENTITY never rides this selector (a
//                             side-at-round setting must not become a
//                             start-side filter). Exact 'ct'/'t' passes
//                             through, anything else drops
//                             (landmarks.sideVal).
//                 roundFrom/roundTo — the heatmap's `<0 = all` sentinel
//                             (-1) and the filter's `0 = open` bound
//                             (landmarks.DEFAULT_FILTER) both OMIT the
//                             key; a POSITIVE round number passes
//                             through (the selector only offers COUNTED
//                             rounds ≥ 1, so a knife/warmup number never
//                             occurs and a negative is the sentinel).
//
// Omitted keys serialize to nothing (serializeLandmarkFilter's
// default rule), so a drill with no settings set is a plain arrival and
// still non-default whenever ANY key lands — shouldRevealFeed picks the
// feed reveal up through that same serialization.
export function heatRegionFilter(kind, settings = {}) {
  const f = {};
  const cats = heatRegionCats(kind);
  if (cats) f.cats = cats;
  const player = settings.player == null ? '' : String(settings.player);
  if (player) f.steamId = player;
  // The team drill's roster list (the raster's SteamIDs population): absent
  // or empty = no list, so an All-teams drill keeps the single-player shape.
  const ids = Array.isArray(settings.steamIds)
    ? settings.steamIds.filter((v) => v != null && v !== '').map(String)
    : [];
  if (ids.length) f.steamIds = ids;
  const side = sideVal(settings.side);
  if (side) f.side = side;
  for (const key of ['roundFrom', 'roundTo']) {
    const n = Number(settings[key]);
    // Non-finite or the heatmap's "<0 = all" sentinel → omitted; 0 is the
    // filter's own open bound → omitted too (it would serialize away).
    if (Number.isFinite(n) && n > 0) f[key] = n;
  }
  return f;
}
