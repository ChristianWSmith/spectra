package store

// Zone-grain builtin metrics: the heatmap kinds (frontend lib/heatkinds.js,
// mirrored by main's grenadeHeatmapKinds) as stored statistics over a map's
// zones — the owner's "minimal set of metrics that reproduces the applicable
// heatmap kinds, but for zones".
//
// Three scopes, ONE population:
//
//   - MATCH ({{ZONE_COUNT:kind}}) reads the zone-event linkages (event_zones)
//     directly — the only seed family that table reads. Placement is
//     precomputed at analyze time (analytics.ZoneLinks), so no seed carries
//     geometry: a zone seed reads a linkage, never a hull.
//   - CAREER ({{DIM_SUM:match_zone_…}}) and MAP ({{MAP_DIM_SUM:match_zone_…}})
//     pool the stored match-grain values through metric('…'), per AGENTS
//     "career/profile metrics are ratio of sums". They never read event_zones,
//     so they stay clear of the match-bound-only linkage refresh seam: the
//     read gate makes every upstream match unit fresh before the pool runs.
//
// The all-players aggregates ({{ZONE_TOTAL:kind}} for a match's own rows,
// {{MAP_DIM_SUM:match_zone_all_…}} for a map's pool of them) fold the SAME
// guarded population the per-player columns show — the player leaves the
// grouping, the {{HUMAN:…}} guard stays — so the total is the sum of those
// columns (the owner's ruling: "Humans only — sum the columns you'd have
// shown"). The map pool needs no subject fold of its own: its match-grain
// inputs already carry subject_key = '', and mapDimSumText's GROUP BY
// r.subject_key, r.dim keeps that one row.
//
// The k/d seeds compose the pool macros with {{KD_FOLD}}, the retired zone
// K/D shape (kills ÷ max(deaths, 1), NULL when both are 0).
//
// The kind→population table below is the SQL twin of main's heatmap admit
// rule (eventSample): kills plot the attacker, deaths and damage the victim,
// both grenade flavors the thrower. "presence" has no event population at
// all (its raster is a sampled sidecar grid), so its zone metric counts the
// player's recorded events — the honest footprint the linkages carry, never
// a dwell number the data does not hold.

