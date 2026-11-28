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

// aimCrosshairCTE is the crosshair angle at each engaged encounter's sighting tick (the
// window sample at e.start_tick), as ca(eid, a). Used by the median and spread rows.
var aimCrosshairCTE = "ca AS (SELECT e.id AS eid, " + aimAngleExpr + " AS a FROM encounters AS e JOIN matches AS m ON m.id = e.match_id JOIN encounter_windows AS w ON w.id = e.window_id JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = e.start_tick WHERE e.shooter = :steam_id AND e.shooter <> '' AND " + aimEngagedSQL + ")"

// aimHitsCTE is the shooter's counted weapon hits (damage rows, not utility, not team
// damage) as hx(match_id, tick, hitgroup). Accuracy, head accuracy and spray accuracy
// all fold it.
var aimHitsCTE = "hx AS (SELECT e.match_id AS match_id, e.tick AS tick, e.hitgroup AS hitgroup FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.attacker = :steam_id AND e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN (" + utilityWeaponsSQL + ") AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side))"

// aimShotsCTE is the shooter's fired weapon shots, grenade throws excluded, as sx.
var aimShotsCTE = "sx AS (SELECT e.match_id AS match_id, e.round AS round, e.seq AS seq, e.tick AS tick, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE e.attacker = :steam_id AND e.kind = 'weapon_fire' AND e.post_match = 0 AND e.weapon NOT IN (" + utilityWeaponsSQL + "))"

// aimBurstCTEs turns sx into the bursts sb(match_id, round, tick, seq): a run of at least
// BURST_MIN_SHOTS consecutive shots in one round whose neighbours are closer than BURST_GAP_MS.
var aimBurstCTEs = "gx AS (SELECT match_id, round, tick, seq, tr, CASE WHEN LAG(tick) OVER (PARTITION BY match_id, round ORDER BY tick, seq) IS NULL OR tick - LAG(tick) OVER (PARTITION BY match_id, round ORDER BY tick, seq) >= {{CONST:BURST_GAP_MS}} * COALESCE(NULLIF(tr, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0 THEN 1 ELSE 0 END AS nr FROM sx), " +
	"rx AS (SELECT match_id, round, tick, seq, SUM(nr) OVER (PARTITION BY match_id, round ORDER BY tick, seq) AS rid FROM gx), " +
	"bx AS (SELECT match_id, round, tick, seq, COUNT(*) OVER (PARTITION BY match_id, round, rid) AS n FROM rx), " +
	"sb AS (SELECT match_id, round, tick, seq FROM bx WHERE n >= {{CONST:BURST_MIN_SHOTS}})"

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
}

// spliceAimFragments is called by spliceFragments (schema.go) after the shared list.
func spliceAimFragments(seed string) string {
	for _, f := range aimFragments {
		seed = strings.ReplaceAll(seed, f.placeholder, sqlLiteral(f.sql))
	}
	return seed
}
