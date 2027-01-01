package analytics

import (
	"strings"
)

// clutchOracleSQL is the clutch SQL the stored clutches table replaced (the
// HEAD ClutchRows statement, kept as the equivalence oracle only: nothing in
// production runs it). aliveOracleTemplate and clutchOracleTemplate are the
// verbatim HEAD bodies (aliveBodyTemplate, clutchBodyTemplate); the side domain
// and the match scope are written in by clutchOracleSQL.
const aliveOracleTemplate = `kt AS (SELECT DISTINCT e.match_id AS match_id, e.round AS round, e.tick AS tick FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq WHERE {{SCOPE_E}} AND kc.counts_as_death = 1),
{{SIDE_DOMAIN}},
alv AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, rs.side AS side, rs.steam_id AS steam_id FROM kt JOIN round_player_sides rs ON rs.match_id = kt.match_id AND rs.round = kt.round LEFT JOIN rounds ro ON ro.match_id = kt.match_id AND ro.number = kt.round WHERE NOT EXISTS (SELECT 1 FROM events k JOIN kill_credit kc ON kc.match_id = k.match_id AND kc.seq = k.seq WHERE k.match_id = kt.match_id AND k.round = kt.round AND kc.counts_as_death = 1 AND k.victim = rs.steam_id AND k.tick <= kt.tick) AND NOT EXISTS (SELECT 1 FROM events dc WHERE dc.match_id = kt.match_id AND dc.kind = 'player_disconnect' AND dc.attacker = rs.steam_id AND dc.tick >= ro.start_tick AND dc.tick <= kt.tick)),
cnt AS (SELECT kt.match_id AS match_id, kt.round AS round, kt.tick AS tick, sd.side AS side, (SELECT COUNT(*) FROM alv WHERE alv.match_id = kt.match_id AND alv.round = kt.round AND alv.tick = kt.tick AND alv.side = sd.side) AS n FROM kt CROSS JOIN sd)`

