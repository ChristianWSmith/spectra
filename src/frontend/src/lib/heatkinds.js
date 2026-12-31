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
  if (isSideloadId(kind)) return true;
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

// A sideloaded kind: the author declares it once, as { id, label, kind, sql, negativeSql?,
// positiveLabel?, negativeLabel? } with kind 'heatmap' (a positions statement; a negativeSql
// makes it polar) or 'zones' (a per-zone statement). The control group (HeatControls) and the
// data side (the sideloaded read, sideloadDef) both take that one config, so the two never
// drift. A kind is listed and selected under "user:<id>", so it cannot collide with a built-in.
export function sideloadId(id) {
  return `user:${id}`;
}

// isSideloadId — whether a kind id names a sideloaded kind (sideloadId's spelling). A sideloaded
// heatmap's region drill lists its rows from its own statement (getUserHeatmapEvents).
export function isSideloadId(kind) {
  return typeof kind === 'string' && kind.startsWith('user:');
}

// sideloadDef — the definition the sideloaded read takes for one config, with the params the
// view's own selectors supply. Labels travel only with a polar heatmap (the Go run refuses a
// single-source kind that names them).
export function sideloadDef(k, params = {}) {
  if (k.kind === 'zones') {
    return {
      kind: 'zones',
      polar: false,
      positive: k.sql,
      negative: '',
      positiveLabel: '',
      negativeLabel: '',
      events: k.events ?? '',
      requiresCurrent: k.requiresCurrent ?? '',
      params,
    };
  }
  if (!k.negativeSql) {
    return {
      kind: 'heatmap',
      polar: false,
      positive: k.sql,
      negative: '',
      positiveLabel: '',
      negativeLabel: '',
      requiresCurrent: k.requiresCurrent ?? '',
      params,
    };
  }
  return {
    kind: 'heatmap',
    polar: true,
    positive: k.sql,
    negative: k.negativeSql,
    positiveLabel: k.positiveLabel ?? '',
    negativeLabel: k.negativeLabel ?? '',
    requiresCurrent: k.requiresCurrent ?? '',
    params,
  };
}

