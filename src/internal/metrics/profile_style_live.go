package metrics

import "github.com/ChristianWSmith/spectra/internal/store"

// The P3 style cells on the live path (DESIGN.md 5.7). Each cell's ratio over one
// set is the career cell's rule written over the set's matches: the stored
// per-match inputs summed over the set, then divided, the same pooling the P1 and
// P7 cells use. A team total is the sum over every player with the subject's
// team key in the match, the subject included (the match_team_* rules).
//
// The inputs, and where each reads from:
//   - trade kills: player_stats.trade_kills; traded deaths: match_trade_opps.traded.
//   - kills: the counted kills (ek, store.KillsSetFold); assists: the counted
//     assists not flashed (ak, store.KillsAssistSetFold, assisted_flash = 0).
//   - damage: the counted damage (edmg, store.DamageSetFold).
//   - flash assists and blind kills: the P7 utility counts (profile_utility_live.go).
//   - opening attempts: kill_tags rows of kind 'opening' (a_steam or b_steam is
//     the subject).
//   - rounds: player_round_stats rows of the subject (utilRounds).
//
// Every row here has its inputs in the live sets' raw tables and folds, so each
// style row with a career metric has a live baseline.

// profileStyleFolds is the fold the style cells read: the counted kills and
// assists (k, ek, ak) over the union of the window and baseline matches, the
// counted damage (dmg, edmg), the utility fold, and the per-player per-match
// totals the team sums and the subject sums read (spk, spa, spd).
var profileStyleFolds = expandProfileFold(store.KillsAssistSetFold("union_set")) + ",\n" +
	`spk AS (SELECT match_id, attacker AS steam_id, COUNT(*) AS n FROM ek GROUP BY match_id, attacker),
spa AS (SELECT match_id, assister AS steam_id, COUNT(*) AS n FROM ak WHERE assisted_flash = 0 GROUP BY match_id, assister),
` + expandProfileFold(store.DamageSetFold("union_set")) + `,
spd AS (SELECT match_id, attacker AS steam_id, SUM(capped_dmg) AS n FROM edmg GROUP BY match_id, attacker),
` + expandProfileFold(store.UtilitySetFold("union_set"))

// styleSubjectSum is the subject's total of one per-player per-match fold (cte
// with columns match_id, steam_id, n) over the set's matches; 0 when none.
func styleSubjectSum(cte, set string) string {
	return "(SELECT COALESCE(SUM(x.n), 0) FROM " + cte + " x JOIN " + set + " s ON s.match_id = x.match_id WHERE x.steam_id = :steam_id)"
}

// styleTeamSum is the match_team_* total over the set's matches: for each match,
// the sum of the per-player totals of every player with the subject's team key
// (the subject included); a subject with no team key sums nothing.
func styleTeamSum(cte, set string) string {
	return "(SELECT COALESCE(SUM(COALESCE(x.n, 0)), 0) FROM player_stats me" +
		" JOIN " + set + " s ON s.match_id = me.match_id" +
		" JOIN player_stats t ON t.match_id = me.match_id AND t.team = me.team AND me.team <> ''" +
		" LEFT JOIN " + cte + " x ON x.match_id = t.match_id AND x.steam_id = t.steam_id" +
		" WHERE me.steam_id = :steam_id)"
}

// styleTradeKills and styleTradedDeaths are the subject's trade kills
// (player_stats.trade_kills) and traded deaths (match_trade_opps.traded, 0 when
// the row is absent), summed over the set.
func styleTradeKills(set string) string {
	return "(SELECT COALESCE(SUM(ps.trade_kills), 0) FROM player_stats ps JOIN " + set + " s ON s.match_id = ps.match_id WHERE ps.steam_id = :steam_id)"
}

func styleTradedDeaths(set string) string {
	return "(SELECT COALESCE(SUM(COALESCE(mto.traded, 0)), 0) FROM player_stats ps JOIN " + set + " s ON s.match_id = ps.match_id LEFT JOIN match_trade_opps mto ON mto.match_id = ps.match_id AND mto.steam_id = ps.steam_id WHERE ps.steam_id = :steam_id)"
}

// styleOpeningAttempts is the subject's opening engagements over the set: the
// kill_tags rows of kind 'opening' with a named pair, the subject on either side
// (the stored opening_attempts rule).
func styleOpeningAttempts(set string) string {
	return "(SELECT COUNT(*) FROM kill_tags kt JOIN " + set + " s ON s.match_id = kt.match_id WHERE kt.kind = 'opening' AND kt.a_steam <> '' AND kt.b_steam <> '' AND (kt.a_steam = :steam_id OR kt.b_steam = :steam_id))"
}

// styleTradeInvolvement is (trade kills + traded deaths) over the rounds of the
// set, NULL when the set has no rounds.
func styleTradeInvolvement(set string) string {
	return "(SELECT 1.0 * (" + styleTradeKills(set) + " + " + styleTradedDeaths(set) + ") / NULLIF(" + utilRounds(set) + ", 0))"
}

// styleKillAfterDeath is trade kills over the subject's kills, NULL with no kills.
func styleKillAfterDeath(set string) string {
	return "(SELECT 1.0 * " + styleTradeKills(set) + " / NULLIF(" + styleSubjectSum("spk", set) + ", 0))"
}

// styleUtilityEnabled is (flash assists + blind kills) over the team kills.
func styleUtilityEnabled(set string) string {
	return "(SELECT 1.0 * (" + utilFlashAssists(set) + " + " + utilBlindKills(set) + ") / NULLIF(" + styleTeamSum("spk", set) + ", 0))"
}

// styleDamageShare is the subject's damage over the team damage.
func styleDamageShare(set string) string {
	return "(SELECT 1.0 * " + styleSubjectSum("spd", set) + " / NULLIF(" + styleTeamSum("spd", set) + ", 0))"
}

// styleAssistShare is the subject's assists over the team assists.
func styleAssistShare(set string) string {
	return "(SELECT 1.0 * " + styleSubjectSum("spa", set) + " / NULLIF(" + styleTeamSum("spa", set) + ", 0))"
}

// styleOpeningAttemptRate is opening attempts per round over the set.
func styleOpeningAttemptRate(set string) string {
	return "(SELECT 1.0 * " + styleOpeningAttempts(set) + " / NULLIF(" + utilRounds(set) + ", 0))"
}

// profileStyleCellDeltas are the P3 style cells with a live baseline, by metric
// name (the career rows of StylePanel that have a career metric).
var profileStyleCellDeltas = []profileCellDelta{
	{"career_trade_involvement_per_round", profileSetDelta(profileStyleFolds, styleTradeInvolvement)},
	{"career_kill_after_death_share", profileSetDelta(profileStyleFolds, styleKillAfterDeath)},
	{"career_utility_enabled_kill_share", profileSetDelta(profileStyleFolds, styleUtilityEnabled)},
	{"career_damage_share", profileSetDelta(profileStyleFolds, styleDamageShare)},
	{"career_assist_share", profileSetDelta(profileStyleFolds, styleAssistShare)},
	{"career_opening_attempt_rate", profileSetDelta(profileStyleFolds, styleOpeningAttemptRate)},
}