const clutchOracleTemplate = `cand AS (SELECT a.match_id AS match_id, a.round AS round, a.tick AS tick, a.side AS side, b.n AS opp, (SELECT al.steam_id FROM alv al WHERE al.match_id = a.match_id AND al.round = a.round AND al.tick = a.tick AND al.side = a.side) AS solo FROM cnt a JOIN cnt b ON b.match_id = a.match_id AND b.round = a.round AND b.tick = a.tick AND b.side <> a.side WHERE a.n = 1 AND b.n >= 1),
starts AS (SELECT match_id, round, solo, side, MIN(tick) AS start_tick, opp AS size FROM cand GROUP BY match_id, round, solo, side),
deaths AS (SELECT e.match_id AS match_id, e.round AS round, e.victim AS solo, MIN(e.tick) AS dtick FROM events e JOIN kill_credit kc ON kc.match_id = e.match_id AND kc.seq = e.seq WHERE {{SCOPE_E}} AND kc.counts_as_death = 1 GROUP BY e.match_id, e.round, e.victim),
wont AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, MIN(z.tick) AS wtick FROM starts s JOIN cnt z ON z.match_id = s.match_id AND z.round = s.round AND z.side <> s.side AND z.n = 0 AND z.tick > s.start_tick GROUP BY s.match_id, s.round, s.solo),
ended AS (SELECT s.match_id AS match_id, s.round AS round, s.solo AS solo, s.side AS side, s.start_tick AS start_tick, s.size AS size, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN 'lost' WHEN w.wtick IS NOT NULL THEN 'won' ELSE 'round' END AS how, CASE WHEN d.dtick IS NOT NULL AND (w.wtick IS NULL OR d.dtick <= w.wtick) THEN d.dtick WHEN w.wtick IS NOT NULL THEN w.wtick ELSE r.end_tick END AS end_tick, r.winner AS winner, r.equip_ct AS equip_ct, r.equip_t AS equip_t FROM starts s LEFT JOIN deaths d ON d.match_id = s.match_id AND d.round = s.round AND d.solo = s.solo LEFT JOIN wont w ON w.match_id = s.match_id AND w.round = s.round AND w.solo = s.solo JOIN rounds r ON r.match_id = s.match_id AND r.number = s.round),
clutch AS (SELECT e.match_id AS match_id, e.round AS round, e.solo AS steam_id, e.side AS side, e.start_tick AS start_tick, e.end_tick AS end_tick, e.size AS size, e.how AS how, CASE WHEN e.how = 'won' THEN 1 WHEN e.how = 'lost' THEN 0 WHEN e.winner = e.side THEN 1 ELSE 0 END AS won, CASE WHEN e.side = 'ct' THEN e.equip_ct ELSE e.equip_t END AS equip, (SELECT CASE WHEN bs.p >= 0 THEN CASE WHEN bs.en < 0 THEN 'planted' WHEN bs.ex = bs.en THEN 'exploded' ELSE 'defused' END WHEN bs.dr >= 0 AND bs.dr > bs.pu THEN 'dropped' ELSE 'carried' END FROM (SELECT COALESCE(MAX(CASE WHEN kind = 'bomb_plant' THEN tick END), -1) AS p, COALESCE(MAX(CASE WHEN kind IN ('bomb_explode', 'bomb_defuse') THEN tick END), -1) AS en, COALESCE(MAX(CASE WHEN kind = 'bomb_explode' THEN tick END), -1) AS ex, COALESCE(MAX(CASE WHEN kind = 'bomb_drop' THEN tick END), -1) AS dr, COALESCE(MAX(CASE WHEN kind = 'bomb_pickup' THEN tick END), -1) AS pu FROM events WHERE match_id = e.match_id AND round = e.round AND kind IN ('bomb_plant', 'bomb_explode', 'bomb_defuse', 'bomb_drop', 'bomb_pickup') AND tick <= e.start_tick) bs) AS bomb_state, (SELECT CASE WHEN COUNT(*) = 0 THEN 'null' ELSE '[' || group_concat(k.tick, ',') || ']' END FROM (SELECT ev.tick AS tick FROM events ev JOIN kill_credit kc ON kc.match_id = ev.match_id AND kc.seq = ev.seq WHERE ev.match_id = e.match_id AND ev.round = e.round AND kc.counts_as_kill = 1 AND ev.attacker = e.solo AND ev.tick > e.start_tick AND (ev.tick < e.end_tick OR (e.how <> 'lost' AND ev.tick <= CASE WHEN e.how = 'round' THEN COALESCE((SELECT MIN(n.start_tick) - 1 FROM rounds AS n WHERE n.match_id = e.match_id AND n.start_tick > e.start_tick), MAX(e.end_tick, (SELECT MAX(x.tick) FROM events AS x WHERE x.match_id = e.match_id))) ELSE e.end_tick END)) ORDER BY ev.tick) k) AS kill_ticks, (SELECT p.name FROM players p WHERE p.match_id = e.match_id AND p.steam_id = e.solo LIMIT 1) AS name FROM ended e)`

// clutchOracleRowsSQL reads the oracle's clutch CTE per match, one row per clutch
// with the columns the equivalence test compares.
func clutchOracleSQL() string {
	body := aliveOracleTemplate + ",\n" + clutchOracleTemplate
	body = strings.ReplaceAll(body, "{{SCOPE_E}}", "e.match_id = :match_id")
	body = strings.ReplaceAll(body, "{{SIDE_DOMAIN}}", "sd AS (SELECT 'ct' AS side UNION ALL SELECT 't')")
	return "WITH " + body + ` SELECT c.round, c.size, c.steam_id, c.side, COALESCE(c.name, '') AS name, c.start_tick, c.end_tick, c.how, c.bomb_state, c.equip, c.won, c.kill_ticks FROM clutch c ORDER BY c.round, c.start_tick`
}
