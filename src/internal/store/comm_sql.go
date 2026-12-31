package store

// The communication (voice talk) fragment. Every comm metric of one match reads the same
// per-player rows, so the CTEs live here once and schema.sql holds commPlaceholder where
// they go: `WITH {{COMM_CTE}} SELECT …`.
//
// Readable matches only: comm_pr joins match_voice on status = 'present', and every other
// CTE starts from comm_pr or from segments of comm_pr's players, so an absent or unknown
// match yields no rows at all (no data, never zero).
//
// Team membership and side are the round's own facts: round_player_sides.team (the team key
// the TeamSides derivation stamps, stable across a half-time switch) and round_player_sides.side.
// Talk time is chunk_count * 10 ms (the segment's chunks), never end_tick - start_tick.
// comm_seg also carries each segment's start tick, anchor zone, live flag (0 when it starts
// in its round's freeze time) and after_death flag (1 when it starts at or after the speaker's
// death tick in its round). The zone and event metrics read the first two; the freeze-time and
// after-death metrics read the last two; the older metrics ignore them.
// comm_death is each player's death tick per round: the first counted death (kill_credit
// counts_as_death) with the player as victim. The round's end does not bound it: a segment
// belongs to the round it starts in, and a round owns every tick up to the next round's start.
//
// A call-out (one comm_segments row) counts as talking over teammates when a same-team
// teammate's call-out in the same round is already running when it starts:
// teammate start < own start < teammate end. Starts at the same tick and starts exactly at
// the teammate's end do not count. Each call-out is counted once however many teammates
// were talking. The teammate probe reads comm_segments by (match_id, round), so the cost
// stays per round, not per match.
const commCTE = `comm_death AS (` +
	`SELECT e.round AS round, e.victim AS steam_id, MIN(e.tick) AS tick ` +
	`FROM events AS e JOIN kill_credit AS kc ON kc.match_id = e.match_id AND kc.seq = e.seq ` +
	`WHERE e.match_id = :match_id AND kc.counts_as_death = 1 GROUP BY e.round, e.victim), ` +
	`comm_pr AS (` +
	`SELECT rps.round AS round, rps.steam_id AS steam_id, rps.side AS side, rps.team AS team ` +
	`FROM round_player_sides AS rps ` +
	`JOIN players AS p ON p.match_id = rps.match_id AND p.steam_id = rps.steam_id AND p.is_bot = 0 ` +
	`JOIN match_voice AS mv ON mv.match_id = rps.match_id AND mv.status = 'present' ` +
	`WHERE rps.match_id = :match_id), ` +
	`comm_seg AS (` +
	`SELECT cs.steam_id AS steam_id, cs.round AS round, pr.side AS side, pr.team AS team, cs.chunk_count AS chunks, ` +
	`cs.start_tick AS start_tick, cs.anchor_zone AS zone, ` +
	`CASE WHEN rd.freeze_end_tick IS NULL OR cs.start_tick >= rd.freeze_end_tick THEN 1 ELSE 0 END AS live, ` +
	`CASE WHEN dt.tick IS NOT NULL AND cs.start_tick >= dt.tick THEN 1 ELSE 0 END AS after_death, ` +
	`CASE WHEN pr.team <> '' AND EXISTS (` +
	`SELECT 1 FROM comm_segments AS t ` +
	`JOIN round_player_sides AS tr ON tr.match_id = t.match_id AND tr.round = t.round AND tr.steam_id = t.steam_id ` +
	`JOIN players AS tp ON tp.match_id = t.match_id AND tp.steam_id = t.steam_id AND tp.is_bot = 0 ` +
	`WHERE t.match_id = :match_id AND t.round = cs.round AND t.steam_id <> cs.steam_id ` +
	`AND tr.team = pr.team AND t.start_tick < cs.start_tick AND cs.start_tick < t.end_tick` +
	`) THEN 1 ELSE 0 END AS over ` +
	`FROM comm_segments AS cs ` +
	`JOIN comm_pr AS pr ON pr.round = cs.round AND pr.steam_id = cs.steam_id ` +
	`LEFT JOIN rounds AS rd ON rd.match_id = cs.match_id AND rd.number = cs.round ` +
	`LEFT JOIN comm_death AS dt ON dt.round = cs.round AND dt.steam_id = cs.steam_id ` +
	`WHERE cs.match_id = :match_id), ` +
	`comm_rounds AS (` +
	`SELECT steam_id AS steam_id, COUNT(*) AS rounds, ` +
	`SUM(CASE WHEN side = 'ct' THEN 1 ELSE 0 END) AS rounds_ct, ` +
	`SUM(CASE WHEN side = 't' THEN 1 ELSE 0 END) AS rounds_t ` +
	`FROM comm_pr GROUP BY steam_id), ` +
	`comm_tt AS (` +
	`SELECT round AS round, team AS team, SUM(chunks) AS chunks FROM comm_seg WHERE team <> '' GROUP BY round, team), ` +
	`comm_team AS (` +
	`SELECT pr.steam_id AS steam_id, COALESCE(SUM(tt.chunks), 0) AS chunks ` +
	`FROM comm_pr AS pr LEFT JOIN comm_tt AS tt ON tt.round = pr.round AND tt.team = pr.team ` +
	`GROUP BY pr.steam_id), ` +
	`comm_talk AS (` +
	`SELECT steam_id AS steam_id, SUM(chunks) AS chunks, ` +
	`SUM(CASE WHEN side = 'ct' THEN chunks ELSE 0 END) AS chunks_ct, ` +
	`SUM(CASE WHEN side = 't' THEN chunks ELSE 0 END) AS chunks_t, ` +
	`COUNT(*) AS calls, SUM(over) AS calls_over, ` +
	`SUM(CASE WHEN live = 0 THEN chunks ELSE 0 END) AS freeze_chunks, ` +
	`SUM(CASE WHEN after_death = 1 THEN chunks ELSE 0 END) AS dead_chunks ` +
	`FROM comm_seg GROUP BY steam_id), ` +
	`comm_me AS (` +
	`SELECT r.steam_id AS steam_id, r.rounds AS rounds, r.rounds_ct AS rounds_ct, r.rounds_t AS rounds_t, ` +
	`COALESCE(t.chunks, 0) AS chunks, COALESCE(t.chunks_ct, 0) AS chunks_ct, COALESCE(t.chunks_t, 0) AS chunks_t, ` +
	`COALESCE(tm.chunks, 0) AS team_chunks, COALESCE(t.calls, 0) AS calls, COALESCE(t.calls_over, 0) AS calls_over, ` +
	`COALESCE(t.freeze_chunks, 0) AS freeze_chunks, COALESCE(t.dead_chunks, 0) AS dead_chunks ` +
	`FROM comm_rounds AS r ` +
	`LEFT JOIN comm_talk AS t ON t.steam_id = r.steam_id ` +
	`LEFT JOIN comm_team AS tm ON tm.steam_id = r.steam_id)`

// commPlaceholder marks where the comm CTEs go inside a schema.sql metric expr.
const commPlaceholder = "{{COMM_CTE}}"
