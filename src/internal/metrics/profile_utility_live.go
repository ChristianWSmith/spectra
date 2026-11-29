package metrics

import "github.com/ChristianWSmith/spectra/internal/store"

// The P7 utility cells on the live path. Each cell's ratio over one set is the
// career cell's rule written over the set's matches (the per-match metric's
// numerator and denominator, summed over the set, then divided), the same
// pooling the P1 set-form cells use. The folds are store.UtilitySetFold (flash
// links, kills, en-route damage, death inventory) plus profileKillsSetFold (the
// counted kills, k, for the unused utility rule).
//
// Flash rules, as the per-match metrics: a flash success is a flash with a blind
// of 0.3 s or more on an enemy; an enemy blind is one distinct (victim, blind
// tick) of such a blind; blind time sums each enemy's blinds per flash, capped
// at 4.87 s, with no floor. Blind kills and flash assists count the kills of the
// flasher's blinded enemies in the 5 s window after the blind, once per kill.
// Self-flashes count the flasher's blinds on the flasher.

// profileUtilityFolds is the fold text of every P7 cell: the counted kills and
// the utility fold, both over the union of the window and baseline matches.
var profileUtilityFolds = profileKillsSetFold + ",\n" + expandProfileFold(store.UtilitySetFold("union_set"))

// fbEnemy is the rule every flash blind rows of the flasher's enemies share: not
// a team blind, a victim other than the flasher and the empty victim excluded.
const fbEnemy = `NOT (COALESCE(fb.a_side, '') <> '' AND fb.a_side = fb.v_side) AND fb.victim <> '' AND fb.victim <> fb.thrower`

// utilFlashes is the flasher's flashes thrown in the set (flashes_thrown).
func utilFlashes(set string) string {
	return "(SELECT COUNT(*) FROM utility_events u JOIN " + set + " s ON s.match_id = u.match_id WHERE u.kind = 'flash' AND u.thrower = :steam_id)"
}

// utilSuccesses is the flasher's flashes that blinded an enemy for 0.3 s or more
// (match_flash_successes): distinct flashes per match.
func utilSuccesses(set string) string {
	return "(SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, fb.fseq FROM fb JOIN " + set + " s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND " + fbEnemy + " AND fb.floor_ok = 1))"
}

// utilEnemyBlinds is the flasher's distinct enemy blinds of 0.3 s or more
// (match_enemies_blinded): distinct (victim, blind tick) per match.
func utilEnemyBlinds(set string) string {
	return "(SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, fb.victim, fb.btick FROM fb JOIN " + set + " s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND " + fbEnemy + " AND fb.floor_ok = 1))"
}

// utilBlindMs is the flasher's enemy blind time in ms (match_enemy_blind_ms): per
// match and flash, each enemy's summed blind time capped at the cap.
func utilBlindMs(set string) string {
	return "(SELECT COALESCE(SUM(b.d), 0) FROM (SELECT CASE WHEN SUM(fb.dur) > MAX(fb.cap_ms) THEN MAX(fb.cap_ms) ELSE SUM(fb.dur) END AS d FROM fb JOIN " + set + " s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND NOT (COALESCE(fb.a_side, '') <> '' AND fb.a_side = fb.v_side) AND fb.victim <> '' AND fb.victim <> fb.thrower GROUP BY fb.match_id, fb.fseq, fb.victim) b)"
}

// utilBlindKills is the flasher's kills of blinded enemies (blind_kills): distinct
// (victim, kill tick) per match, the kill by the flasher inside the blind.
func utilBlindKills(set string) string {
	return "(SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, kk.tick, kk.victim FROM fb JOIN kk ON kk.match_id = fb.match_id AND kk.round = fb.round AND kk.attacker = fb.thrower AND kk.victim = fb.victim AND kk.tick >= fb.btick AND kk.tick <= fb.dend JOIN " + set + " s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND " + fbEnemy + "))"
}

// utilFlashAssists is the flasher's flash assists (flash_assists): distinct
// (victim, kill tick) per match, a kill by a teammate of the flasher inside the
// blind.
func utilFlashAssists(set string) string {
	return "(SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, kk.tick, kk.victim FROM fb JOIN kk ON kk.match_id = fb.match_id AND kk.round = fb.round AND kk.victim = fb.victim AND kk.attacker <> fb.thrower AND kk.a_side = fb.t_side AND kk.tick >= fb.btick AND kk.tick <= fb.dend JOIN " + set + " s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND COALESCE(fb.t_side, '') <> '' AND " + fbEnemy + "))"
}

// utilSelfFlashes is the flasher's self-flashes (self_flashes): distinct blind
// ticks per match on the flasher, no duration floor.
func utilSelfFlashes(set string) string {
	return "(SELECT COUNT(*) FROM (SELECT DISTINCT fb.match_id, fb.btick FROM fb JOIN " + set + " s ON s.match_id = fb.match_id WHERE fb.thrower = :steam_id AND fb.victim = fb.thrower))"
}

