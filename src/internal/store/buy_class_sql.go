package store

// buyClassRoundsCTE is the per-round buy-class fold of one player (DESIGN.md 4.6): one row
// per round the subject played on a side that has a classified buy (round_side_classes),
// with the buy class (cls) and whether that side won (won). A round with no winner, or a
// side with no class, is not counted. The buy-class win rate and the eco and force rate
// both read it as their pr CTE, so the round rule is written once.
const buyClassRoundsCTE = `pr AS (SELECT rsc.class AS cls, CASE WHEN rd.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN rounds AS rd ON rd.match_id = me.match_id AND rd.number = me.round JOIN round_side_classes AS rsc ON rsc.match_id = me.match_id AND rsc.round = me.round AND rsc.side = me.side WHERE me.steam_id = :steam_id AND me.side <> '' AND rd.winner <> '' AND rsc.class <> '')`

// buyClassRoundsPlaceholder marks the buy-class round fold inside a schema.sql metric expr.
const buyClassRoundsPlaceholder = "{{BUY_CLASS_ROUNDS}}"
