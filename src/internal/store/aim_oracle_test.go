package store

// The aim seed oracle (test only): the seeds as they stood before the AimFacts / AimRules
// rewrite, copied verbatim from git (schema.sql and aim_sql.go at 6f8d498d), with the
// fragment functions renamed oracleAim*. TestAimSeedsMatchTheOldOracle runs each old seed and
// its rewritten twin on the same fixture and asserts equal rows, so the move is value-neutral.

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// Aim metrics (DESIGN.md 4.8) share three SQL pieces, each written once here and
// spliced into the seed text through schemaFragments.
//
// oracleAimAngleExpr is the angle in degrees between the shooter's view direction and the
// vector from the shooter's eye to the enemy's eye (the canonical oracleAim point, the head).
// It reads one window sample (alias s), its window (alias w) and its encounter (alias
// e). The shooter is p1 when w.p1 = e.shooter. The view direction follows the Source
// convention: yaw is the heading in the horizontal plane and pitch is positive when
// looking down, so forward = (cos p cos y, cos p sin y, -sin p). Sign and units are
// NOT yet verified against a real demo (owner note 2026-11-28): crosshair metrics
// inherit that caveat.
var oracleAimAngleExpr = buildOracleAimAngle()

func buildOracleAimAngle() string {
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

// oracleAimEngagedSQL is the engagement rule (DESIGN.md 4.8): the player damaged the enemy, or
// fired, within AIM_ENGAGE_WINDOW_MS of the sighting (the encounter start). Aliases: e =
// the encounter, m = its match (for the tick rate). Used as a predicate.
var oracleAimEngagedSQL = "(EXISTS (SELECT 1 FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.start_tick + {{CONST:AIM_ENGAGE_WINDOW_MS}} * COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0) OR EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.tick <= e.start_tick + {{CONST:AIM_ENGAGE_WINDOW_MS}} * COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0))"

// The CTE builders below take a select prefix (sel, which adds the subject column sh for
// the match rows) and a scope predicate (scope). The profile rows pass the one player
// (:steam_id) and no prefix; the match rows pass the match (:match_id) and sh. The counting
// rule is the same string in both, so a profile row and its match twin count alike.

// oracleAimCrosshairBody is the crosshair angle at each engaged encounter's sighting tick (the
// window sample at e.start_tick), as ca(eid, a) (plus sh for the match rows).
func oracleAimCrosshairBody(sel, scope string) string {
	return "ca AS (SELECT e.id AS eid, " + sel + oracleAimAngleExpr + " AS a FROM encounters AS e JOIN matches AS m ON m.id = e.match_id JOIN encounter_windows AS w ON w.id = e.window_id JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = e.start_tick WHERE " + scope + "e.shooter <> '' AND " + oracleAimEngagedSQL + ")"
}

// oracleAimProfileScope is the scope predicate of every PROFILE oracleAim CTE: the one player, over
// their READY matches only (readyMatchCond). The profile rows pool a player's whole
// history, so without it a match that left the ready pool (a failed reprocess, a restart
// repair) would still count here while map_matches and the compute pool exclude it. The
// match twins scope by :match_id instead and never need it: the gate computes a match
// unit only for a ready match (IsReadyMatch).
func oracleAimProfileScope(idCol string) string {
	return idCol + " = :steam_id AND e.match_id IN (SELECT id FROM matches WHERE " + readyMatchCond + ") AND "
}

// oracleAimCrosshairCTE is the profile crosshair CTE. Used by the median and spread rows.
var oracleAimCrosshairCTE = oracleAimCrosshairBody("", oracleAimProfileScope("e.shooter"))

// oracleAimCrosshairCTEMatch is the match crosshair CTE: ca(eid, sh, a), every shooter of the match.
var oracleAimCrosshairCTEMatch = oracleAimCrosshairBody("e.shooter AS sh, ", "e.match_id = :match_id AND ")

// oracleAimHitRule is the counted-hit rule: a damage row, not utility, not team damage.
var oracleAimHitRule = "e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN (" + utilityWeaponsSQL + ") AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)"

// oracleAimShotFiredSQL is the damage-to-shot join: a counted hit belongs to the weapon_fire row of
// the same shooter, round, tick and weapon (one trigger pull). A shotgun shot writes one
// player_hurt per pellet, all carrying that shot's tick, so the pellets share one fire row.
// EXISTS, not a join, so a shot is never multiplied by its pellet rows.
const oracleAimShotFiredSQL = "EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon)"

// oracleAimHitsBody is the shooter's SHOTS with at least one counted hit, as hx(match_id, tick,
// weapon, head), plus sh for the match rows. One row per shot (grouped by shooter, round,
// tick, weapon), so a pellet adds no count: head is 1 when any of the shot's hits is to the
// head. Accuracy, head accuracy and spray accuracy all fold it; the hit rule is oracleAimHitRule.
func oracleAimHitsBody(sel, scope string) string {
	return "hx AS (SELECT " + sel + "e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE " + scope + oracleAimHitRule + " AND " + oracleAimShotFiredSQL + " GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon)"
}

// oracleAimHitsCTE is the profile hit CTE; oracleAimHitsCTEMatch is the match one.
var oracleAimHitsCTE = oracleAimHitsBody("", oracleAimProfileScope("e.attacker"))
var oracleAimHitsCTEMatch = oracleAimHitsBody("e.attacker AS sh, ", "e.match_id = :match_id AND ")

// oracleAimShotRule is the fired-shot rule: a weapon_fire row, grenade throws excluded.
var oracleAimShotRule = "e.kind = 'weapon_fire' AND e.post_match = 0 AND e.weapon NOT IN (" + utilityWeaponsSQL + ")"

// oracleAimShotsBody is the shooter's fired weapon shots as sx, plus sh for the match rows.
func oracleAimShotsBody(sel, scope string) string {
	return "sx AS (SELECT " + sel + "e.match_id AS match_id, e.round AS round, e.seq AS seq, e.tick AS tick, m.tick_rate AS tr FROM events AS e JOIN matches AS m ON m.id = e.match_id WHERE " + scope + oracleAimShotRule + ")"
}

// oracleAimShotsCTE is the profile shot CTE; oracleAimShotsCTEMatch is the match one.
var oracleAimShotsCTE = oracleAimShotsBody("", oracleAimProfileScope("e.attacker"))
var oracleAimShotsCTEMatch = oracleAimShotsBody("e.attacker AS sh, ", "e.match_id = :match_id AND ")

// oracleAimBurstBody turns sx into the bursts sb(match_id, round, tick, seq): a run of at least
// BURST_MIN_SHOTS consecutive shots in one round whose neighbours are closer than
// BURST_GAP_MS. key is "" for the profile (one shooter) and "sh" for the match rows, which
// partition the run by shooter as well and carry sh through to sb.
func oracleAimBurstBody(key string) string {
	k := ""
	if key != "" {
		k = key + ", "
	}
	return "gx AS (SELECT " + k + "match_id, round, tick, seq, tr, CASE WHEN LAG(tick) OVER (PARTITION BY " + k + "match_id, round ORDER BY tick, seq) IS NULL OR tick - LAG(tick) OVER (PARTITION BY " + k + "match_id, round ORDER BY tick, seq) >= {{CONST:BURST_GAP_MS}} * COALESCE(NULLIF(tr, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0 THEN 1 ELSE 0 END AS nr FROM sx), " +
		"rx AS (SELECT " + k + "match_id, round, tick, seq, SUM(nr) OVER (PARTITION BY " + k + "match_id, round ORDER BY tick, seq) AS rid FROM gx), " +
		"bx AS (SELECT " + k + "match_id, round, tick, seq, COUNT(*) OVER (PARTITION BY " + k + "match_id, round, rid) AS n FROM rx), " +
		"sb AS (SELECT " + k + "match_id, round, tick, seq FROM bx WHERE n >= {{CONST:BURST_MIN_SHOTS}})"
}

// oracleAimBurstCTEs is the profile burst chain; oracleAimBurstCTEsMatch is the match one.
var oracleAimBurstCTEs = oracleAimBurstBody("")
var oracleAimBurstCTEsMatch = oracleAimBurstBody("sh")

// oracleAimSpottedCover is the spotted rule: an encounter of the same shooter, match and round
// covers the event's tick. EXISTS, not a join, so overlapping encounters count an event once.
const oracleAimSpottedCover = "EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = e.match_id AND en.round = e.round AND en.shooter = e.attacker AND e.tick BETWEEN en.start_tick AND en.end_tick)"

// oracleAimSpottedHitsBody is the shots inside encounter windows with at least one counted hit, as
// sph(match_id, tick, weapon, head), plus sh for the match rows. One row per shot, as in
// oracleAimHitsBody. The hit rule is oracleAimHitRule.
func oracleAimSpottedHitsBody(sel, scope string) string {
	return "sph AS (SELECT " + sel + "e.match_id AS match_id, e.tick AS tick, e.weapon AS weapon, MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END) AS head FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE " + scope + oracleAimHitRule + " AND " + oracleAimSpottedCover + " AND " + oracleAimShotFiredSQL + " GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon)"
}

// oracleAimSpottedShotsBody is the fired shots inside encounter windows as sps(match_id), plus sh
// for the match rows. The shot rule is oracleAimShotRule.
func oracleAimSpottedShotsBody(sel, scope string) string {
	return "sps AS (SELECT " + sel + "e.match_id AS match_id FROM events AS e WHERE " + scope + oracleAimShotRule + " AND " + oracleAimSpottedCover + ")"
}

// Profile and match twins of the spotted CTEs (the scope is the shooter, never the enemy).
var oracleAimSpottedHitsCTE = oracleAimSpottedHitsBody("", oracleAimProfileScope("e.attacker"))
var oracleAimSpottedShotsCTE = oracleAimSpottedShotsBody("", oracleAimProfileScope("e.attacker"))
var oracleAimSpottedHitsCTEMatch = oracleAimSpottedHitsBody("e.attacker AS sh, ", "e.match_id = :match_id AND ")
var oracleAimSpottedShotsCTEMatch = oracleAimSpottedShotsBody("e.attacker AS sh, ", "e.match_id = :match_id AND ")

// oracleAimFragments are spliced by schemaFragments. They hold SQL text only: the macros they
// contain ({{SIDE_JOIN}}, {{CONST:...}}) expand with the rest of the seed.
var oracleAimFragments = []struct {
	placeholder string
	sql         string
}{
	{"{{AIM_ANGLE}}", oracleAimAngleExpr},
	{"{{AIM_ENGAGED}}", oracleAimEngagedSQL},
	{"{{AIM_CROSSHAIR_CTE}}", oracleAimCrosshairCTE},
	{"{{AIM_HITS_CTE}}", oracleAimHitsCTE},
	{"{{AIM_SHOTS_CTE}}", oracleAimShotsCTE},
	{"{{AIM_BURST_CTES}}", oracleAimBurstCTEs},
	{"{{AIM_CROSSHAIR_CTE_MATCH}}", oracleAimCrosshairCTEMatch},
	{"{{AIM_HITS_CTE_MATCH}}", oracleAimHitsCTEMatch},
	{"{{AIM_SHOTS_CTE_MATCH}}", oracleAimShotsCTEMatch},
	{"{{AIM_BURST_CTES_MATCH}}", oracleAimBurstCTEsMatch},
	{"{{AIM_SPOTTED_HITS_CTE}}", oracleAimSpottedHitsCTE},
	{"{{AIM_SPOTTED_SHOTS_CTE}}", oracleAimSpottedShotsCTE},
	{"{{AIM_SPOTTED_HITS_CTE_MATCH}}", oracleAimSpottedHitsCTEMatch},
	{"{{AIM_SPOTTED_SHOTS_CTE_MATCH}}", oracleAimSpottedShotsCTEMatch},
}

// spliceOracleAimFragments is called by spliceFragments (schema.go) after the shared list.
func spliceOracleAimFragments(seed string) string {
	for _, f := range oracleAimFragments {
		seed = strings.ReplaceAll(seed, f.placeholder, f.sql)
	}
	return seed
}

// oracleAimOldSeeds is the old SQL of each rewritten aim seed (the schema text, unescaped).
var oracleAimOldSeeds = map[string]string{
	"match_weapon_hits":                `WITH {{AIM_HITS_CTE_MATCH}} SELECT hx.sh AS subject_key, hx.weapon AS dim, COUNT(*) AS value FROM hx WHERE {{HUMAN:hx.sh}} AND {{NOT_WORLD:hx.weapon}} GROUP BY hx.sh, hx.weapon`,
	"match_weapon_head_accuracy":       `WITH {{AIM_HITS_CTE_MATCH}} SELECT hx.sh AS subject_key, hx.weapon AS dim, 1.0 * SUM(hx.head) / COUNT(*) AS value FROM hx WHERE {{HUMAN:hx.sh}} AND {{NOT_WORLD:hx.weapon}} GROUP BY hx.sh, hx.weapon`,
	"match_counter_strafe_rate":        `WITH wk(display, weapon_key) AS (VALUES {{WEAPON_KEY_VALUES}}), ev AS (SELECT e.id AS id, e.match_id AS match_id, e.round AS round, e.tick AS tick, e.weapon AS weapon, e.attacker AS steam_id FROM events AS e WHERE e.kind = 'weapon_fire' AND e.match_id = :match_id AND e.post_match = 0), spd AS (SELECT ev.id AS id, ev.steam_id AS steam_id, ev.weapon AS weapon, MAX(CASE WHEN w.p1 = ev.steam_id THEN s.p1_speed ELSE s.p2_speed END) AS speed FROM ev JOIN encounter_windows AS w ON w.match_id = ev.match_id AND w.round = ev.round AND (w.p1 = ev.steam_id OR w.p2 = ev.steam_id) JOIN encounter_window_samples AS s ON s.window_id = w.id AND s.tick = ev.tick GROUP BY ev.id, ev.steam_id, ev.weapon), judged AS (SELECT spd.steam_id AS steam_id, spd.speed AS speed, wp.max_run_speed * {{CONST:COUNTER_STRAFE_FRACTION}} AS threshold FROM spd JOIN wk ON wk.display = spd.weapon JOIN weapons AS wp ON wp.weapon_key = wk.weapon_key WHERE spd.speed IS NOT NULL) SELECT judged.steam_id AS subject_key, '' AS dim, 1.0 * SUM(CASE WHEN judged.speed < judged.threshold THEN 1 ELSE 0 END) / COUNT(*) AS value FROM judged WHERE {{HUMAN:judged.steam_id}} GROUP BY judged.steam_id`,
	"career_counter_strafe_rate":       `WITH wk(display, weapon_key) AS (VALUES {{WEAPON_KEY_VALUES}}), ev AS (SELECT e.id AS id, e.match_id AS match_id, e.round AS round, e.tick AS tick, e.weapon AS weapon FROM events AS e JOIN matches AS m ON m.id = e.match_id AND {{READY_COND:m}} WHERE e.kind = 'weapon_fire' AND e.attacker = :steam_id AND e.post_match = 0), spd AS (SELECT ev.id AS id, ev.weapon AS weapon, MAX(CASE WHEN w.p1 = :steam_id THEN s.p1_speed ELSE s.p2_speed END) AS speed FROM ev JOIN encounter_windows AS w ON w.match_id = ev.match_id AND w.round = ev.round AND (w.p1 = :steam_id OR w.p2 = :steam_id) JOIN encounter_window_samples AS s ON s.window_id = w.id AND s.tick = ev.tick GROUP BY ev.id, ev.weapon), judged AS (SELECT spd.speed AS speed, wp.max_run_speed * {{CONST:COUNTER_STRAFE_FRACTION}} AS threshold FROM spd JOIN wk ON wk.display = spd.weapon JOIN weapons AS wp ON wp.weapon_key = wk.weapon_key WHERE spd.speed IS NOT NULL) {{CAREER_HEAD}}1.0 * SUM(CASE WHEN judged.speed < judged.threshold THEN 1 ELSE 0 END) / COUNT(*) AS value FROM judged`,
	"career_aim_engagements":           `{{CAREER_HEAD}}(SELECT COUNT(*) FROM encounters AS e JOIN matches AS m ON m.id = e.match_id AND {{READY_COND:m}} WHERE e.shooter = :steam_id AND e.shooter <> '' AND {{AIM_ENGAGED}}) AS value`,
	"career_aim_ttd_ms":                `WITH t AS (SELECT e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND {{LIVE_EVENT:d:damage}} AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id AND {{READY_COND:m}} WHERE e.shooter = :steam_id AND e.shooter <> '' AND {{AIM_ENGAGED}}) {{CAREER_HEAD}}AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL`,
	"career_aim_ttk_ms":                `WITH k AS (SELECT e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, m.tick_rate AS tr FROM events AS e JOIN kill_credit AS kc ON kc.match_id = e.match_id AND kc.seq = e.seq JOIN matches AS m ON m.id = e.match_id AND {{READY_COND:m}} WHERE e.attacker = :steam_id AND e.attacker <> '' AND kc.counts_as_kill = 1 AND e.victim <> ''), t AS (SELECT k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, COALESCE(NULLIF(k.tr, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND {{LIVE_EVENT:d:damage}} AND d.attacker = :steam_id AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = :steam_id AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + {{CONST:AIM_TTK_KILL_GRACE_MS}} * t.rate / 1000.0 >= t.kt)) {{CAREER_HEAD}}AVG(1000.0 * (kt - ft) / rate) AS value FROM c`,
	"career_aim_ttd_ms_by_weapon":      `WITH t AS (SELECT e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND {{LIVE_EVENT:d:damage}} AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft, (SELECT d.weapon FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND {{LIVE_EVENT:d:damage}} AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick AND {{NOT_WORLD:d.weapon}} ORDER BY d.tick, d.seq LIMIT 1) AS fw FROM encounters AS e JOIN matches AS m ON m.id = e.match_id AND {{READY_COND:m}} WHERE e.shooter = :steam_id AND e.shooter <> '' AND {{AIM_ENGAGED}}) SELECT :steam_id AS subject_key, fw AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL GROUP BY fw`,
	"career_aim_ttk_ms_by_weapon":      `WITH k AS (SELECT e.attacker AS sh, e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, e.weapon AS wp, m.tick_rate AS tr FROM events AS e JOIN kill_credit AS kc ON kc.match_id = e.match_id AND kc.seq = e.seq JOIN matches AS m ON m.id = e.match_id AND {{READY_COND:m}} WHERE e.attacker = :steam_id AND e.attacker <> '' AND kc.counts_as_kill = 1 AND e.victim <> '' AND {{NOT_WORLD:e.weapon}}), t AS (SELECT k.sh AS sh, k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, k.wp AS wp, COALESCE(NULLIF(k.tr, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND {{LIVE_EVENT:d:damage}} AND d.attacker = k.sh AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.sh AS sh, t.wp AS wp, t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = t.sh AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + {{CONST:AIM_TTK_KILL_GRACE_MS}} * t.rate / 1000.0 >= t.kt)) SELECT :steam_id AS subject_key, wp AS dim, AVG(1000.0 * (kt - ft) / rate) AS value FROM c GROUP BY wp`,
	"career_aim_ttfs_ms":               `WITH fs AS (SELECT e.id AS eid, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, MIN(f.tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id AND {{READY_COND:m}} JOIN encounter_windows AS w ON w.id = e.window_id JOIN events AS f ON f.match_id = e.match_id AND f.round = e.round AND {{LIVE_EVENT:f:weapon_fire}} AND f.attacker = e.shooter AND f.weapon NOT IN ({{UTILITY_WEAPONS}}) AND f.tick >= e.start_tick AND f.tick <= e.start_tick + {{CONST:AIM_ENGAGE_WINDOW_MS}} * COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0 JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = f.tick WHERE e.shooter = :steam_id AND e.shooter <> '' AND {{AIM_ANGLE}} <= {{CONST:AIM_SHOT_CONE_DEG}} GROUP BY e.id, e.start_tick, m.tick_rate) {{CAREER_HEAD}}AVG(1000.0 * (ft - st) / rate) AS value FROM fs`,
	"career_aim_crosshair_median_deg":  `WITH {{AIM_CROSSHAIR_CTE}}, r AS (SELECT a, ROW_NUMBER() OVER (ORDER BY a) AS rn, COUNT(*) OVER () AS tot FROM ca WHERE a IS NOT NULL) {{CAREER_HEAD}}AVG(a) AS value FROM r WHERE rn IN ((tot + 1) / 2, (tot + 2) / 2)`,
	"career_aim_crosshair_spread_deg":  `WITH {{AIM_CROSSHAIR_CTE}}, r AS (SELECT a, ROW_NUMBER() OVER (ORDER BY a) AS rn, COUNT(*) OVER () AS tot FROM ca WHERE a IS NOT NULL), q AS (SELECT (SELECT a FROM r WHERE rn = (25 * n + 99) / 100) AS q1, (SELECT a FROM r WHERE rn = (75 * n + 99) / 100) AS q3 FROM (SELECT MAX(tot) AS n FROM r)) {{CAREER_HEAD}}q3 - q1 AS value FROM q`,
	"career_aim_accuracy":              `WITH {{AIM_HITS_CTE}}, {{AIM_SHOTS_CTE}}, h AS (SELECT COUNT(*) AS n FROM hx), s AS (SELECT COUNT(*) AS n FROM sx) {{CAREER_HEAD}}CASE WHEN (SELECT n FROM s) > 0 THEN 1.0 * (SELECT n FROM h) / (SELECT n FROM s) END AS value`,
	"career_aim_head_accuracy":         `WITH {{AIM_HITS_CTE}}, h AS (SELECT COUNT(*) AS n, SUM(hx.head) AS hs FROM hx) {{CAREER_HEAD}}CASE WHEN n > 0 THEN 1.0 * hs / n END AS value FROM h`,
	"career_aim_spray_accuracy":        `WITH {{AIM_HITS_CTE}}, {{AIM_SHOTS_CTE}}, {{AIM_BURST_CTES}}, hb AS (SELECT COUNT(*) AS n FROM hx JOIN sb ON sb.match_id = hx.match_id AND sb.tick = hx.tick), nb AS (SELECT COUNT(*) AS n FROM sb) {{CAREER_HEAD}}1.0 * (SELECT n FROM hb) / (SELECT n FROM nb) AS value`,
	"match_aim_engagements":            `SELECT e.shooter AS subject_key, '' AS dim, COUNT(*) AS value FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.shooter <> '' AND {{HUMAN:e.shooter}} AND {{AIM_ENGAGED}} GROUP BY e.shooter`,
	"match_aim_ttd_ms":                 `WITH t AS (SELECT e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND {{LIVE_EVENT:d:damage}} AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.shooter <> '' AND {{HUMAN:e.shooter}} AND {{AIM_ENGAGED}}) SELECT sh AS subject_key, '' AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL GROUP BY sh`,
	"match_aim_ttk_ms":                 `WITH k AS (SELECT e.attacker AS sh, e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, m.tick_rate AS tr FROM events AS e JOIN kill_credit AS kc ON kc.match_id = e.match_id AND kc.seq = e.seq JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.attacker <> '' AND {{HUMAN:e.attacker}} AND kc.counts_as_kill = 1 AND e.victim <> ''), t AS (SELECT k.sh AS sh, k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, COALESCE(NULLIF(k.tr, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND {{LIVE_EVENT:d:damage}} AND d.attacker = k.sh AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.sh AS sh, t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = t.sh AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + {{CONST:AIM_TTK_KILL_GRACE_MS}} * t.rate / 1000.0 >= t.kt)) SELECT sh AS subject_key, '' AS dim, AVG(1000.0 * (kt - ft) / rate) AS value FROM c GROUP BY sh`,
	"match_aim_ttd_ms_by_weapon":       `WITH t AS (SELECT e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND {{LIVE_EVENT:d:damage}} AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick) AS ft, (SELECT d.weapon FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND {{LIVE_EVENT:d:damage}} AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick AND {{NOT_WORLD:d.weapon}} ORDER BY d.tick, d.seq LIMIT 1) AS fw FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.shooter <> '' AND {{HUMAN:e.shooter}} AND {{AIM_ENGAGED}}) SELECT sh AS subject_key, fw AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM t WHERE ft IS NOT NULL GROUP BY sh, fw`,
	"match_aim_ttk_ms_by_weapon":       `WITH k AS (SELECT e.attacker AS sh, e.match_id AS mid, e.round AS rnd, e.victim AS victim, e.tick AS kt, e.weapon AS wp, m.tick_rate AS tr FROM events AS e JOIN kill_credit AS kc ON kc.match_id = e.match_id AND kc.seq = e.seq JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id AND e.attacker <> '' AND {{HUMAN:e.attacker}} AND kc.counts_as_kill = 1 AND e.victim <> '' AND {{NOT_WORLD:e.weapon}}), t AS (SELECT k.sh AS sh, k.mid AS mid, k.rnd AS rnd, k.victim AS victim, k.kt AS kt, k.wp AS wp, COALESCE(NULLIF(k.tr, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, (SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = k.mid AND d.round = k.rnd AND {{LIVE_EVENT:d:damage}} AND d.attacker = k.sh AND d.victim = k.victim AND d.tick < k.kt) AS ft FROM k), c AS (SELECT t.sh AS sh, t.wp AS wp, t.kt AS kt, t.rate AS rate, t.ft AS ft FROM t WHERE t.ft IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = t.mid AND en.round = t.rnd AND en.shooter = t.sh AND en.enemy = t.victim AND en.start_tick <= t.ft AND en.end_tick + {{CONST:AIM_TTK_KILL_GRACE_MS}} * t.rate / 1000.0 >= t.kt)) SELECT sh AS subject_key, wp AS dim, AVG(1000.0 * (kt - ft) / rate) AS value FROM c GROUP BY sh, wp`,
	"match_aim_ttfs_ms":                `WITH fs AS (SELECT e.id AS eid, e.shooter AS sh, e.start_tick AS st, COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) AS rate, MIN(f.tick) AS ft FROM encounters AS e JOIN matches AS m ON m.id = e.match_id JOIN encounter_windows AS w ON w.id = e.window_id JOIN events AS f ON f.match_id = e.match_id AND f.round = e.round AND {{LIVE_EVENT:f:weapon_fire}} AND f.attacker = e.shooter AND f.weapon NOT IN ({{UTILITY_WEAPONS}}) AND f.tick >= e.start_tick AND f.tick <= e.start_tick + {{CONST:AIM_ENGAGE_WINDOW_MS}} * COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0 JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = f.tick WHERE e.match_id = :match_id AND e.shooter <> '' AND {{HUMAN:e.shooter}} AND {{AIM_ANGLE}} <= {{CONST:AIM_SHOT_CONE_DEG}} GROUP BY e.id, e.shooter, e.start_tick, m.tick_rate) SELECT sh AS subject_key, '' AS dim, AVG(1000.0 * (ft - st) / rate) AS value FROM fs GROUP BY sh`,
	"match_aim_crosshair_median_deg":   `WITH {{AIM_CROSSHAIR_CTE_MATCH}}, r AS (SELECT sh, a, ROW_NUMBER() OVER (PARTITION BY sh ORDER BY a) AS rn, COUNT(*) OVER (PARTITION BY sh) AS tot FROM ca WHERE a IS NOT NULL) SELECT sh AS subject_key, '' AS dim, AVG(a) AS value FROM r WHERE rn IN ((tot + 1) / 2, (tot + 2) / 2) AND {{HUMAN:r.sh}} GROUP BY sh`,
	"match_aim_accuracy":               `WITH {{AIM_HITS_CTE_MATCH}}, {{AIM_SHOTS_CTE_MATCH}}, h AS (SELECT sh, COUNT(*) AS n FROM hx GROUP BY sh), s AS (SELECT sh, COUNT(*) AS n FROM sx GROUP BY sh) SELECT s.sh AS subject_key, '' AS dim, CASE WHEN s.n > 0 THEN 1.0 * COALESCE(h.n, 0) / s.n END AS value FROM s LEFT JOIN h ON h.sh = s.sh WHERE {{HUMAN:s.sh}}`,
	"match_aim_head_accuracy":          `WITH {{AIM_HITS_CTE_MATCH}}, h AS (SELECT sh, COUNT(*) AS n, SUM(hx.head) AS hs FROM hx GROUP BY sh) SELECT sh AS subject_key, '' AS dim, CASE WHEN n > 0 THEN 1.0 * hs / n END AS value FROM h WHERE {{HUMAN:h.sh}}`,
	"match_aim_spray_accuracy":         `WITH {{AIM_HITS_CTE_MATCH}}, {{AIM_SHOTS_CTE_MATCH}}, {{AIM_BURST_CTES_MATCH}}, hb AS (SELECT hx.sh AS sh, COUNT(*) AS n FROM hx JOIN sb ON sb.sh = hx.sh AND sb.match_id = hx.match_id AND sb.tick = hx.tick GROUP BY hx.sh), nb AS (SELECT sh, COUNT(*) AS n FROM sb GROUP BY sh) SELECT nb.sh AS subject_key, '' AS dim, 1.0 * COALESCE(hb.n, 0) / nb.n AS value FROM nb LEFT JOIN hb ON hb.sh = nb.sh WHERE {{HUMAN:nb.sh}}`,
	"career_aim_spotted_accuracy":      `WITH {{AIM_SPOTTED_HITS_CTE}}, {{AIM_SPOTTED_SHOTS_CTE}}, h AS (SELECT COUNT(*) AS n FROM sph), s AS (SELECT COUNT(*) AS n FROM sps) {{CAREER_HEAD}}CASE WHEN (SELECT n FROM s) > 0 THEN 1.0 * (SELECT n FROM h) / (SELECT n FROM s) END AS value`,
	"career_aim_spotted_head_accuracy": `WITH {{AIM_SPOTTED_HITS_CTE}}, {{AIM_SPOTTED_SHOTS_CTE}}, h AS (SELECT SUM(sph.head) AS hs FROM sph), s AS (SELECT COUNT(*) AS n FROM sps) {{CAREER_HEAD}}CASE WHEN (SELECT n FROM s) > 0 THEN 1.0 * COALESCE((SELECT hs FROM h), 0) / (SELECT n FROM s) END AS value`,
	"match_aim_spotted_accuracy":       `WITH {{AIM_SPOTTED_HITS_CTE_MATCH}}, {{AIM_SPOTTED_SHOTS_CTE_MATCH}}, h AS (SELECT sh, COUNT(*) AS n FROM sph GROUP BY sh), s AS (SELECT sh, COUNT(*) AS n FROM sps GROUP BY sh) SELECT s.sh AS subject_key, '' AS dim, CASE WHEN s.n > 0 THEN 1.0 * COALESCE(h.n, 0) / s.n END AS value FROM s LEFT JOIN h ON h.sh = s.sh WHERE {{HUMAN:s.sh}}`,
	"match_aim_spotted_head_accuracy":  `WITH {{AIM_SPOTTED_HITS_CTE_MATCH}}, {{AIM_SPOTTED_SHOTS_CTE_MATCH}}, h AS (SELECT sh, SUM(sph.head) AS hs FROM sph GROUP BY sh), s AS (SELECT sh, COUNT(*) AS n FROM sps GROUP BY sh) SELECT s.sh AS subject_key, '' AS dim, CASE WHEN s.n > 0 THEN 1.0 * COALESCE(h.hs, 0) / s.n END AS value FROM s LEFT JOIN h ON h.sh = s.sh WHERE {{HUMAN:s.sh}}`,
}

// oracleConstants are the old read-time knobs the old seeds substituted ({{CONST:AIM_*}} etc.).
// The defaults: the oracle runs on the default settings, as the fixture's derivations do.
var oracleConstants = strings.NewReplacer(
	"{{CONST:AIM_ENGAGE_WINDOW_MS}}", fmt.Sprint(thresholds.AimEngageWindowMS),
	"{{CONST:AIM_SHOT_CONE_DEG}}", fmt.Sprint(thresholds.AimShotConeDeg),
	"{{CONST:AIM_TTK_KILL_GRACE_MS}}", fmt.Sprint(thresholds.AimTTKKillGraceMS),
	"{{CONST:BURST_MIN_SHOTS}}", fmt.Sprint(thresholds.BurstMinShots),
	"{{CONST:BURST_GAP_MS}}", fmt.Sprint(thresholds.BurstGapMS),
	"{{CONST:COUNTER_STRAFE_FRACTION}}", fmt.Sprint(thresholds.CounterStrafeFraction),
)

// oracleExpand is an old seed's run text: its fragments spliced, its read-time constants
// substituted, then the ordinary macro expansion (what the metric's run_expr held).
func oracleExpand(t *testing.T, old string) string {
	t.Helper()
	seed := oracleConstants.Replace(spliceOracleAimFragments(old))
	expr, err := ExpandMetricMacros(seed)
	if err != nil {
		t.Fatalf("expand old seed: %v", err)
	}
	return expr
}

// oracleRows runs one statement with its named subject and returns the sorted rows.
func oracleRows(t *testing.T, s *Store, expr, param string, arg any) []string {
	t.Helper()
	rows, err := s.db.Query(expr, sql.Named(param, arg))
	if err != nil {
		t.Fatalf("run (%s): %v", param, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var subj, dim sql.NullString
		var val sql.NullFloat64
		if err := rows.Scan(&subj, &dim, &val); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, fmt.Sprintf("%v|%v|%v", subj, dim, val))
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	slices.Sort(out)
	return out
}

// TestAimSeedsMatchTheOldOracle runs every rewritten aim seed and its old SQL on the aim fixture
// and asserts the same rows (subject, dimension and value, exact). Career seeds run for every
// shooter of the fixture; match seeds run for the fixture's match.
func TestAimSeedsMatchTheOldOracle(t *testing.T) {
	s := openMem(t)
	wins, evs := aimFixture()
	seedAimMatch(t, s, wins, evs)
	id := onlyMatchID(t, s)
	shooters := map[string]bool{}
	for _, w := range wins {
		shooters[w.shooter] = true
	}
	for _, e := range evs {
		if e.attacker != "" {
			shooters[e.attacker] = true
		}
	}
	compared := 0
	for name, old := range oracleAimOldSeeds {
		oldExpr := oracleExpand(t, old)
		newExpr := recordRunExpr(t, s, name)
		if strings.Contains(oldExpr, ":steam_id") {
			for steam := range shooters {
				want := oracleRows(t, s, oldExpr, "steam_id", steam)
				got := oracleRows(t, s, newExpr, "steam_id", steam)
				compared += len(want)
				if !slices.Equal(want, got) {
					t.Errorf("%s for %s: rows %v, want the old oracle's %v", name, steam, got, want)
				}
			}
			continue
		}
		want := oracleRows(t, s, oldExpr, "match_id", id)
		got := oracleRows(t, s, newExpr, "match_id", id)
		compared += len(want)
		if !slices.Equal(want, got) {
			t.Errorf("%s: rows %v, want the old oracle's %v", name, got, want)
		}
	}
	// The fixture must exercise the seeds: an empty comparison would pass vacuously.
	t.Logf("compared %d old-oracle rows across %d seeds", compared, len(oracleAimOldSeeds))
	if compared < 40 {
		t.Fatalf("the oracle compared %d rows; the fixture no longer exercises the aim seeds", compared)
	}
}

// TestAimKnobsReachTheSeedsThroughTheRules pins that the aim settings are live: the same fixture
// read under a rules pass with a different burst minimum moves the spray rows the rule governs
// (the seed reads the AimRules outcome, never a constant).
func TestAimKnobsReachTheSeedsThroughTheRules(t *testing.T) {
	s := openMem(t)
	var evs []aimEvent
	for i := 0; i < 5; i++ {
		tk := 1000 + 100*i
		evs = append(evs, aimEvent{tk, 1, "weapon_fire", "600", "", "AK-47", ""})
		evs = append(evs, aimEvent{tk, 1, "damage", "600", "200", "AK-47", "Chest"})
	}
	seedAimMatch(t, s, nil, evs)
	id := onlyMatchID(t, s)
	if rows := matchAimRows(t, s, "match_aim_spray_accuracy", id); len(rows) == 0 {
		t.Fatal("the default burst minimum makes a burst of the five shots; no spray row")
	}
	// A minimum above the five shots: no burst, so no spray row.
	rerunAimRules(t, s, id, AimRuleKnobs{EngageWindowMS: thresholds.AimEngageWindowMS, ShotConeDeg: thresholds.AimShotConeDeg,
		TTKGraceMS: thresholds.AimTTKKillGraceMS, BurstGapMS: thresholds.BurstGapMS, BurstMinShots: 6})
	if rows := matchAimRows(t, s, "match_aim_spray_accuracy", id); len(rows) != 0 {
		t.Fatalf("a burst minimum of 6 still reads a spray row: %v", rows)
	}
}

// rerunAimRules writes one match's AimRules outcome under the given knobs (the AimRules
// derivation's writer, as a settings save and the recompute would).
func rerunAimRules(t *testing.T, s *Store, id int64, k AimRuleKnobs) {
	t.Helper()
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := ReplaceAimRulesTx(tx, id, k); err != nil {
		t.Fatalf("aim rules: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
}