// HEAT_BUILTIN_SQL — the built-in kinds whose raster is a statement a reader can see. Each is the
// same positions statement a sideloaded heatmap takes, run by the same read in every scope (match,
// career, map); the built-in's own event list (the region drill) is unchanged. A kind listed here is
// read through the sideloaded read, not its Go entry point (builtinDef). kd is polar: its positive
// statement is the kills one and its negative the deaths one, as the signed combine takes them.
export const HEAT_BUILTIN_SQL = {
  kills: `-- Kills: where each kill happened. A kill is plotted where the killer stood when it
-- happened (the attacker's own position, apos_x/apos_y/apos_z), and the event's
-- position is used when the killer's is not recorded. A kill with no position at all
-- is not plotted. The subject is the killer, so the player filter and the team
-- filter read the killer.
SELECT e.match_id,
  e.round,
  CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_x ELSE e.pos_x END AS x,
  CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_y ELSE e.pos_y END AS y,
  CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_z ELSE e.pos_z END AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'kill'
ORDER BY e.seq`,
  deaths: `-- Deaths: where each kill happened, plotted at the victim's own position (pos_x/pos_y/pos_z).
-- A kill with no position is not plotted. The subject is the victim, so the player and team
-- filters read the victim.
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.victim AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'kill'
ORDER BY e.seq`,
  damage: `-- Damage: where each damage event happened, at the damaged player's position (pos_x/pos_y/pos_z).
-- An event with no position is not plotted. The subject is the damaged player (the victim), so the
-- player and team filters read the victim.
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.victim AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'damage'
ORDER BY e.seq`,
  he_thrown: `-- HE grenade thrown: where the grenade was thrown from (the thrower's position at the throw), the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'grenade_throw' AND e.weapon IN ('HE Grenade')
ORDER BY e.seq`,
  he_det: `-- HE grenade detonated: where the grenade detonated, the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'grenade' AND e.weapon IN ('HE Grenade')
ORDER BY e.seq`,
  flash_thrown: `-- Flashbang thrown: where the grenade was thrown from (the thrower's position at the throw), the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'grenade_throw' AND e.weapon IN ('Flashbang')
ORDER BY e.seq`,
  flash_det: `-- Flashbang detonated: where the grenade detonated, the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'grenade' AND e.weapon IN ('Flashbang')
ORDER BY e.seq`,
  smoke_thrown: `-- Smoke grenade thrown: where the grenade was thrown from (the thrower's position at the throw), the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'grenade_throw' AND e.weapon IN ('Smoke Grenade')
ORDER BY e.seq`,
  smoke_det: `-- Smoke grenade detonated: where the grenade detonated, the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'grenade' AND e.weapon IN ('Smoke Grenade')
ORDER BY e.seq`,
  molotov_thrown: `-- Molotov or incendiary grenade thrown: where the grenade was thrown from (the thrower's position at the throw), the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'grenade_throw' AND e.weapon IN ('Molotov', 'Incendiary Grenade')
ORDER BY e.seq`,
  molotov_det: `-- Molotov or incendiary grenade detonated: where the grenade detonated, the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'grenade' AND e.weapon IN ('Molotov', 'Incendiary Grenade')
ORDER BY e.seq`,
  decoy_thrown: `-- Decoy grenade thrown: where the grenade was thrown from (the thrower's position at the throw), the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'grenade_throw' AND e.weapon IN ('Decoy Grenade')
ORDER BY e.seq`,
  decoy_det: `-- Decoy grenade detonated: where the grenade detonated, the grenade event's pos_x/pos_y/pos_z. A row with no
-- position is not plotted. The subject is the thrower. Only matches whose grenade derivations are
-- current are read (the requiresCurrent gate).
SELECT e.match_id,
  e.round,
  e.pos_x AS x,
  e.pos_y AS y,
  e.pos_z AS z,
  e.attacker AS subject_key
FROM events e
WHERE e.match_id = :match_id AND e.kind = 'grenade' AND e.weapon IN ('Decoy Grenade')
ORDER BY e.seq`,
};