// utilHEDamage is the flasher's HE damage (match_he_damage); utilHEThrown is the
// HE detonations (he_thrown).
func utilHEDamage(set string) string {
	return "(SELECT COALESCE(SUM(ue.damage), 0) FROM utility_events ue JOIN " + set + " s ON s.match_id = ue.match_id WHERE ue.kind = 'he' AND ue.thrower = :steam_id)"
}

func utilHEThrown(set string) string {
	return "(SELECT COUNT(*) FROM utility_events ue JOIN " + set + " s ON s.match_id = ue.match_id WHERE ue.kind = 'he' AND ue.thrower = :steam_id)"
}

// utilPost and utilEnRoute are the flasher's utility damage: the HE, molotov and
// incendiary detonation damage (utilPost) plus the en-route hits of each
// utility kind to its weapon (utilEnRoute), the stored match_utility_damage.
func utilPost(set string) string {
	return "(SELECT COALESCE(SUM(ue.damage), 0) FROM utility_events ue JOIN " + set + " s ON s.match_id = ue.match_id WHERE ue.kind IN ('he', 'molotov') AND ue.thrower = :steam_id)"
}

func utilEnRoute(set string) string {
	return "(SELECT COALESCE(SUM(d.capped_dmg), 0) FROM utility_events ue JOIN " + set + " s ON s.match_id = ue.match_id JOIN dmgu d ON d.match_id = ue.match_id AND d.round = ue.round AND d.attacker = ue.thrower AND d.tick >= ue.throw_tick AND d.tick < ue.tick AND ue.throw_tick > 0 WHERE ue.thrower = :steam_id AND ((ue.kind = 'he' AND d.weapon = 'HE Grenade') OR (ue.kind = 'molotov' AND d.weapon IN ('Molotov', 'Incendiary Grenade')) OR (ue.kind = 'flash' AND d.weapon = 'Flashbang') OR (ue.kind = 'smoke' AND d.weapon = 'Smoke Grenade') OR (ue.kind = 'decoy' AND d.weapon = 'Decoy Grenade')))"
}

// utilRounds is the player's rounds recorded in the set (match_rounds).
func utilRounds(set string) string {
	return "(SELECT COUNT(*) FROM player_round_stats r JOIN " + set + " s ON s.match_id = r.match_id WHERE r.steam_id = :steam_id)"
}

// utilUnused is the list value of the utility held at the player's counted
// deaths (match_unused_utility_value): the kill rows of the victim, each with the
// price of the victim's utility that round.
func utilUnused(set string) string {
	return "(SELECT COALESCE(SUM(COALESCE(dp.price, 0)), 0) FROM k JOIN " + set + " s ON s.match_id = k.match_id LEFT JOIN dinv dp ON dp.match_id = k.match_id AND dp.round = k.round AND dp.steam_id = k.victim WHERE k.victim = :steam_id)"
}

// utilRate is a career ratio over one set: num over den, NULL when den is 0.
func utilRate(num, den func(set string) string) func(set string) string {
	return func(set string) string {
		return "(SELECT 1.0 * " + num(set) + " / NULLIF(" + den(set) + ", 0))"
	}
}

// utilCount is a count over one set, NULL when the set has no matches (a count
// of an empty set is no value, not a zero).
func utilCount(count func(set string) string) func(set string) string {
	return func(set string) string {
		return "(SELECT CASE WHEN (SELECT COUNT(*) FROM " + set + ") = 0 THEN NULL ELSE " + count(set) + " END)"
	}
}

// profileUtilityCellDeltas are the P7 utility cells with a live baseline, by
// metric name. The rate cells are the career ratio over each set; the count
// cells (blind kills, flash assists, self-flashes) are a count over each set.
var profileUtilityCellDeltas = []profileCellDelta{
	{"career_flash_success_rate", profileSetDelta(profileUtilityFolds,
		utilRate(utilSuccesses, utilFlashes))},
	{"career_enemies_blinded_per_flash", profileSetDelta(profileUtilityFolds,
		utilRate(utilEnemyBlinds, utilFlashes))},
	{"career_enemy_blind_time_per_flash", profileSetDelta(profileUtilityFolds,
		func(set string) string {
			return "(SELECT 1.0 * " + utilBlindMs(set) + " / 1000.0 / NULLIF(" + utilFlashes(set) + ", 0))"
		})},
	{"career_he_damage_per_he", profileSetDelta(profileUtilityFolds,
		utilRate(utilHEDamage, utilHEThrown))},
	{"career_utility_damage_per_round", profileSetDelta(profileUtilityFolds,
		func(set string) string {
			return "(SELECT 1.0 * (" + utilPost(set) + " + " + utilEnRoute(set) + ") / NULLIF(" + utilRounds(set) + ", 0))"
		})},
	{"career_unused_utility_per_round", profileSetDelta(profileUtilityFolds,
		utilRate(utilUnused, utilRounds))},
	{"career_blind_kills", profileSetDelta(profileUtilityFolds, utilCount(utilBlindKills))},
	{"career_flash_assists", profileSetDelta(profileUtilityFolds, utilCount(utilFlashAssists))},
	{"career_self_flashes", profileSetDelta(profileUtilityFolds, utilCount(utilSelfFlashes))},
}