import (
	"regexp"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// zoneKindSpec binds one heat kind to its zone-count population: the
// events.kind the rows come from, the weapons the kind accepts (the
// models.UtilityWeaponKind projection — pinned to the canonical set by
// TestZoneCountKindsMatchCanonicalUtilitySet), the event_zones role the
// linkage carries, and the events column whose steam id keys the row.
type zoneKindSpec struct {
	eventKind string
	weapons   []string // empty = every event of eventKind
	role      string
	subject   string
	// gate is the credit join of the kind (kill_credit / damage_credit), so a
	// zone count agrees with the scoreboard's kills, deaths and damage ("" = none).
	gate string
}

// The credit gates of the zone counts: the same kill_credit and damage_credit
// predicates the scoreboard reads (counts_as_kill, counts_as_death, counts).
const (
	zoneGateKill   = " JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_kill = 1"
	zoneGateDeath  = " JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_death = 1"
	zoneGateDamage = " JOIN damage_credit AS dcr ON dcr.match_id = e.match_id AND dcr.seq = e.seq AND dcr.counts = 1"
)

// zoneGateJoin is the credit join of a ZoneKindPopulation.Gate name ("" = no join).
func zoneGateJoin(gate string) string {
	switch gate {
	case "kill":
		return zoneGateKill
	case "death":
		return zoneGateDeath
	case "damage":
		return zoneGateDamage
	}
	return ""
}

// zoneCountKinds is THE kind → population table of the match-grain zone
// counts. The grenade ids are "<util>_<flavor>" exactly as heatkinds.js
// spells them; "<util>_thrown" reads grenade_throw (the throw origin) and
// "<util>_det" reads grenade (the blast), both keyed by the thrower — the
// same population main's grenadeHeatmapKinds rasters.
var zoneCountKinds = map[string]zoneKindSpec{
	"kills":  {eventKind: models.EventKill, role: "attacker", subject: "e.attacker", gate: zoneGateKill},
	"deaths": {eventKind: models.EventKill, role: "victim", subject: "e.victim", gate: zoneGateDeath},
	"damage": {eventKind: models.EventDamage, role: "victim", subject: "e.victim", gate: zoneGateDamage},

	"he_thrown":      {eventKind: models.EventGrenadeThrow, weapons: []string{"HE Grenade"}, role: "attacker", subject: "e.attacker"},
	"he_det":         {eventKind: models.EventGrenade, weapons: []string{"HE Grenade"}, role: "attacker", subject: "e.attacker"},
	"flash_thrown":   {eventKind: models.EventGrenadeThrow, weapons: []string{"Flashbang"}, role: "attacker", subject: "e.attacker"},
	"flash_det":      {eventKind: models.EventGrenade, weapons: []string{"Flashbang"}, role: "attacker", subject: "e.attacker"},
	"smoke_thrown":   {eventKind: models.EventGrenadeThrow, weapons: []string{"Smoke Grenade"}, role: "attacker", subject: "e.attacker"},
	"smoke_det":      {eventKind: models.EventGrenade, weapons: []string{"Smoke Grenade"}, role: "attacker", subject: "e.attacker"},
	"molotov_thrown": {eventKind: models.EventGrenadeThrow, weapons: []string{"Molotov", "Incendiary Grenade"}, role: "attacker", subject: "e.attacker"},
	"molotov_det":    {eventKind: models.EventGrenade, weapons: []string{"Molotov", "Incendiary Grenade"}, role: "attacker", subject: "e.attacker"},
	"decoy_thrown":   {eventKind: models.EventGrenadeThrow, weapons: []string{"Decoy Grenade"}, role: "attacker", subject: "e.attacker"},
	"decoy_det":      {eventKind: models.EventGrenade, weapons: []string{"Decoy Grenade"}, role: "attacker", subject: "e.attacker"},
}

// ZoneKindPopulation is the exported read of one zone kind's row
// population — the table above, spelled for the zone-value bindings
// (package main's zone values read), so a binding's admit rule and the
// stored seed share ONE kind table instead of a second kind vocabulary.
// EventKind/Weapons/Role are the seed's own predicates (zoneCountBody);
// the two empty shapes are presence's, whose population is every zoned
// linkage of both party roles (zonePresenceCountText — no event-kind and
// no weapon filter). "kd" is not a member: it composes the kills and
// deaths reads (zoneKDFoldText) and has no population of its own.
// DATA-BOUNDARY-EXCEPTION-5 — Zone-value reads re-derive, server-side, the same guarded population the stored match_zone_* metrics read — a stored metric cannot answer HeatmapFilter predicates; declared in PRODUCT.md rule 1 (Where a number may be computed).
type ZoneKindPopulation struct {
	EventKind string   // events.kind the rows come from ("" = every kind)
	Weapons   []string // the weapons the kind accepts (empty = every weapon)
	Role      string   // the event_zones role ("" = both party roles)
	// Gate is the credit gate the population carries, the same one the zone count
	// metrics join: "kill" (kill_credit.counts_as_kill), "death" (kill_credit.counts_as_death),
	// "damage" (damage_credit.counts), or "" for none (grenades, presence).
	Gate string
}

// zoneGateName is the ZoneKindPopulation.Gate name of a zoneKindSpec gate join ("" = none).
func zoneGateName(gate string) string {
	switch gate {
	case zoneGateKill:
		return "kill"
	case zoneGateDeath:
		return "death"
	case zoneGateDamage:
		return "damage"
	}
	return ""
}

// ZoneKindPopulationFor returns the population of one zone kind — presence
// (the no-filter shape) or a zoneCountKinds member. ok is false for any
// other string, kd included (the caller composes it).
func ZoneKindPopulationFor(kind string) (ZoneKindPopulation, bool) {
	if kind == "presence" {
		return ZoneKindPopulation{}, true
	}
	s, ok := zoneCountKinds[kind]
	if !ok {
		return ZoneKindPopulation{}, false
	}
	return ZoneKindPopulation{EventKind: s.eventKind, Weapons: s.weapons, Role: s.role, Gate: zoneGateName(s.gate)}, true
}

// zoneCountText is {{ZONE_COUNT:kind}}'s body: one match's zone count for
// one heat kind, addressed per player and partitioned by the zone's dim —
// "<map>|<zone_key>", the owner's ruling: a label alone is not unique
// within a set (names repeat freely) and not unique across maps ("Bomb
// Site A" on two maps must not fold into one row), so the dim carries the
// match's map and the zone's position in the effective set. An unlinked or
// unzoned event has no row (a zone the set does not name is the honest
// unknown, never a dim the panel would show).
func zoneCountText(kind string) (string, bool) {
	if kind == "presence" {
		return zonePresenceCountText(false), true
	}
	s, ok := zoneCountKinds[kind]
	if !ok {
		return "", false
	}
	return "SELECT " + s.subject + " AS subject_key, " + zoneDimExpr + " AS dim, COUNT(*) AS value" +
		zoneCountBody(s) + " GROUP BY " + s.subject + ", " + zoneDimExpr, true
}

// zoneTotalText is {{ZONE_TOTAL:kind}}'s body: the SAME population and the
// same humans-only guard as {{ZONE_COUNT:kind}}, with the player dropped
// from the grouping — one row per zone for every player the per-player
// columns showed, so the total equals the sum of those columns (the
// owner's ruling: "Humans only — sum the columns you'd have shown"). The
// subject key is the empty string: an all-players row addresses no player,
// and the dim stays the same "<map>|<zone_key>" the three scopes line up
// on. An unknown kind is left in the text, exactly like zoneCountText, so
// the expansion reports an unknown macro instead of seeding a statement
// the kind table does not define.
func zoneTotalText(kind string) (string, bool) {
	if kind == "presence" {
		return zonePresenceCountText(true), true
	}
	s, ok := zoneCountKinds[kind]
	if !ok {
		return "", false
	}
	return "SELECT '''' AS subject_key, " + zoneDimExpr + " AS dim, COUNT(*) AS value" +
		zoneCountBody(s) + " GROUP BY " + zoneDimExpr, true
}

// zoneCountBody is the FROM/WHERE half every event-shaped zone count
// shares: the linkage read, the role and kind predicates, the weapon
// filter when the kind has one, and the humans-only guard on the kind's
// subject column. Seed-literal escaping: ” is '.
func zoneCountBody(s zoneKindSpec) string {
	var b strings.Builder
	b.WriteString(" FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq" +
		" JOIN matches AS m ON m.id = ez.match_id" + s.gate +
		" WHERE ez.match_id = :match_id AND ez.src = ''event'' AND ez.role = ''" + s.role + "''" +
		" AND e.kind = ''" + s.eventKind + "''")
	if len(s.weapons) > 0 {
		b.WriteString(" AND e.weapon IN (")
		for i, w := range s.weapons {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString("''" + w + "''")
		}
		b.WriteString(")")
	}
	b.WriteString(" AND ez.zone_key IS NOT NULL AND {{HUMAN:" + s.subject + "}}")
	return b.String()
}

// zoneDimExpr is the dim EVERY zone seed partitions by: "<map>|<zone_key>"
// (the owner's ruling — a label is neither unique within a set nor across
// maps, so "Bomb Site A" on de_mirage and on de_nuke must never fold into
// one row). The map is the match's own (matches.map, joined — never a
// :map_name bind, which would change the metric's scope kind), the key the
// zone's position in the effective set. The career and map pools inherit
// the string unchanged through GROUP BY dim, so the three scopes line up by
// construction. Seed-literal escaping: ” is '.
const zoneDimExpr = "m.map || ''|'' || CAST(ez.zone_key AS TEXT)"

// zonePresenceCountText is {{ZONE_COUNT:presence}}'s and
// {{ZONE_TOTAL:presence}}'s body. Presence has no event population to
// read (its heatmap raster is a sampled sidecar grid, which SQL cannot
// address), so the zone footprint counts the player's own recorded
// events — every linked row they are party to, at the zone that party
// sits in — never a dwell number the linkages do not hold. total drops
// the party from the grouping (one all-players row per zone) over the
// same guarded population.
func zonePresenceCountText(total bool) string {
	const cte = "WITH p AS (" +
		"SELECT " + zoneDimExpr + " AS dim, e.attacker AS party FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id" +
		" WHERE ez.match_id = :match_id AND ez.src = ''event'' AND ez.role = ''attacker'' AND ez.zone_key IS NOT NULL AND {{HUMAN:e.attacker}}" +
		" UNION ALL" +
		" SELECT " + zoneDimExpr + " AS dim, e.victim AS party FROM event_zones AS ez JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq JOIN matches AS m ON m.id = ez.match_id" +
		" WHERE ez.match_id = :match_id AND ez.src = ''event'' AND ez.role = ''victim'' AND ez.zone_key IS NOT NULL AND {{HUMAN:e.victim}}" +
		")"
	if total {
		return cte + " SELECT '''' AS subject_key, p.dim AS dim, COUNT(*) AS value FROM p GROUP BY p.dim"
	}
	return cte + " SELECT p.party AS subject_key, p.dim AS dim, COUNT(*) AS value FROM p GROUP BY p.party, p.dim"
}

// mapDimSumText is {{MAP_DIM_SUM:name}}'s body: one map's pool of a
// match-grain metric, per player and per zone — the guarded sum the career
// pool uses ({{DIM_SUM}}), kept per subject because a map's rows still
// address a player. :map_name is the statement's own scope bind; the
// reference itself resolves to that map's matches' rows.
func mapDimSumText(name string) string {
	return "SELECT r.subject_key AS subject_key, r.dim AS dim, " + guardedSumSQL +
		" AS value FROM " + metricSeedRef(name) + " AS r" +
		" WHERE :map_name <> '''' GROUP BY r.subject_key, r.dim"
}

// zoneKDFoldText is {{KD_FOLD}}: the retired zone K/D shape over the k and
// d CTEs (each yielding subject_key, dim, value) — kills ÷ deaths with the
// death floor of one, NULL only when neither side has a value.
const zoneKDFoldText = ", dims AS (SELECT subject_key, dim FROM k UNION SELECT subject_key, dim FROM d)" +
	" SELECT dims.subject_key AS subject_key, dims.dim AS dim," +
	" CASE WHEN COALESCE(k.value, 0) = 0 AND COALESCE(d.value, 0) = 0 THEN NULL" +
	" ELSE 1.0 * COALESCE(k.value, 0) / MAX(COALESCE(d.value, 0), 1) END AS value" +
	" FROM dims" +
	" LEFT JOIN k ON k.subject_key = dims.subject_key AND k.dim = dims.dim" +
	" LEFT JOIN d ON d.subject_key = dims.subject_key AND d.dim = dims.dim"

// The zone seed macros. An unknown {{ZONE_COUNT:…}} or {{ZONE_TOTAL:…}}
// kind is left in the text, so ExpandMetricMacros reports it as an unknown
// macro rather than silently seeding a statement the kind table does not
// define.
var (
	zoneCountMacro = regexp.MustCompile(`\{\{ZONE_COUNT:(\w+)\}\}`)
	zoneTotalMacro = regexp.MustCompile(`\{\{ZONE_TOTAL:(\w+)\}\}`)
	mapDimSumMacro = regexp.MustCompile(`\{\{MAP_DIM_SUM:(\w+)\}\}`)
	kdFoldMacro    = regexp.MustCompile(`\{\{KD_FOLD\}\}`)
)

// expandZoneMacros applies the zone seed macros. It runs FIRST in
// seedMacroPasses so the {{HUMAN:…}} placeholders inside a zone body reach
// the later passes (expandRowMacros owns them).
func expandZoneMacros(seed string) string {
	seed = expandMacro(seed, zoneCountMacro, func(g []string) string {
		if text, ok := zoneCountText(g[1]); ok {
			return text
		}
		return g[0]
	})
	seed = expandMacro(seed, zoneTotalMacro, func(g []string) string {
		if text, ok := zoneTotalText(g[1]); ok {
			return text
		}
		return g[0]
	})
	seed = expandMacro(seed, mapDimSumMacro, func(g []string) string {
		return mapDimSumText(g[1])
	})
	return expandMacro(seed, kdFoldMacro, func([]string) string {
		return zoneKDFoldText
	})
}