// HEAT_BUILTIN_ZONE_SQL — the built-in zone kinds' values as statements. Each is the zones shape a
// sideloaded zones kind returns (subject_key, dim, value), run by the same read in the match, career and
// map zone views. The population is the zone-event linkage (event_zones) joined to its event and match,
// the same population the stored match_zone_* metrics count; the filters are the zone view's own binds.
export const HEAT_BUILTIN_ZONE_SQL = {
  kills: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_x ELSE e.pos_x END AS x,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_y ELSE e.pos_y END AS y,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_z ELSE e.pos_z END AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_kill = 1
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'kill'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Kills by zone. A kill counts for its killer (the attacker's linkage in event_zones, role
-- attacker) when the kill_credit rule counts it as a kill. It is placed at the killer's own
-- position when the event carries one, else at the event's position; a kill with no position is
-- not plotted. A bot killer never counts. The zone's dim is "<map>|<zone key>". Every row is one
-- player and one zone; the subject '' row is the all-players fold of the same rows. The filters
-- (round range, player, team, z band) apply to each row first.`,
  deaths: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.victim AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_death = 1
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'victim'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'kill'
    AND e.victim <> ''
    AND NOT is_bot_key(e.victim)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Deaths by zone. A death counts for its victim (the victim's linkage in event_zones, role victim)
-- when the kill_credit rule counts it as a death. It is placed at the victim's own position
-- (pos_x/pos_y/pos_z). A bot victim never counts. The subject is the victim; the subject '' row is
-- the all-players fold.`,
  damage: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.victim AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  JOIN damage_credit AS dcr ON dcr.match_id = e.match_id AND dcr.seq = e.seq AND dcr.counts = 1
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'victim'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'damage'
    AND e.victim <> ''
    AND NOT is_bot_key(e.victim)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Damage by zone. A damage event counts for the damaged player (the victim's linkage, role victim)
-- when the damage_credit rule counts it. It is placed at the damaged player's position
-- (pos_x/pos_y/pos_z). The subject is the victim; the subject '' row is the all-players fold.`,
  he_thrown: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade_throw'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('HE Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- HE grenade thrown, by zone: the grenade throw (events kind grenade_throw) at the thrower's own
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
  he_det: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('HE Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- HE grenade detonated, by zone: the grenade event (events kind grenade) at its detonation
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
  flash_thrown: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade_throw'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Flashbang')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Flashbang thrown, by zone: the grenade throw (events kind grenade_throw) at the thrower's own
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
  flash_det: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Flashbang')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Flashbang detonated, by zone: the grenade event (events kind grenade) at its detonation
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
  smoke_thrown: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade_throw'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Smoke Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Smoke grenade thrown, by zone: the grenade throw (events kind grenade_throw) at the thrower's
-- own position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
  smoke_det: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Smoke Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Smoke grenade detonated, by zone: the grenade event (events kind grenade) at its detonation
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
  molotov_thrown: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade_throw'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Molotov', 'Incendiary Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Molotov or incendiary grenade thrown, by zone: the grenade throw (events kind grenade_throw) at
-- the thrower's own position, counted for the thrower's linkage (role attacker). The subject is
-- the thrower; the subject '' row is the all-players fold.`,
  molotov_det: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Molotov', 'Incendiary Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Molotov or incendiary grenade detonated, by zone: the grenade event (events kind grenade) at its
-- detonation position, counted for the thrower's linkage (role attacker). The subject is the
-- thrower; the subject '' row is the all-players fold.`,
  decoy_thrown: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade_throw'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Decoy Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Decoy grenade thrown, by zone: the grenade throw (events kind grenade_throw) at the thrower's
-- own position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
  decoy_det: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'grenade'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
    AND e.weapon IN ('Decoy Grenade')
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Decoy grenade detonated, by zone: the grenade event (events kind grenade) at its detonation
-- position, counted for the thrower's linkage (role attacker). The subject is the thrower; the
-- subject '' row is the all-players fold.`,
  kd: `WITH hk AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_x ELSE e.pos_x END AS x,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_y ELSE e.pos_y END AS y,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_z ELSE e.pos_z END AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_kill = 1
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'kill'
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
),
k AS (
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hk AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hk AS h GROUP BY h.dim
),
hd AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.victim AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_death = 1
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'victim'
    AND ez.zone_key IS NOT NULL
    AND e.kind = 'kill'
    AND e.victim <> ''
    AND NOT is_bot_key(e.victim)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
),
d AS (
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hd AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hd AS h GROUP BY h.dim
),
dims AS (SELECT subject_key, dim FROM k UNION SELECT subject_key, dim FROM d)
SELECT dims.subject_key AS subject_key, dims.dim AS dim,
  CASE WHEN COALESCE(k.value, 0) = 0 AND COALESCE(d.value, 0) = 0 THEN NULL
    ELSE 1.0 * COALESCE(k.value, 0) / MAX(COALESCE(d.value, 0), 1) END AS value
FROM dims
LEFT JOIN k ON k.subject_key = dims.subject_key AND k.dim = dims.dim
LEFT JOIN d ON d.subject_key = dims.subject_key AND d.dim = dims.dim
-- K/D by zone: the kills statement divided by the deaths statement, per player and zone, with a
-- death floor of one (kills / max(deaths, 1)); a pair with neither a kill nor a death is NULL. The
-- all-players row divides the all-players totals the same way.`,
  presence: `WITH hits AS (
  SELECT p.* FROM (
  SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_x ELSE e.pos_x END AS x,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_y ELSE e.pos_y END AS y,
    CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_z ELSE e.pos_z END AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'attacker'
    AND ez.zone_key IS NOT NULL
    AND 1 = 1
    AND e.attacker <> ''
    AND NOT is_bot_key(e.attacker)
  UNION ALL
  SELECT ez.match_id AS match_id, e.round AS round, e.victim AS subject_key,
    m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim,
    e.pos_x AS x,
    e.pos_y AS y,
    e.pos_z AS z
  FROM event_zones AS ez
  JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
  JOIN matches AS m ON m.id = ez.match_id
  WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
    AND ez.src = 'event'
    AND ez.role = 'victim'
    AND ez.zone_key IS NOT NULL
    AND 1 = 1
    AND e.victim <> ''
    AND NOT is_bot_key(e.victim)
  ) AS p
  WHERE p.x IS NOT NULL AND p.y IS NOT NULL
  AND (:round_from IS NULL OR p.round >= :round_from)
  AND (:round_to IS NULL OR p.round <= :round_to)
  AND (:steam_id IS NULL OR p.subject_key = :steam_id)
  AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
  AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
    WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
      AND json_extract(sr.value, '$[2]') = p.subject_key))
  AND ((:z_min IS NULL AND :z_max IS NULL)
    OR (p.z IS NULL AND :include_unknown_z = 1)
    OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))
)
SELECT h.subject_key AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.subject_key, h.dim
UNION ALL
SELECT '' AS subject_key, h.dim AS dim, COUNT(*) AS value FROM hits AS h GROUP BY h.dim
-- Presence by zone: every linked event a player is party to (attacker or victim linkage), counted
-- per player and zone. Presence has no event population of its own (the raster is a sampled grid),
-- so this is the recorded-events footprint the linkages hold. The subject '' row is the all-
-- players fold.`,
};

// The built-in kinds' definitions as the sideloaded read takes them.
const HEAT_BUILTIN_CONFIG = {
  kills: { sql: HEAT_BUILTIN_SQL.kills },
  deaths: { sql: HEAT_BUILTIN_SQL.deaths },
  damage: { sql: HEAT_BUILTIN_SQL.damage },
  he_thrown: { sql: HEAT_BUILTIN_SQL.he_thrown, requiresCurrent: 'grenade' },
  he_det: { sql: HEAT_BUILTIN_SQL.he_det, requiresCurrent: 'grenade' },
  flash_thrown: { sql: HEAT_BUILTIN_SQL.flash_thrown, requiresCurrent: 'grenade' },
  flash_det: { sql: HEAT_BUILTIN_SQL.flash_det, requiresCurrent: 'grenade' },
  smoke_thrown: { sql: HEAT_BUILTIN_SQL.smoke_thrown, requiresCurrent: 'grenade' },
  smoke_det: { sql: HEAT_BUILTIN_SQL.smoke_det, requiresCurrent: 'grenade' },
  molotov_thrown: { sql: HEAT_BUILTIN_SQL.molotov_thrown, requiresCurrent: 'grenade' },
  molotov_det: { sql: HEAT_BUILTIN_SQL.molotov_det, requiresCurrent: 'grenade' },
  decoy_thrown: { sql: HEAT_BUILTIN_SQL.decoy_thrown, requiresCurrent: 'grenade' },
  decoy_det: { sql: HEAT_BUILTIN_SQL.decoy_det, requiresCurrent: 'grenade' },
  kd: {
    sql: HEAT_BUILTIN_SQL.kills,
    negativeSql: HEAT_BUILTIN_SQL.deaths,
    positiveLabel: 'Kills',
    negativeLabel: 'Deaths',
  },
};

// builtinDef — the definition a built-in kind's raster is read with, or null when the kind still
// reads through its own Go entry point.
export function builtinDef(kind) {
  return Object.hasOwn(HEAT_BUILTIN_CONFIG, kind) ? sideloadDef({ kind: 'heatmap', ...HEAT_BUILTIN_CONFIG[kind] }) : null;
}

// sideloadControls — the selector view of a list of configs: one group of their ids under
// groupLabel, and the label of each id. A list with no configs adds no group.
export function sideloadControls(configs, groupLabel) {
  const labels = {};
  for (const k of configs) labels[sideloadId(k.id)] = k.label;
  const groups = configs.length ? [{ label: groupLabel, kinds: configs.map((k) => sideloadId(k.id)) }] : [];
  return { groups, labels };
}
