package store

import "strings"

// Aim metrics (DESIGN.md 4.8) share three SQL pieces, each written once here and
// spliced into the seed text through schemaFragments.
//
// aimAngleExpr is the angle in degrees between the shooter's view direction and the
// vector from the shooter's eye to the enemy's eye (the canonical aim point, the head).
// It reads one window sample (alias s), its window (alias w) and its encounter (alias
// e). The shooter is p1 when w.p1 = e.shooter. The view direction follows the Source
// convention: yaw is the heading in the horizontal plane and pitch is positive when
// looking down, so forward = (cos p cos y, cos p sin y, -sin p). Sign and units are
// NOT yet verified against a real demo (owner note 2026-11-28): crosshair metrics
// inherit that caveat.
var aimAngleExpr = buildAimAngle()

func buildAimAngle() string {
	side := "w.p1 = e.shooter"
	pick := func(p1, p2 string) string { return "CASE WHEN " + side + " THEN " + p1 + " ELSE " + p2 + " END" }
	me := func(axis string) string { return pick("s.p1_eye_"+axis, "s.p2_eye_"+axis) }
	en := func(axis string) string { return pick("s.p2_eye_"+axis, "s.p1_eye_"+axis) }
	pitch := "(" + pick("s.p1_pitch", "s.p2_pitch") + " * pi() / 180.0)"
	yaw := "(" + pick("s.p1_yaw", "s.p2_yaw") + " * pi() / 180.0)"
	vx := "(" + en("x") + " - " + me("x") + ")"
	vy := "(" + en("y") + " - " + me("y") + ")"
	vz := "(" + en("z") + " - " + me("z") + ")"
	dot := "(cos(" + pitch + ") * cos(" + yaw + ") * " + vx + " + cos(" + pitch + ") * sin(" + yaw + ") * " + vy + " - sin(" + pitch + ") * " + vz + ")"
	norm := "sqrt(" + vx + " * " + vx + " + " + vy + " * " + vy + " + " + vz + " * " + vz + ")"
	return "degrees(acos(MAX(-1.0, MIN(1.0, " + dot + " / NULLIF(" + norm + ", 0)))))"
}

// aimEngagedSQL is the engagement rule (DESIGN.md 4.8): the player damaged the enemy, or
// fired, within AIM_ENGAGE_WINDOW_MS of the sighting (the encounter start). Aliases: e =
// the encounter, m = its match (for the tick rate). Used as a predicate.
var aimEngagedSQL = "(EXISTS (SELECT 1 FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.start_tick + {{CONST:AIM_ENGAGE_WINDOW_MS}} * COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0) OR EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.tick <= e.start_tick + {{CONST:AIM_ENGAGE_WINDOW_MS}} * COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0))"

// The CTE builders below take a select prefix (sel, which adds the subject column sh for
// the match rows) and a scope predicate (scope). The profile rows pass the one player
// (:steam_id) and no prefix; the match rows pass the match (:match_id) and sh. The counting
// rule is the same string in both, so a profile row and its match twin count alike.

// aimCrosshairBody is the crosshair angle at each engaged encounter's sighting tick (the
// window sample at e.start_tick), as ca(eid, a) (plus sh for the match rows).
func aimCrosshairBody(sel, scope string) string {
	return "ca AS (SELECT e.id AS eid, " + sel + aimAngleExpr + " AS a FROM encounters AS e JOIN matches AS m ON m.id = e.match_id JOIN encounter_windows AS w ON w.id = e.window_id JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = e.start_tick WHERE " + scope + "e.shooter <> '' AND " + aimEngagedSQL + ")"
}

// aimProfileScope is the scope predicate of every PROFILE aim CTE: the one player, over
// their READY matches only (readyMatchCond). The profile rows pool a player's whole
// history, so without it a match that left the ready pool (a failed reprocess, a restart
// repair) would still count here while map_matches and the compute pool exclude it. The
// match twins scope by :match_id instead and never need it: the gate computes a match
// unit only for a ready match (IsReadyMatch).
func aimProfileScope(idCol string) string {
	return idCol + " = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE " + readyMatchCond + ") AND "
}

