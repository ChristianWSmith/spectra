package store

import "strings"

// damageCountedCTEOver is the ONE copy of the counted-damage fold: every damage
// event of the matches in scope outside post-match time, joined to the attacker's
// and victim's sides, with self-damage and same-side (team) damage dropped. `dmg`
// carries the full column set, `edmg` is the counted damage that metrics fold
// (sum of capped_dmg, hit counts, utility by weapon, damage taken). A metric
// reads only the columns it needs from edmg. set "" is the per-match form
// (:match_id); a set name is the set form (see matchScope).
//
// schema.sql holds damagePlaceholder where the pair goes (the metric's own
// `WITH dmg AS (...), edmg AS (...)`); applySchema splices this text in.
func damageCountedCTEOver(set string) string {
	return `dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE ` + matchScope("e.match_id", set) + ` AND {{LIVE_EVENT:e:damage}}), edmg AS (SELECT * FROM dmg WHERE attacker <> '' AND attacker <> victim AND {{TEAM_FREE}})`
}

// damageCountedCTE is the per-match counted-damage fold (:match_id).
var damageCountedCTE = damageCountedCTEOver("")

// damagePlaceholder marks the counted-damage pair inside a schema.sql metric expr.
const damagePlaceholder = "{{DAMAGE_CTE}}"

// damageRoundCTE is the counted-damage pair of one round: the counted-damage rule
// of damageCountedCTE restricted to the round bound as :round (raw_round_dmg and
// raw_round_util_dmg read it as their WITH list, then aggregate it per player).
const damageRoundCTE = `dmg AS ( SELECT e.round, e.attacker, e.victim, e.weapon, e.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side FROM events e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id = :match_id AND {{LIVE_EVENT:e:damage}} AND e.round = :round ), edmg_r AS ( SELECT * FROM dmg WHERE attacker <> '' AND NOT (COALESCE(a_side,'') <> '' AND a_side = v_side) )`

// damageRoundPlaceholder marks the round-grain counted-damage pair inside a schema.sql metric expr.
const damageRoundPlaceholder = "{{DAMAGE_ROUND_CTE}}"

// blindCTE is the blind-event rows of a match (flash detonations: attacker and
// victim with their sides), as bl. enemies_flashed and flashed_times fold it.
const blindCTE = `bl AS (SELECT e.match_id, e.attacker, e.victim, sa.side AS a_side, sv.side AS v_side FROM events e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id = :match_id AND {{LIVE_EVENT:e:blind}})`

// blindPlaceholder marks the blind-event CTE inside a schema.sql metric expr.
const blindPlaceholder = "{{BLIND_CTE}}"

// utilityWeaponsSQL is the list of utility weapons (grenades and fire), as the
// body of an SQL IN list. The utility-damage metrics read it through
// utilityWeaponsPlaceholder, so the list is written once.
const utilityWeaponsSQL = "'HE Grenade', 'Flashbang', 'Smoke Grenade', 'Molotov', 'Incendiary Grenade', 'Decoy Grenade'"

// utilityWeaponsPlaceholder marks the utility-weapon list inside a schema.sql metric expr.
const utilityWeaponsPlaceholder = "{{UTILITY_WEAPONS}}"

// flashPairCTE links each flash detonation to the blinds it caused (DESIGN 4.7,
// owner ruling 2026-11-28: the blind-to-flash window is measured FROM DETONATION).
// Every threshold it reads is a {{CONST:...}} (metric_constants.go): the window,
// the 0.3 s floor, the 4.87 s cap and the default tick rate. fl is the match's flash
// detonations (utility_events kind 'flash'); fb pairs each detonation with the blinds
// its thrower applied in the same round in [dtick, dend]. A blind inside two
// overlapping windows pairs with both (one fseq per flash). fb carries floor_ok and
// cap_ms; the metrics add their own enemy/team/self filter.
const flashPairCTE = `fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side, u.tick AS dtick, u.tick + {{CONST:UTIL_FLASH_WINDOW_MS}} * COALESCE(NULLIF(m.tick_rate, 0), {{CONST:UTIL_DEFAULT_TICK_RATE}}) / 1000.0 AS dend FROM utility_events AS u JOIN matches AS m ON m.id = u.match_id LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), bn AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, CASE WHEN json_valid(e.detail_json) THEN COALESCE(CAST(json_extract(e.detail_json, '$.flashDurationMs') AS INTEGER), 0) ELSE 0 END AS dur, sa.side AS a_side, sv.side AS v_side FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id = :match_id AND {{LIVE_EVENT:e:blind}}), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, fl.dend AS dend, bn.victim AS victim, bn.tick AS btick, bn.dur AS dur, CASE WHEN bn.dur >= {{CONST:UTIL_BLIND_FLOOR_MS}} THEN 1 ELSE 0 END AS floor_ok, {{CONST:UTIL_BLIND_CAP_MS}} AS cap_ms, bn.a_side AS a_side, bn.v_side AS v_side FROM fl JOIN bn ON bn.match_id = fl.match_id AND bn.round = fl.round AND bn.attacker = fl.thrower AND bn.tick >= fl.dtick AND bn.tick <= fl.dend)`

// flashPairPlaceholder marks the flash-blind link inside a schema.sql metric expr.
const flashPairPlaceholder = "{{FLASH_PAIR_CTE}}"

// flashPairCTEOver is flashPairCTE over the matches in scope: the per-match form (set "")
// binds :match_id, a set name reads the matches of that CTE (see matchScope). Only the two
// match filters differ between the forms (the fl and bn reads).
func flashPairCTEOver(set string) string {
	if set == "" {
		return flashPairCTE
	}
	s := strings.ReplaceAll(flashPairCTE, "u.match_id = :match_id", matchScope("u.match_id", set))
	return strings.ReplaceAll(s, "e.match_id = :match_id", matchScope("e.match_id", set))
}
