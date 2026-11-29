package store

// matchScope is the match filter a counted-fold CTE puts on the column col:
// the one match bound as :match_id when set is "", or the matches of the set
// CTE named set (its match_id column). The per-match metrics and the live
// set-form folds differ only here, so the counting rule is written once.
func matchScope(col, set string) string {
	if set == "" {
		return col + " = :match_id"
	}
	return col + " IN (SELECT match_id FROM " + set + ")"
}

// killsCountedCTEOver is the ONE copy of the counted-kill fold that the kill
// metrics read: every kill event of the matches in scope outside post-match
// time, joined to its killer's and victim's sides and assister's side, with the
// fake flag (a World self kill on the disconnect tick of the player who left: a
// death for that player, never a suicide). Its outer filters decide which kills a metric counts, so the CTE
// carries the full column set and a metric names only the columns it needs.
//
// The dc join is keyed by match and disconnect tick; the match-scoped DISTINCT
// keeps one row per kill. set "" is the per-match form (:match_id); a set name
// is the set form the live Profile cells read (see matchScope).
func killsCountedCTEOver(set string) string {
	return `k AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, {{FAKE_KILL}}, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e LEFT JOIN (SELECT DISTINCT match_id, attacker, tick FROM events WHERE ` + matchScope("match_id", set) + ` AND kind = 'player_disconnect') dc ON dc.match_id = e.match_id AND dc.attacker = e.victim AND dc.tick = e.tick {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} {{SIDE_JOIN:ss:e:assister}} WHERE ` + matchScope("e.match_id", set) + ` AND e.kind = 'kill' AND e.post_match = 0)`
}

// killsCountedCTE is the per-match counted-kill fold (:match_id).
var killsCountedCTE = killsCountedCTEOver("")

// KillsSetFold is the counted-kill fold of the matches named by the set CTE set,
// with the counted-kill rule (ek) after it, in macro form: a live statement
// expands it with store.ExpandMetricMacros. The same rules as the per-match
// kill metrics, restricted to the set.
func KillsSetFold(set string) string {
	return killsCountedCTEOver(set) + ", " + killsCountedEKCTE
}

// KillsAssistSetFold is KillsSetFold with the counted-assist rule (ak) after it,
// in macro form, for the set-form assist cells (the P3 assist and team totals).
func KillsAssistSetFold(set string) string {
	return KillsSetFold(set) + ", " + killsCountedAKCTE
}

// killsPlaceholder marks the counted-kill CTE inside a schema.sql metric expr.
const killsPlaceholder = "{{KILLS_CTE}}"

// killsCountedEKCTE is the counted-kill rule: the kills a metric counts are the
// k rows that are not self or team kills. It follows killsCountedCTE in a metric's WITH list, as ek.
const killsCountedEKCTE = `ek AS (SELECT * FROM k WHERE attacker <> '' AND attacker <> victim AND {{TEAM_FREE}})`

// killsEKPlaceholder marks the counted-kill rule inside a schema.sql metric expr.
const killsEKPlaceholder = "{{KILLS_EK}}"

// killsCountedAKCTE is the counted-assist rule: the k rows that credit an
// assist. A kill credits its assister unless the assister is the killer or the
// victim, the kill is not self or team, not fake (the leaver's disconnect
// self-kill, owner ruling 2026-11-28: no assist credit), and the assister is not on the
// victim's side. It follows killsCountedCTE in a metric's WITH list, as ak; the
// flash flag stays a metric's own filter (assisted_flash = 0 or = 1). Shared by
// the assist metrics, so the rule is written once.
const killsCountedAKCTE = `ak AS (SELECT * FROM k WHERE assister <> '' AND assister <> victim AND attacker <> '' AND attacker <> victim AND fake = 0 AND {{TEAM_FREE}} AND NOT (COALESCE(s_side, '') <> '' AND s_side = v_side))`

// killsAKPlaceholder marks the counted-assist CTE inside a schema.sql metric expr.
const killsAKPlaceholder = "{{KILLS_AK}}"

// killsCountedEKRCTE is the per-round kill count of the counted kills: one row
// per (match, round, attacker) with the number of counted kills, as ekr. The
// multi-kill rounds (two_k … five_k) fold it; it follows killsCountedEKCTE in a
// metric's WITH list.
const killsCountedEKRCTE = `ekr AS (SELECT match_id, round, attacker, COUNT(*) AS c FROM ek GROUP BY match_id, round, attacker)`

// killsEKRPlaceholder marks the per-round counted-kill count inside a schema.sql metric expr.
const killsEKRPlaceholder = "{{KILLS_EKR}}"

// killsRoundCTE is the counted-kill fold of one round: the same kill rows as
// killsCountedCTE, restricted to the round bound as :round. The round-grain
// kill metrics (raw_round_kills, raw_round_assists, raw_round_deaths and
// raw_round_survived) read it as their k CTE.
const killsRoundCTE = `k AS (SELECT e.round, e.attacker, e.victim, e.assister, e.weapon, e.headshot, e.assisted_flash, {{FAKE_KILL}}, sa.side AS a_side, sv.side AS v_side, ss.side AS s_side FROM events e {{DISCONNECT_JOIN}} {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} {{SIDE_JOIN:ss:e:assister}} WHERE e.match_id = :match_id AND {{LIVE_EVENT:e:kill}} AND e.round = :round)`

// killsRoundPlaceholder marks the round-grain kill CTE inside a schema.sql metric expr.
const killsRoundPlaceholder = "{{KILLS_ROUND}}"