// aimCrosshairCTE is the profile crosshair CTE. Used by the median and spread rows.
var aimCrosshairCTE = aimCrosshairBody("", aimProfileScope("e.shooter"))

// aimCrosshairCTEMatch is the match crosshair CTE: ca(eid, sh, a), every shooter of the match.
var aimCrosshairCTEMatch = aimCrosshairBody("e.shooter AS sh, ", "e.match_id = :match_id AND ")

// aimHitRule is the counted-hit rule: a damage row, not utility, not team damage.
var aimHitRule = "e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN (" + utilityWeaponsSQL + ") AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)"

// aimShotFiredSQL is the damage-to-shot join: a counted hit belongs to the weapon_fire row of
// the same shooter, round, tick and weapon (one trigger pull). A shotgun shot writes one
// player_hurt per pellet, all carrying that shot's tick, so the pellets share one fire row.
// EXISTS, not a join, so a shot is never multiplied by its pellet rows.
const aimShotFiredSQL = "EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon)"

// aimHitsBody is the shooter's SHOTS with at least one counted hit, as hx(match_id, tick,
// weapon, head), plus sh for the match rows. One row per shot (grouped by shooter, round,
// tick, weapon), so a pellet adds no count: head is 1 when any of the shot's hits is to the
// head. Accuracy, head accuracy and spray accuracy all fold it; the hit rule is aimHitRule.
func aimHitsBody(sel, scope string) string {
	return "hx AS (SELECT " + sel + "e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE " + scope + aimHitRule + " AND " + aimShotFiredSQL + " GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon)"
}

// aimHitsCTE is the profile hit CTE; aimHitsCTEMatch is the match one.
var aimHitsCTE = aimHitsBody("", aimProfileScope("e.attacker"))
var aimHitsCTEMatch = aimHitsBody("e.attacker AS sh, ", "e.match_id = :match_id AND ")

// aimShotRule is the fired-shot rule: a weapon_fire row, grenade throws excluded.
var aimShotRule = "e.kind = 'weapon_fire' AND e.post_match = 0 AND e.weapon NOT IN (" + utilityWeaponsSQL + ")"

// aimShotsBody is the shooter's fired weapon shots as sx, plus sh for the match rows.
func aimShotsBody(sel, scope string) string {
	return "sx AS (SELECT " + sel + "e.match_id AS match_id, e.round AS round, e.seq AS seq, e.tick AS tick, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE " + scope + aimShotRule + ")"
}

// aimShotsCTE is the profile shot CTE; aimShotsCTEMatch is the match one.
var aimShotsCTE = aimShotsBody("", aimProfileScope("e.attacker"))
var aimShotsCTEMatch = aimShotsBody("e.attacker AS sh, ", "e.match_id = :match_id AND ")

// aimBurstBody turns sx into the bursts sb(match_id, round, tick, seq): a run of at least
// BURST_MIN_SHOTS consecutive shots in one round whose neighbours are closer than
// BURST_GAP_MS. key is "" for the profile (one shooter) and "sh" for the match rows, which
// partition the run by shooter as well and carry sh through to sb.
func aimBurstBody(key string) string {
	k := ""
	if key != "" {
		k = key + ", "
	}
	return "gx AS (SELECT " + k + "match_id, round, tick, seq, tr, CASE WHEN LAG(tick) OVER (PARTITION BY " + k + "match_id, round ORDER BY tick, seq) IS NULL OR tick - LAG(tick) OVER (PARTITION BY " + k + "match_id, round ORDER BY tick, seq) >= {{CONST:BURST_GAP_MS}} * COALESCE(NULLIF(tr, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0 THEN 1 ELSE 0 END AS nr FROM sx), " +
		"rx AS (SELECT " + k + "match_id, round, tick, seq, SUM(nr) OVER (PARTITION BY " + k + "match_id, round ORDER BY tick, seq) AS rid FROM gx), " +
		"bx AS (SELECT " + k + "match_id, round, tick, seq, COUNT(*) OVER (PARTITION BY " + k + "match_id, round, rid) AS n FROM rx), " +
		"sb AS (SELECT " + k + "match_id, round, tick, seq FROM bx WHERE n >= {{CONST:BURST_MIN_SHOTS}})"
}

