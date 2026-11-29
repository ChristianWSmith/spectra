package metrics

import (
	"context"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The Profile's window and baseline read (DESIGN 3.1, 3.2; IMPLEMENTATION
// Phase 3 item 2). The P1 summary is computed live from the player's raw match
// rows, once for the selected window and once for the baseline set, so a
// changed window or baseline recalculates it. Nothing here is stored: the
// statements are Go constants, not builtin metric rows, and they read only
// player_stats and matches (the metric-readable allowlist).
//
// The window-minus-baseline difference of win rate is a metric too: the
// statement profileLiveWinRateDeltaSQL computes both sets in one statement and
// returns their difference (NULL when either set has no rate). The view only
// displays it.
//
// Ordering: the window is the N most recent of the player's matches after the
// map and side filters. "Most recent" is the reverse of the series order
// (GetPlayerMetricSeries): known patch numbers descending, unknown patches
// (patch_version 0) first, then extracted_at descending, then id descending.
// A match is never in its own baseline: the baseline selects ranks outside
// the window by construction.

// profileLiveRanked is the player's matches, most recent first, as a CTE.
const profileLiveRanked = `WITH mine AS (
	SELECT ps.won AS won,
		ROW_NUMBER() OVER (
			ORDER BY (m.patch_version = 0) DESC, m.patch_version DESC,
				m.extracted_at DESC, m.id DESC
		) AS rn
	FROM player_stats ps
	JOIN matches m ON m.id = ps.match_id
	WHERE ps.steam_id = :steam_id
		AND (:map = 'all' OR m.map = :map)
		AND (:side = 'all' OR ps.side = :side)
)`

// profileLiveWindowSQL is the selected window: the N most recent matches
// ('all' is every match). The two P1 cells are one row each, keyed by dim.
const profileLiveWindowSQL = profileLiveRanked + `
SELECT :steam_id AS subject_key, 'matches' AS dim, 1.0 * COUNT(*) AS value
FROM mine WHERE rn <= CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
UNION ALL
SELECT :steam_id, 'win_rate', 1.0 * SUM(won) / NULLIF(COUNT(*), 0)
FROM mine WHERE rn <= CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END`

// profileLiveBaselineSQL is the baseline set for :baseline: all_other and
// same_map are the matches outside the window (same_map already carries the
// map filter); previous is the equal-length window just before it. 'none'
// selects nothing, and RunProfileLive does not run it.
const profileLiveBaselineSQL = profileLiveRanked + `,
base AS (
	SELECT won FROM mine
	WHERE CASE :baseline
		WHEN 'all_other' THEN rn > CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN 'same_map' THEN rn > CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN 'previous' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER)
		ELSE 0 END
)
SELECT :steam_id AS subject_key, 'matches' AS dim, 1.0 * COUNT(*) AS value FROM base
UNION ALL
SELECT :steam_id, 'win_rate', 1.0 * SUM(won) / NULLIF(COUNT(*), 0) FROM base`

// profileLiveWinRateDeltaSQL is the metric: the window's win rate minus the
// baseline's win rate, from the same ranked matches and the same binds as the
// two sets above. One row, dim ”. The subtraction is NULL when either side
// has no matches (its rate has an empty denominator).
const profileLiveWinRateDeltaSQL = profileLiveRanked + `,
window_set AS (
	SELECT won FROM mine
	WHERE rn <= CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
),
baseline_set AS (
	SELECT won FROM mine
	WHERE CASE :baseline
		WHEN 'all_other' THEN rn > CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN 'same_map' THEN rn > CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN 'previous' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER)
		ELSE 0 END
)
SELECT :steam_id AS subject_key, '' AS dim,
	(SELECT 1.0 * SUM(won) / NULLIF(COUNT(*), 0) FROM window_set)
	- (SELECT 1.0 * SUM(won) / NULLIF(COUNT(*), 0) FROM baseline_set) AS value`

// ProfileSet is one set of P1 summary values: the match count of the set and
// its win rate. A rate is nil when its denominator is empty (no data is never
// a zero). Win rate is a fraction (0..1), the stored percent convention.
type ProfileSet struct {
	Matches int      `json:"matches"`
	WinRate *float64 `json:"winRate"`
}

// ProfileScopeValues is the window and, when the scope selects one, the
// baseline set. Baseline is nil for baseline 'none'. WinRateDelta is the
// metric window win rate minus baseline win rate; nil when there is no
// baseline or either rate is empty.
type ProfileScopeValues struct {
	Window       ProfileSet  `json:"window"`
	Baseline     *ProfileSet `json:"baseline"`
	WinRateDelta *float64    `json:"winRateDelta"`
}

// RunProfileLive evaluates the P1 summary for scope.SteamID: the window set,
// and the baseline set and their win-rate difference unless scope.Baseline is
// 'none'. Map, side and the window count apply as the scope gives them; mode
// is 'all' (no mode column exists yet) and is not read by the statements.
func RunProfileLive(ctx context.Context, st *store.Store, scope LiveScope) (ProfileScopeValues, error) {
	var out ProfileScopeValues
	win, err := runProfileSet(ctx, st, profileLiveWindowSQL, scope)
	if err != nil {
		return out, err
	}
	out.Window = win
	if scope.Baseline == BaselineNone {
		return out, nil
	}
	base, err := runProfileSet(ctx, st, profileLiveBaselineSQL, scope)
	if err != nil {
		return out, err
	}
	out.Baseline = &base
	delta, err := runProfileDelta(ctx, st, scope)
	if err != nil {
		return out, err
	}
	out.WinRateDelta = delta
	return out, nil
}

// runProfileSet runs one set statement and folds its dim rows into a ProfileSet.
func runProfileSet(ctx context.Context, st *store.Store, expr string, scope LiveScope) (ProfileSet, error) {
	var set ProfileSet
	rows, err := RunLive(ctx, st, expr, scope)
	if err != nil {
		return set, err
	}
	for _, r := range rows {
		switch r.Dim {
		case "matches":
			if r.Value != nil {
				set.Matches = int(*r.Value)
			}
		case "win_rate":
			set.WinRate = r.Value
		}
	}
	return set, nil
}

// runProfileDelta runs the win-rate difference metric for scope and returns
// its value (nil when the statement's value is NULL).
func runProfileDelta(ctx context.Context, st *store.Store, scope LiveScope) (*float64, error) {
	rows, err := RunLive(ctx, st, profileLiveWinRateDeltaSQL, scope)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, nil
	}
	return rows[0].Value, nil
}
