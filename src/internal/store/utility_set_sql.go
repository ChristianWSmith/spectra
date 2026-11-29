package store

import "strings"

// flashPairSetCTE is flashPairCTE restricted to the matches of the set CTE set
// (see matchScope). Its two per-match binds become set filters; the rest of the
// text is the per-match flash link unchanged, so the flash rules are written once.
// set "" is the per-match form and returns flashPairCTE's text.
func flashPairSetCTE(set string) string {
	return strings.NewReplacer(
		"u.match_id = :match_id", matchScope("u.match_id", set),
		"e.match_id = :match_id", matchScope("e.match_id", set),
	).Replace(flashPairCTE)
}

// UtilitySetFold is the utility fold of the matches named by the set CTE set, in
// macro form (a live statement expands it with ExpandMetricMacros). It defines:
//
//   - fl, bn, fb: the flash-to-blind link (flashPairSetCTE), one fb row per
//     (flash, blind) pair, with match_id;
//   - kk: the kill events of the set (attacker and victim with their sides),
//     the rows the blind-kill and flash-assist rules read, with match_id;
//   - dmgu: the counted damage events of the set (self and team damage dropped),
//     with tick, the rows the en-route utility damage reads;
//   - dinv: the list value of the utility held at each death, per (match, round,
//     player), the numerator of the unused utility rule.
//
// Each rule is the per-match metric's rule: the same filters, summed per match.
func UtilitySetFold(set string) string {
	return flashPairSetCTE(set) +
		`, kk AS (SELECT e.match_id AS match_id, e.round AS round, e.tick AS tick, e.attacker AS attacker, e.victim AS victim, sa.side AS a_side, sv.side AS v_side FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE ` + matchScope("e.match_id", set) + ` AND {{LIVE_EVENT:e:kill}} AND e.attacker <> '' AND e.victim <> '' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side))` +
		`, dmgu AS (SELECT e.match_id AS match_id, e.round AS round, e.attacker AS attacker, e.victim AS victim, e.weapon AS weapon, e.capped_dmg AS capped_dmg, e.tick AS tick FROM events AS e {{SIDE_JOIN:sa:e:attacker}} {{SIDE_JOIN:sv:e:victim}} WHERE ` + matchScope("e.match_id", set) + ` AND e.kind = 'damage' AND e.post_match = 0 AND e.attacker <> '' AND e.attacker <> e.victim AND NOT (COALESCE(sa.side, '') <> '' AND sa.side = sv.side))` +
		`, dinv AS (SELECT match_id, round, steam_id, SUM(CASE item WHEN 'Flashbang' THEN {{CONST:UTIL_PRICE_FLASH}} WHEN 'Smoke Grenade' THEN {{CONST:UTIL_PRICE_SMOKE}} WHEN 'HE Grenade' THEN {{CONST:UTIL_PRICE_HE}} WHEN 'Molotov' THEN {{CONST:UTIL_PRICE_MOLOTOV}} WHEN 'Incendiary Grenade' THEN {{CONST:UTIL_PRICE_INCENDIARY}} WHEN 'Decoy Grenade' THEN {{CONST:UTIL_PRICE_DECOY}} END) AS price FROM death_inventory WHERE ` + matchScope("match_id", set) + ` AND kind = 'util' GROUP BY match_id, round, steam_id)`
}