// aimBurstCTEs is the profile burst chain; aimBurstCTEsMatch is the match one.
var aimBurstCTEs = aimBurstBody("")
var aimBurstCTEsMatch = aimBurstBody("sh")

// aimSpottedCover is the spotted rule: an encounter of the same shooter, match and round
// covers the event's tick. EXISTS, not a join, so overlapping encounters count an event once.
const aimSpottedCover = "EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = e.match_id AND en.round = e.round AND en.shooter = e.attacker AND e.tick BETWEEN en.start_tick AND en.end_tick)"

// aimSpottedHitsBody is the shots inside encounter windows with at least one counted hit, as
// sph(match_id, tick, weapon, head), plus sh for the match rows. One row per shot, as in
// aimHitsBody. The hit rule is aimHitRule.
func aimSpottedHitsBody(sel, scope string) string {
	return "sph AS (SELECT " + sel + "e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE " + scope + aimHitRule + " AND " + aimSpottedCover + " AND " + aimShotFiredSQL + " GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon)"
}

// aimSpottedShotsBody is the fired shots inside encounter windows as sps(match_id), plus sh
// for the match rows. The shot rule is aimShotRule.
func aimSpottedShotsBody(sel, scope string) string {
	return "sps AS (SELECT " + sel + "e.match_id AS match_id FROM events AS e WHERE " + scope + aimShotRule + " AND " + aimSpottedCover + ")"
}

// Profile and match twins of the spotted CTEs (the scope is the shooter, never the enemy).
var aimSpottedHitsCTE = aimSpottedHitsBody("", aimProfileScope("e.attacker"))
var aimSpottedShotsCTE = aimSpottedShotsBody("", aimProfileScope("e.attacker"))
var aimSpottedHitsCTEMatch = aimSpottedHitsBody("e.attacker AS sh, ", "e.match_id = :match_id AND ")
var aimSpottedShotsCTEMatch = aimSpottedShotsBody("e.attacker AS sh, ", "e.match_id = :match_id AND ")

// aimFragments are spliced by schemaFragments. They hold SQL text only: the macros they
// contain ({{SIDE_JOIN}}, {{CONST:...}}) expand with the rest of the seed.
var aimFragments = []struct {
	placeholder string
	sql         string
}{
	{"{{AIM_ANGLE}}", aimAngleExpr},
	{"{{AIM_ENGAGED}}", aimEngagedSQL},
	{"{{AIM_CROSSHAIR_CTE}}", aimCrosshairCTE},
	{"{{AIM_HITS_CTE}}", aimHitsCTE},
	{"{{AIM_SHOTS_CTE}}", aimShotsCTE},
	{"{{AIM_BURST_CTES}}", aimBurstCTEs},
	{"{{AIM_CROSSHAIR_CTE_MATCH}}", aimCrosshairCTEMatch},
	{"{{AIM_HITS_CTE_MATCH}}", aimHitsCTEMatch},
	{"{{AIM_SHOTS_CTE_MATCH}}", aimShotsCTEMatch},
	{"{{AIM_BURST_CTES_MATCH}}", aimBurstCTEsMatch},
	{"{{AIM_SPOTTED_HITS_CTE}}", aimSpottedHitsCTE},
	{"{{AIM_SPOTTED_SHOTS_CTE}}", aimSpottedShotsCTE},
	{"{{AIM_SPOTTED_HITS_CTE_MATCH}}", aimSpottedHitsCTEMatch},
	{"{{AIM_SPOTTED_SHOTS_CTE_MATCH}}", aimSpottedShotsCTEMatch},
}

// spliceAimFragments is called by spliceFragments (schema.go) after the shared list.
func spliceAimFragments(seed string) string {
	for _, f := range aimFragments {
		seed = strings.ReplaceAll(seed, f.placeholder, sqlLiteral(f.sql))
	}
	return seed
}
