package store

import "strings"

// damageCountedCTEOver is the ONE copy of the counted-damage fold: every live
// damage event of the matches in scope, joined to its damage_credit row (the
// which-damage-counts rule, analytics.DamageCredit) and to the attacker's and
// victim's sides. `dmg` carries the full column set and the credit flags
// (dc_counts, dc_team, dc_self, dc_converted); `edmg` is the counted damage
// (dc_counts = 1) that metrics fold (sum of capped_dmg, the damage_credit column, hit counts, utility by
// weapon, damage taken). A metric reads only the columns it needs from edmg. set "" is the per-match form
// (:match_id); a set name is the set form (see matchScope).
//
// schema.sql holds damagePlaceholder where the pair goes (the metric's own
// `WITH dmg AS (...), edmg AS (...)`); applySchema splices this text in.
func damageCountedCTEOver(set string) string {
	return `dmg AS (SELECT e.match_id, e.round, e.attacker, e.victim, e.weapon, dc.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side, dc.counts AS dc_counts, dc.team_damage AS dc_team, dc.self_damage AS dc_self, dc.converted AS dc_converted FROM events e JOIN damage_credit dc ON dc.match_id = e.match_id AND dc.seq = e.seq {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE ` + matchScope("e.match_id", set) + ` AND {{LIVE_EVENT:e:damage}}), edmg AS (SELECT * FROM dmg WHERE dc_counts = 1)`
}

// damageCountedCTE is the per-match counted-damage fold (:match_id).
var damageCountedCTE = damageCountedCTEOver("")

// damagePlaceholder marks the counted-damage pair inside a schema.sql metric expr.
const damagePlaceholder = "{{DAMAGE_CTE}}"

// damageRoundCTE is the counted-damage pair of one round: the counted-damage rule
// of damageCountedCTE restricted to the round bound as :round (raw_round_dmg and
// raw_round_util_dmg read it as their WITH list, then aggregate it per player).
const damageRoundCTE = `dmg AS ( SELECT e.round, e.attacker, e.victim, e.weapon, dc.capped_dmg, e.detail_json, sa.side AS a_side, sv.side AS v_side, dc.counts AS dc_counts FROM events e JOIN damage_credit dc ON dc.match_id = e.match_id AND dc.seq = e.seq {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE e.match_id = :match_id AND {{LIVE_EVENT:e:damage}} AND e.round = :round ), edmg_r AS ( SELECT * FROM dmg WHERE dc_counts = 1 )`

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

// flashPairCTE is the flash → blind link (DESIGN 4.7; the blind-to-flash window is
// measured FROM DETONATION). The pairing AND the blind rule are STORED: utility_flash_blinds
// holds one row per qualifying blind — the blind paired with its NEAREST same-thrower flash
// detonation at or before the blind's tick whose inclusive [detonation, detonation + 5 s]
// window covers it, so a blind inside two overlapping windows pairs with the nearer one
// only (one fseq per row, never a second row for an overlapping flash) — with the floor
// flag (counts), the capped
// (flash, victim) blind time (capped_ms) and the kill that followed the blind
// (killed, killer_is_thrower, killer_on_thrower_side, kill_seq) — analytics.FlashBlinds,
// written at analyze time — so this is a thin read. fl is the match's flash detonations
// (utility_events kind 'flash'; every one, paired or not). fb adds only the sides of the
// thrower and victim and a missing duration read as 0. The metrics add their own enemy/team/self
// filter and victim <> ”.
const flashPairCTE = `fl AS (SELECT u.match_id AS match_id, u.round AS round, u.seq AS fseq, u.thrower AS thrower, st.side AS t_side FROM utility_events AS u LEFT JOIN round_player_sides AS st ON st.match_id = u.match_id AND st.round = u.round AND st.steam_id = u.thrower WHERE u.match_id = :match_id AND u.kind = 'flash'), fb AS (SELECT fl.fseq AS fseq, fl.match_id AS match_id, fl.round AS round, fl.thrower AS thrower, fl.t_side AS t_side, b.flash_end_tick AS dend, b.victim AS victim, b.blind_tick AS btick, COALESCE(b.dur_ms, 0) AS dur, b.counts AS floor_ok, b.capped_ms AS capped_ms, b.killed_while_blind AS killed, b.killer_is_thrower AS killer_is_thrower, b.killer_on_thrower_side AS killer_on_thrower_side, b.kill_seq AS kill_seq, b.assist_seq AS assist_seq, sa.side AS a_side, sv.side AS v_side FROM fl JOIN utility_flash_blinds AS b ON b.match_id = fl.match_id AND b.flash_seq = fl.fseq {{SIDE_JOIN:sa:b:thrower}} {{SIDE_JOIN:sv:b:victim}})`

// flashPairCTEOver is flashPairCTE over the matches in scope: the per-match form (set "")
// binds :match_id, a set name reads the matches of that CTE (see matchScope). Only the fl
// read carries the match filter; fb reaches the matches through fl's flash rows.
func flashPairCTEOver(set string) string {
	if set == "" {
		return flashPairCTE
	}
	return strings.ReplaceAll(flashPairCTE, "u.match_id = :match_id", matchScope("u.match_id", set))
}

// flashPairPlaceholder marks the flash-blind link inside a schema.sql metric expr.
const flashPairPlaceholder = "{{FLASH_PAIR_CTE}}"
