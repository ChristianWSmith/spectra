package store

import (
	"database/sql"
	"fmt"
)

// The AimRules derivation (analytics.AimRules): the knob-dependent interpretation of the aim
// facts (aim_facts.go). Each table is one rule's outcome per fact row, written by
// ReplaceAimRulesTx from the five user-settable values (analysis_settings):
//
//   aim_shot_rules       per live non-utility shot: in_burst (a run of at least BurstMinShots
//                        shots by one shooter in one round, neighbours closer than BurstGapMS).
//   aim_encounter_rules  per encounter: engaged (the shooter damaged or fired at the enemy within
//                        AimEngageWindowMS of the sighting) and first_shot_in_cone_tick (the
//                        earliest in-cone shot within the same window of the sighting).
//   aim_kill_rules       per credited kill: in_grace (an encounter of the same pair covers the
//                        first damage tick and ends at most AimTTKGraceMS before the kill).
//
// The metrics aggregate these rows; none of them reads a setting.

// AimRuleKnobs are the five user-settable aim values the rules read (milliseconds, degrees, shots).
type AimRuleKnobs struct {
	EngageWindowMS float64
	ShotConeDeg    float64
	TTKGraceMS     float64
	BurstGapMS     float64
	BurstMinShots  float64
}

// ReplaceAimRulesTx swaps one match's aim rule rows in the caller's transaction. It reads the
// aim_* fact rows of the match, which AimFacts has already written in the same pass.
func ReplaceAimRulesTx(tx *sql.Tx, matchID int64, k AimRuleKnobs) error {
	const op = "couldn't save the aim rules"
	args := []any{
		sql.Named("match_id", matchID),
		sql.Named("engage", k.EngageWindowMS),
		sql.Named("cone", k.ShotConeDeg),
		sql.Named("grace", k.TTKGraceMS),
		sql.Named("gap", k.BurstGapMS),
		sql.Named("min_shots", k.BurstMinShots),
	}
	for _, table := range []string{"aim_shot_rules", "aim_encounter_rules", "aim_kill_rules"} {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE match_id = :match_id", sql.Named("match_id", matchID)); err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
	}
	for _, stmt := range aimRuleStatements() {
		if _, err := tx.Exec(stmt, args...); err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
	}
	return nil
}

// aimRuleStatements are the INSERT … SELECT of each rule table, over the fact rows.
func aimRuleStatements() []string {
	return []string{
		// Bursts: the gap chain (LAG / running sum) partitioned by shooter, match and round, as the
		// seed's aimBurstBody; the gap is BurstGapMS in ticks at the shot's own rate.
		"WITH sx AS (SELECT match_id, shooter, round, seq, tick, rate FROM aim_shots WHERE match_id = :match_id AND utility = 0), " +
			"gx AS (SELECT shooter, match_id, round, seq, tick, rate, CASE WHEN LAG(tick) OVER (PARTITION BY shooter, match_id, round ORDER BY tick, seq) IS NULL OR tick - LAG(tick) OVER (PARTITION BY shooter, match_id, round ORDER BY tick, seq) >= :gap * rate / 1000.0 THEN 1 ELSE 0 END AS nr FROM sx), " +
			"rx AS (SELECT shooter, match_id, round, seq, SUM(nr) OVER (PARTITION BY shooter, match_id, round ORDER BY tick, seq) AS rid FROM gx), " +
			"bx AS (SELECT match_id, seq, COUNT(*) OVER (PARTITION BY shooter, match_id, round, rid) AS n FROM rx) " +
			"INSERT INTO aim_shot_rules (match_id, seq, in_burst) " +
			"SELECT sx.match_id, sx.seq, CASE WHEN bx.n >= :min_shots THEN 1 ELSE 0 END FROM sx LEFT JOIN bx ON bx.match_id = sx.match_id AND bx.seq = sx.seq",

		// Engagement: the first raw damage or fire tick from the sighting lies within the window
		// (the window end is start + engage × rate / 1000, the seed's bound). first_shot_in_cone_tick
		// is the earliest live non-utility shot inside the window whose crosshair angle is within the cone.
		"INSERT INTO aim_encounter_rules (match_id, encounter_id, engaged, first_shot_in_cone_tick) " +
			"SELECT x.match_id, x.encounter_id, " +
			"CASE WHEN (x.first_damage_tick IS NOT NULL AND x.first_damage_tick <= x.start_tick + :engage * x.rate / 1000.0) OR (x.first_fire_tick IS NOT NULL AND x.first_fire_tick <= x.start_tick + :engage * x.rate / 1000.0) THEN 1 ELSE 0 END, " +
			"(SELECT MIN(s.tick) FROM aim_encounter_shots AS s WHERE s.match_id = x.match_id AND s.encounter_id = x.encounter_id AND s.tick >= x.start_tick AND s.tick <= x.start_tick + :engage * x.rate / 1000.0 AND s.crosshair_deg <= :cone) " +
			"FROM aim_encounters AS x WHERE x.match_id = :match_id",

		// Kill grace: an encounter of the same shooter, enemy and round covers the first damage tick
		// and ends no more than the grace before the kill.
		"INSERT INTO aim_kill_rules (match_id, seq, in_grace) " +
			"SELECT k.match_id, k.seq, CASE WHEN k.first_damage_tick IS NOT NULL AND EXISTS (SELECT 1 FROM encounters AS en WHERE en.match_id = k.match_id AND en.round = k.round AND en.shooter = k.shooter AND en.enemy = k.victim AND en.start_tick <= k.first_damage_tick AND en.end_tick + :grace * k.rate / 1000.0 >= k.kill_tick) THEN 1 ELSE 0 END " +
			"FROM aim_kills AS k WHERE k.match_id = :match_id",
	}
}
