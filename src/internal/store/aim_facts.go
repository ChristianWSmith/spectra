package store

import (
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// The AimFacts derivation (analytics.AimFacts): the knob-free facts of the aim metrics,
// written per match by ReplaceAimFactsTx. A fact is what the raw events and the import-
// written encounter tables say (a shot, a hit, a crosshair angle, a first damage tick,
// a counter-strafe judgement); none of it reads an aim setting. AimRules (aim_rules.go)
// interprets these facts with the user-settable knobs, and the aim metrics aggregate both.
//
// Each statement is the verbatim SQL of the rule it stores (aim_sql.go's expressions and
// the seed CTEs they replaced); the macros are written out, and the game constants are
// bound parameters (thresholds.CounterStrafeFraction, thresholds.UtilDefaultTickRate).
//
// Tables (one producer each: AimFacts):
//   aim_shots           one row per live weapon_fire (utility throws included, flagged):
//                       the shooter's rate, whether a sighting covers it, and its counter-strafe
//                       judgement (NULL when no speed or weapon speed is known).
//   aim_hits            one row per SHOT with a counted hit (grouped by shooter, round, tick,
//                       weapon), the head flag and whether a sighting covers it.
//   aim_encounters      one row per stored encounter: the rate, the crosshair angle at the
//                       sighting, the first raw damage and fire ticks from the sighting, and the
//                       time-to-damage facts (first damage tick and weapon inside the encounter).
//   aim_encounter_shots the live non-utility shots of an encounter's sample span, with the
//                       crosshair angle at the shot tick (the first-shot rule reads them).
//   aim_kills           one row per credited kill with the shooter's first damage tick before it.

// AimFactConsts are the game constants the fact writers bind: the counter-strafe fraction of the
// weapon's max run speed, and the tick rate assumed when a match has none recorded.
type AimFactConsts struct {
	CounterStrafeFraction float64
	DefaultRate           float64
	// WeaponSpeeds are the weapons' max run speeds (weapon_key -> units/s) the counter-strafe
	// judgement compares against: the analysis input the fingerprint covers (InWeaponSpeeds),
	// so the rows are exactly what that fingerprint names. A weapon absent here has no threshold.
	WeaponSpeeds map[string]float64
}

// aimUtilityList is the utility weapon list (the grenade throws), as SQL text.
const aimUtilityList = utilityWeaponsSQL

// ReplaceAimFactsTx swaps one match's aim fact rows in the caller's transaction (WriteDerivation
// runs it beside the AimFacts stamp). The writes are INSERT … SELECT, so the rows are the
// statements' own result: no Go-side copy of the rule.
func ReplaceAimFactsTx(tx *sql.Tx, matchID int64, c AimFactConsts) error {
	const op = "couldn't save the aim facts"
	args := []any{
		sql.Named("match_id", matchID),
		sql.Named("default_rate", c.DefaultRate),
		sql.Named("fraction", c.CounterStrafeFraction),
	}
	for _, table := range []string{"aim_shots", "aim_hits", "aim_encounters", "aim_encounter_shots", "aim_kills"} {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE match_id = :match_id", sql.Named("match_id", matchID)); err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
	}
	for _, stmt := range aimFactStatements(c.WeaponSpeeds) {
		if _, err := tx.Exec(stmt, args...); err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
	}
	return nil
}

// aimSightingCover is the spotted rule on a row aliased e (the shot or the hit): an encounter
// of the same shooter, match and round covers the event's tick (aim_sql.go's aimSpottedCover).
const aimSightingCover = "EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = e.match_id AND en.round = e.round AND en.shooter = e.attacker AND e.tick BETWEEN en.start_tick AND en.end_tick)"

// aimRuleHit is the counted-hit rule (aim_sql.go's aimHitRule), with the side joins written out.
const aimRuleHit = "e.attacker <> '' AND e.kind = 'damage' AND e.post_match = 0 AND e.victim <> '' AND e.attacker <> e.victim AND e.weapon NOT IN (" + aimUtilityList + ") AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side)"

// aimShotFired is the damage-to-shot join (aim_sql.go's aimShotFiredSQL): a weapon_fire of the same shooter, round, tick and weapon.
const aimShotFired = "EXISTS (SELECT 1 FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.attacker AND f.tick = e.tick AND f.weapon = e.weapon)"

// aimAngleAt is the crosshair angle of the encounter e (alias) at one window sample tick of
// its window: aimAngleExpr over the window w and the sample s (the shooter is w.p1 or w.p2).
var aimAngleAt = "(SELECT " + aimAngleExpr + " FROM encounter_windows AS w JOIN encounter_window_samples AS s ON s.window_id = w.id AND s.tick = %s WHERE w.id = e.window_id)"

// aimFactStatements is the INSERT … SELECT of each fact table, in dependency order (none reads
// another fact table, so the order is cosmetic).
func aimFactStatements(speeds map[string]float64) []string {
	wsp := aimWeaponSpeedsCTE(speeds)
	rateExpr := "COALESCE(NULLIF(m.tick_rate, 0), :default_rate)"
	return []string{
		// aim_shots: every live weapon_fire. counter_strafed follows the counter-strafe rule
		// (the speed is the MAX sampled speed of the shooter in the round's windows).
		"WITH wk(display, weapon_key) AS (VALUES " + strings.ReplaceAll(weaponKeyValues(), "''", "'") + "), " + wsp + " " +
			"INSERT INTO aim_shots (match_id, seq, shooter, round, tick, weapon, utility, rate, in_encounter, counter_strafed) " +
			"SELECT e.match_id, e.seq, e.attacker, e.round, e.tick, e.weapon, " +
			"CASE WHEN e.weapon IN (" + aimUtilityList + ") THEN 1 ELSE 0 END, " + rateExpr + ", " +
			"CASE WHEN " + aimSightingCover + " THEN 1 ELSE 0 END, " +
			"(SELECT CASE WHEN spd.speed IS NULL OR wp.max_run_speed IS NULL THEN NULL WHEN spd.speed < wp.max_run_speed * :fraction THEN 1 ELSE 0 END " +
			"FROM (SELECT MAX(CASE WHEN w.p1 = e.attacker THEN s.p1_speed ELSE s.p2_speed END) AS speed FROM encounter_windows AS w JOIN encounter_window_samples AS s ON s.window_id = w.id AND s.tick = e.tick WHERE w.match_id = e.match_id AND w.round = e.round AND (w.p1 = e.attacker OR w.p2 = e.attacker)) AS spd " +
			"LEFT JOIN wk ON wk.display = e.weapon LEFT JOIN wsp AS wp ON wp.weapon_key = wk.weapon_key) " +
			"FROM events AS e JOIN matches AS m ON m.id = e.match_id " +
			"WHERE e.match_id = :match_id AND e.kind = 'weapon_fire' AND e.post_match = 0",

		// aim_hits: one row per shot with a counted hit (the group key of aim_sql.go's hx).
		"INSERT INTO aim_hits (match_id, shooter, round, tick, weapon, head, in_encounter) " +
			"SELECT e.match_id, e.attacker, e.round, e.tick, e.weapon, " +
			"MAX(CASE WHEN LOWER(e.hitgroup) = 'head' THEN 1 ELSE 0 END), MAX(CASE WHEN " + aimSightingCover + " THEN 1 ELSE 0 END) " +
			"FROM events AS e " +
			"LEFT JOIN round_player_sides AS sa ON sa.match_id = e.match_id AND sa.round = e.round AND sa.steam_id = e.attacker " +
			"LEFT JOIN round_player_sides AS sv ON sv.match_id = e.match_id AND sv.round = e.round AND sv.steam_id = e.victim " +
			"WHERE e.match_id = :match_id AND " + aimRuleHit + " AND " + aimShotFired + " " +
			"GROUP BY e.attacker, e.match_id, e.round, e.tick, e.weapon",

		// aim_encounters: the sighting facts. Engagement and first-damage ticks read RAW damage
		// (unbounded above for the engagement test, bounded by the encounter for time to damage).
		"INSERT INTO aim_encounters (match_id, encounter_id, shooter, enemy, round, start_tick, end_tick, rate, crosshair_deg, first_damage_tick, first_fire_tick, ttd_tick, ttd_weapon) " +
			"SELECT e.match_id, e.id, e.shooter, e.enemy, e.round, e.start_tick, e.end_tick, " + rateExpr + ", " +
			fmt.Sprintf(aimAngleAt, "e.start_tick") + ", " +
			"(SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.weapon NOT IN (" + aimUtilityList + ")), " +
			"(SELECT MIN(f.tick) FROM events AS f WHERE f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.tick >= e.start_tick AND f.weapon NOT IN (" + aimUtilityList + ")), " +
			"(SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick AND d.weapon NOT IN (" + aimUtilityList + ")), " +
			"(SELECT d.weapon FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.shooter AND d.victim = e.enemy AND d.tick >= e.start_tick AND d.tick <= e.end_tick AND d.weapon <> '" + models.WorldWeapon + "' AND d.weapon NOT IN (" + aimUtilityList + ") ORDER BY d.tick, d.seq LIMIT 1) " +
			"FROM encounters AS e JOIN matches AS m ON m.id = e.match_id WHERE e.match_id = :match_id",

		// aim_encounter_shots: the live non-utility shots inside the encounter's sample span, with
		// the crosshair angle at the shot tick (a shot without a sample has no angle, as before).
		"INSERT INTO aim_encounter_shots (match_id, encounter_id, seq, tick, crosshair_deg) " +
			"SELECT e.match_id, e.id, f.seq, f.tick, " + aimAngleExpr + " " +
			"FROM encounters AS e JOIN encounter_windows AS w ON w.id = e.window_id " +
			"JOIN events AS f ON f.match_id = e.match_id AND f.round = e.round AND f.kind = 'weapon_fire' AND f.post_match = 0 AND f.attacker = e.shooter AND f.weapon NOT IN (" + aimUtilityList + ") " +
			"JOIN encounter_window_samples AS s ON s.window_id = e.window_id AND s.tick = f.tick " +
			"WHERE e.match_id = :match_id",

		// aim_kills: the credited kills with the shooter's first damage on the victim before each.
		"INSERT INTO aim_kills (match_id, seq, shooter, victim, round, kill_tick, rate, weapon, first_damage_tick) " +
			"SELECT e.match_id, e.seq, e.attacker, e.victim, e.round, e.tick, " + rateExpr + ", e.weapon, " +
			"(SELECT MIN(d.tick) FROM events AS d WHERE d.match_id = e.match_id AND d.round = e.round AND d.kind = 'damage' AND d.post_match = 0 AND d.attacker = e.attacker AND d.victim = e.victim AND d.tick < e.tick AND d.weapon NOT IN (" + aimUtilityList + ")) " +
			"FROM events AS e JOIN kill_credit AS kc ON kc.match_id = e.match_id AND kc.seq = e.seq JOIN matches AS m ON m.id = e.match_id " +
			"WHERE e.match_id = :match_id AND e.attacker <> '' AND kc.counts_as_kill = 1 AND e.victim <> ''",
	}
}

// aimWeaponSpeedsCTE is the wsp CTE of the aim fact statements: the weapon_key -> max run speed
// rows the counter-strafe judgement joins, in key order. An empty set is a zero-row CTE, so every
// shot's judgement is NULL (no threshold known).
func aimWeaponSpeedsCTE(speeds map[string]float64) string {
	if len(speeds) == 0 {
		return "wsp(weapon_key, max_run_speed) AS (SELECT NULL, NULL WHERE 0)"
	}
	keys := make([]string, 0, len(speeds))
	for k := range speeds {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	rows := make([]string, 0, len(keys))
	for _, k := range keys {
		rows = append(rows, "('"+strings.ReplaceAll(k, "'", "''")+"', "+strconv.FormatFloat(speeds[k], 'g', -1, 64)+")")
	}
	return "wsp(weapon_key, max_run_speed) AS (VALUES " + strings.Join(rows, ", ") + ")"
}
