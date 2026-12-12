package store

// matchScope is the match filter a counted-fold CTE puts on the column col:
// the one match bound as :match_id when set is "", or the matches of the set
// CTE named set (its match_id column). The per-match metrics and the profile
// set-form folds differ only here, so the counting rule is written once.
func matchScope(col, set string) string {
	if set == "" {
		return col + " = :match_id"
	}
	return col + " IN (SELECT match_id FROM " + set + ")"
}

// killsCountedCTEOver is the ONE copy of the kill fold that the kill metrics
// read: one k row per live kill event of the matches in scope, carrying the
// stored kill_credit flags of that event (analytics.KillCredit is the rule).
// kill_credit has a row per live kill only, so the inner join is the live
// filter (the post-match tail never reaches it). Each metric's outer filter
// picks what it counts: counts_as_kill (ek), assist_kind (ak), counts_as_death,
// team_kill, is_leaver_self_kill. set "" is the per-match form (:match_id); a
// set name is the set form the profile metrics read (see matchScope).
func killsCountedCTEOver(set string) string {
	return `k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, kc.counts_as_kill, kc.team_kill, kc.counts_as_death, kc.is_leaver_self_kill, kc.assist_kind FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq WHERE ` + matchScope("e.match_id", set) + `)`
}

// killsCountedCTE is the per-match counted-kill fold (:match_id).
var killsCountedCTE = killsCountedCTEOver("")

// killsPlaceholder marks the counted-kill CTE inside a schema.sql metric expr.
const killsPlaceholder = "{{KILLS_CTE}}"

// killsCountedEKCTE is the counted-kill rule: the kills a metric counts are the
// k rows credited as a kill (counts_as_kill: not self, not team, not a leaver's
// disconnect self-kill). It follows killsCountedCTE in a metric's WITH list, as ek.
const killsCountedEKCTE = `ek AS (SELECT * FROM k WHERE counts_as_kill = 1)`

// killsEKPlaceholder marks the counted-kill rule inside a schema.sql metric expr.
const killsEKPlaceholder = "{{KILLS_EK}}"

// killsCountedAKCTE is the counted-assist rule: the k rows that credit an assist
// (assist_kind is 'plain' or 'flash', only on a counting kill). The flash split
// is a metric's own filter: assist_kind = 'plain' or = 'flash'. Shared by the
// assist metrics, so the rule is written once.
const killsCountedAKCTE = `ak AS (SELECT * FROM k WHERE assist_kind <> '')`

// killsAKPlaceholder marks the counted-assist CTE inside a schema.sql metric expr.
const killsAKPlaceholder = "{{KILLS_AK}}"

// killsCountedEKRCTE is the per-round kill count of the counted kills: one row
// per (match, round, attacker) with the number of counted kills, as ekr. The
// multi-kill rounds (two_k … five_k) fold it; it follows killsCountedEKCTE in a
// metric's WITH list.
const killsCountedEKRCTE = `ekr AS (SELECT match_id, round, attacker, COUNT(*) AS c FROM ek GROUP BY match_id, round, attacker)`

// killsEKRPlaceholder marks the per-round counted-kill count inside a schema.sql metric expr.
const killsEKRPlaceholder = "{{KILLS_EKR}}"

// killsRoundCTE is the kill fold of one round: the same k rows as
// killsCountedCTE, restricted to the round bound as :round. The round-grain
// kill metrics (raw_round_kills, raw_round_assists, raw_round_deaths and
// raw_round_survived) read it as their k CTE.
const killsRoundCTE = `k AS (SELECT e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, kc.counts_as_kill, kc.team_kill, kc.counts_as_death, kc.is_leaver_self_kill, kc.assist_kind FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq WHERE e.match_id = :match_id AND e.round = :round)`

// killsRoundPlaceholder marks the round-grain kill CTE inside a schema.sql metric expr.
const killsRoundPlaceholder = "{{KILLS_ROUND}}"
