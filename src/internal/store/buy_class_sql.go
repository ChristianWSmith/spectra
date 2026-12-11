package store

// buyClassRoundsCTE is the per-round buy-class fold of one player (DESIGN.md 4.6): one row
// per round the subject played on a side that has a classified buy (round_side_classes),
// with the buy class (cls) and whether that side won (won). A round with no winner, or a
// side with no class, is not counted. The buy-class win rate and the eco and force rate
// both read it as their pr CTE, so the round rule is written once.
const buyClassRoundsCTE = `pr AS (SELECT rsc.class AS cls, CASE WHEN rd.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN matches AS m ON m.id = me.match_id AND {{READY_COND:m}} JOIN rounds AS rd ON rd.match_id = me.match_id AND rd.number = me.round JOIN round_side_classes AS rsc ON rsc.match_id = me.match_id AND rsc.round = me.round AND rsc.side = me.side WHERE me.steam_id = :steam_id AND me.side <> '' AND rd.winner <> '' AND rsc.class <> '')`

// buyClassRoundsPlaceholder marks the buy-class round fold inside a schema.sql metric expr.
const buyClassRoundsPlaceholder = "{{BUY_CLASS_ROUNDS}}"

// buyClassPlayedCTE is the per-round buy-class fold of one player for the count of rounds
// played: buyClassRoundsCTE without the recorded-winner rule. A round played is a round,
// won or not; the win rates keep buyClassRoundsCTE. cls is the only column.
const buyClassPlayedCTE = `pr AS (SELECT rsc.class AS cls FROM round_player_sides AS me JOIN matches AS m ON m.id = me.match_id AND {{READY_COND:m}} JOIN rounds AS rd ON rd.match_id = me.match_id AND rd.number = me.round JOIN round_side_classes AS rsc ON rsc.match_id = me.match_id AND rsc.round = me.round AND rsc.side = me.side WHERE me.steam_id = :steam_id AND me.side <> '' AND rsc.class <> '')`

// buyClassPlayedPlaceholder marks the played-round fold inside a schema.sql metric expr.
const buyClassPlayedPlaceholder = "{{BUY_CLASS_PLAYED}}"

// buyRoleRoundsCTE is the per-round favourite, underdog and even fold of one player: one row
// per round the subject played on a side, with a recorded winner and both sides' buy classes
// known (round_side_classes). role is 'favorite' when the subject's class ranks above the other
// side's, 'underdog' when below, 'even' when equal, and won is whether the subject's side won.
// The ranks are the buy hierarchy pistol < eco < hero < force < full (econ.js classRank).
const buyRoleRoundsCTE = `pr AS (SELECT CASE WHEN x.own_rank > x.opp_rank THEN 'favorite' WHEN x.own_rank < x.opp_rank THEN 'underdog' ELSE 'even' END AS role, x.won AS won FROM (SELECT {{BUY_RANK:own.class}} AS own_rank, {{BUY_RANK:opp.class}} AS opp_rank, CASE WHEN rd.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN matches AS m ON m.id = me.match_id AND {{READY_COND:m}} JOIN rounds AS rd ON rd.match_id = me.match_id AND rd.number = me.round JOIN round_side_classes AS own ON own.match_id = me.match_id AND own.round = me.round AND own.side = me.side JOIN round_side_classes AS opp ON opp.match_id = me.match_id AND opp.round = me.round AND opp.side = CASE me.side WHEN 'ct' THEN 't' ELSE 'ct' END WHERE me.steam_id = :steam_id AND me.side <> '' AND rd.winner <> '') AS x WHERE x.own_rank IS NOT NULL AND x.opp_rank IS NOT NULL)`

// buyRoleRoundsPlaceholder marks the role round fold inside a schema.sql metric expr.
const buyRoleRoundsPlaceholder = "{{BUY_ROLE_ROUNDS}}"
