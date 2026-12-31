// Heatmap kind registry (frontend twin of Go's heatmap.go —
// grenadeHeatmapKinds — plus the core kinds AnalyticsService.GetHeatmap
// accepts): THE one list the Heatmaps kind selector renders, the one
// label spelling and the per-kind region-drill facts (heatRegionTakesBBox). Unit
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
export const HEAT_CORE_KINDS = ['presence', 'kills', 'deaths', 'damage', 'kd'];

// The talk kinds: where players are when they talk (comms, the voice facts placed
// at each speaker's position). They are heatmap-only: the zones views do not take them.
export const HEAT_TALK_KINDS = ['comms'];

const HEAT_GRENADE_TYPES = ['he', 'flash', 'smoke', 'molotov', 'decoy'];
export const HEAT_GRENADE_THROW_KINDS = HEAT_GRENADE_TYPES.map((t) => `${t}_thrown`);
export const HEAT_GRENADE_DET_KINDS = HEAT_GRENADE_TYPES.map((t) => `${t}_det`);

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
//   drill   — whether the kind has a region drill at all: it takes a cell bbox.
//             A kind without one does not navigate (HeatmapLayer and
//             HeatmapCard gate on heatRegionTakesBBox, never a kind name).
//   signed  — the signed combine: cells read net kills (+) / net deaths (−).
//   timed   — the cells are seconds of time (presence dwell, comms talk): the
//             legend reads a decimal maximum and the unit names the seconds.
//
// Presence has NO event counterpart (a sampled position grid), so it has no drill.
const HEAT_NO_DRILL = Object.freeze({ drill: false, signed: false, timed: false });

const HEAT_DESCRIPTORS = {
  presence: { ...HEAT_NO_DRILL, timed: true },
  kills: { drill: true, signed: false, timed: false },
  deaths: { drill: true, signed: false, timed: false },
  damage: { drill: true, signed: false, timed: false },
  kd: { drill: true, signed: true, timed: false },
  comms: { ...HEAT_NO_DRILL, timed: true },
};
for (const k of HEAT_GRENADE_THROW_KINDS) HEAT_DESCRIPTORS[k] = { drill: true, signed: false, timed: false };
for (const k of HEAT_GRENADE_DET_KINDS) HEAT_DESCRIPTORS[k] = { drill: true, signed: false, timed: false };

// heatKindDescriptor — the descriptor of a kind id. An id with no descriptor
// (unknown or future) reads the no-drill default: not signed, not timed, no
// drill, so it renders and never opens a region drill.
function heatKindDescriptor(kind) {
  return Object.hasOwn(HEAT_DESCRIPTORS, kind) ? HEAT_DESCRIPTORS[kind] : HEAT_NO_DRILL;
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

// The component's own heatmap kinds (HeatmapCard's extraKinds). An extra kind is listed and
// selected under "user:<id>", so it cannot collide with a built-in id. Its definition is the
// raw SQL a component passes (GetUserHeatmap): a positions statement, and for a polar kind a
// second one with a label for each end. The raster is never stored and carries no drill.
export function userKindId(id) {
  return `user:${id}`;
}

// userKindDef — the definition generate receives for an extra kind. Labels travel only with a
// polar kind (the Go run refuses a single-source kind that names them).
export function userKindDef(k, params = {}) {
  if (!k.negativeSql) {
    return { kind: 'heatmap', polar: false, positive: k.sql, negative: '', positiveLabel: '', negativeLabel: '', params };
  }
  return {
    kind: 'heatmap',
    polar: true,
    positive: k.sql,
    negative: k.negativeSql,
    positiveLabel: k.positiveLabel ?? '',
    negativeLabel: k.negativeLabel ?? '',
    params,
  };
}
