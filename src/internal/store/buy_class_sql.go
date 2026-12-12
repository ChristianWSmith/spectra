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
// per round the subject played on a side with a recorded winner and a known verdict
// (round_side_classes.verdict, stored at analyze time by analytics.buyVerdict — NULL when
// either side's class is unknown). role is that stored verdict, won is whether the subject's
// side won. No buy-class rank is computed at read time.
const buyRoleRoundsCTE = `pr AS (SELECT rsc.verdict AS role, CASE WHEN rd.winner = me.side THEN 1 ELSE 0 END AS won FROM round_player_sides AS me JOIN matches AS m ON m.id = me.match_id AND {{READY_COND:m}} JOIN rounds AS rd ON rd.match_id = me.match_id AND rd.number = me.round JOIN round_side_classes AS rsc ON rsc.match_id = me.match_id AND rsc.round = me.round AND rsc.side = me.side WHERE me.steam_id = :steam_id AND me.side <> '' AND rd.winner <> '' AND rsc.verdict IS NOT NULL)`

// buyRoleRoundsPlaceholder marks the role round fold inside a schema.sql metric expr.
const buyRoleRoundsPlaceholder = "{{BUY_ROLE_ROUNDS}}"
