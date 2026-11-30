package metrics

import (
	"context"
	"fmt"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The Profile's window and baseline read (DESIGN 3.1, 3.2; IMPLEMENTATION
// Phase 3 item 2). The P1 summary is computed live from the player's raw match
// rows, once for the selected window and once for the baseline set, so a
// changed window or baseline recalculates it. Nothing here is stored: the
// statements are Go constants, not builtin metric rows. The win-rate, KAST and
// opening cells read player_stats, player_round_stats and matches; the KPR, DPR,
// K/D, ADR and clutch cells read the set-form folds (events, rounds, round
// sides, player_ticks) over the same match sets. All are metric-readable tables.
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
	SELECT ps.match_id AS match_id, ps.won AS won,
		ps.entry_kills AS entry_kills, ps.entry_deaths AS entry_deaths,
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

// profileLiveMatchesSQL is the selected window's match ids: the same rows
// profileLiveWindowSQL counts, one row per match with the id as its dim (a
// live read takes each subject and dim once). The trend series keeps only these.
const profileLiveMatchesSQL = profileLiveRanked + `
SELECT :steam_id AS subject_key, CAST(match_id AS TEXT) AS dim, 1.0 AS value
FROM mine WHERE rn <= CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END`

// ProfileScopeMatchIDs returns the ids of the matches the scope's window
// selects, after its map and side filters. The baseline is ignored (the window
// set is the only one read). It runs on the live path, like RunProfileLive.
func ProfileScopeMatchIDs(ctx context.Context, st *store.Store, scope LiveScope) (map[int64]bool, error) {
	scope.Baseline = BaselineNone
	rows, err := RunLive(ctx, st, profileLiveMatchesSQL, scope)
	if err != nil {
		return nil, err
	}
	ids := map[int64]bool{}
	for _, r := range rows {
		id, err := strconv.ParseInt(r.Dim, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("couldn't read the scope's match ids: %w", err)
		}
		ids[id] = true
	}
	return ids, nil
}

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

// profileLiveNotableWinRateSQL is the notable-difference flag of the win-rate
// difference (DESIGN 3.3): 1 when the window's win rate differs from the
// baseline's by at least one population standard deviation of the player's own
// per-match win values in the baseline window, 0 otherwise. The baseline mean
// is the baseline's win rate (each match is 0 or 1). The sd is the population
// sd (the match z-score rule: sqrt of the mean squared deviation). NULL when the
// baseline is empty, its sd is zero (see the 1e-9 floor the z-score metrics use),
// or the window is empty. The 1e-9 slack keeps an exact one-sd difference from
// failing on float rounding. One row, dim ”. Its sd is taken over the same
// baseline set the win-rate delta reads.
const profileLiveNotableWinRateSQL = profileLiveRanked + `,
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
),
base AS (SELECT AVG(won) AS m FROM baseline_set),
base_sd AS (SELECT SQRT(AVG((b.won - base.m) * (b.won - base.m))) AS s FROM baseline_set b, base)
SELECT :steam_id AS subject_key, '' AS dim,
	CASE WHEN (SELECT COUNT(*) FROM window_set) > 0
		AND (SELECT COUNT(*) FROM baseline_set) > 0
		AND (SELECT s FROM base_sd) > 1e-9
		THEN CASE WHEN ABS(1.0 * (SELECT SUM(won) FROM window_set) / (SELECT COUNT(*) FROM window_set) - (SELECT m FROM base))
			>= (SELECT s FROM base_sd) - 1e-9 THEN 1.0 ELSE 0.0 END
	END AS value`

// profileLiveSetsSQL is the window set and the baseline set as two CTEs over
// the ranked matches: each row carries the match_id and the per-match columns
// the cell deltas read (won, entry_kills, entry_deaths). The same rank rules as
// the statements above; the baseline never contains a window match.
const profileLiveSetsSQL = profileLiveRanked + `,
window_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE rn <= CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
),
baseline_set AS (
	SELECT match_id, won, entry_kills, entry_deaths FROM mine
	WHERE CASE :baseline
		WHEN 'all_other' THEN rn > CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN 'same_map' THEN rn > CASE WHEN :window = 'all' THEN 2147483647 ELSE CAST(:window AS INTEGER) END
		WHEN 'previous' THEN rn > CAST(:window AS INTEGER) AND rn <= 2 * CAST(:window AS INTEGER)
		ELSE 0 END
)`

// profileLiveKastDeltaSQL is the KAST cell's metric (career_kast): the window's
// KAST flags over its rounds minus the baseline's, pooled over the rounds
// (SUM(kast) / COUNT(rounds) of player_round_stats, the career ratio's stored
// sums). NULL when either set has no rounds.
const profileLiveKastDeltaSQL = profileLiveSetsSQL + `
SELECT :steam_id AS subject_key, '' AS dim,
	(SELECT 1.0 * SUM(r.kast) / NULLIF(COUNT(*), 0)
		FROM player_round_stats r JOIN window_set w ON w.match_id = r.match_id
		WHERE r.steam_id = :steam_id)
	- (SELECT 1.0 * SUM(r.kast) / NULLIF(COUNT(*), 0)
		FROM player_round_stats r JOIN baseline_set b ON b.match_id = r.match_id
		WHERE r.steam_id = :steam_id) AS value`

// profileLiveOpeningDeltaSQL is the opening success cell's metric
// (career_opening_rate): the window's opening kills over its opening tags minus
// the baseline's, pooled over the matches (SUM(entry_kills) /
// SUM(entry_kills + entry_deaths)). NULL when a set has no opening tags.
const profileLiveOpeningDeltaSQL = profileLiveSetsSQL + `
SELECT :steam_id AS subject_key, '' AS dim,
	(SELECT 1.0 * SUM(entry_kills) / NULLIF(SUM(entry_kills) + SUM(entry_deaths), 0) FROM window_set)
	- (SELECT 1.0 * SUM(entry_kills) / NULLIF(SUM(entry_kills) + SUM(entry_deaths), 0) FROM baseline_set) AS value`

// The set-form folds of the cells below: the counted kill rows (k, ek), the
// counted damage rows (dmg, edmg) and the clutch rows, over the union of the
// window and baseline matches. The rules are the per-match metrics' rules
// (store.KillsSetFold and friends); each cell statement then reads one side at a
// time by joining its rows to window_set or baseline_set on match_id.
const profileLiveUnionSQL = `,
union_set AS (SELECT match_id FROM window_set UNION SELECT match_id FROM baseline_set)`

// expandProfileFold expands a store fold's macros (SIDE_JOIN, FAKE_KILL,
// TEAM_FREE) to the SQL the per-match metrics run. A fold that does not expand
// is a bug in the constant text, so it panics at package init.
func expandProfileFold(sql string) string {
	out, err := store.ExpandMetricMacros(sql)
	if err != nil {
		panic("profile live fold: " + err.Error())
	}
	return out
}

var (
	profileKillsSetFold  = expandProfileFold(store.KillsSetFold("union_set"))
	profileDamageSetFold = expandProfileFold(store.DamageSetFold("union_set"))
	profileClutchSetFold = store.ClutchSetFold("union_set")
)

// setAgg is one aggregate over a set-form fold's rows of one set: expr over the
// rows of src whose match is in the set named set, where filter holds.
func setAgg(expr, src, set, filter string) string {
	return fmt.Sprintf("(SELECT %s FROM %s r JOIN %s s ON s.match_id = r.match_id WHERE %s)", expr, src, set, filter)
}

// The ratio of each cell over one set, as a scalar expression. Each is the
// career cell's rule (its stored ratio, pooled over the set's matches): KPR
// kills over rounds, DPR deaths over rounds, K/D kills over max(deaths, 1),
// ADR counted damage over rounds, clutch win % won over clutches. A ratio
// with an empty denominator is NULL.
func kprRatio(set string) string {
	return "(SELECT 1.0 * " + setAgg("COUNT(*)", "ek", set, "r.attacker = :steam_id") +
		" / NULLIF(" + setAgg("COUNT(*)", "player_round_stats", set, "r.steam_id = :steam_id") + ", 0))"
}

func dprRatio(set string) string {
	return "(SELECT 1.0 * " + setAgg("COUNT(*)", "k", set, "r.victim = :steam_id") +
		" / NULLIF(" + setAgg("COUNT(*)", "player_round_stats", set, "r.steam_id = :steam_id") + ", 0))"
}

// kdRatio is kills over MAX(deaths, 1), the career K/D's floored denominator. It
// is NULL when the set has no matches, so an empty set never reads as a 0.
func kdRatio(set string) string {
	return "(SELECT CASE WHEN (SELECT COUNT(*) FROM " + set + ") = 0 THEN NULL ELSE 1.0 * " +
		setAgg("COUNT(*)", "ek", set, "r.attacker = :steam_id") +
		" / MAX(" + setAgg("COUNT(*)", "k", set, "r.victim = :steam_id") + ", 1) END)"
}

func adrRatio(set string) string {
	return "(SELECT 1.0 * " + setAgg("COALESCE(SUM(r.capped_dmg), 0)", "edmg", set, "r.attacker = :steam_id") +
		" / NULLIF(" + setAgg("COUNT(*)", "player_round_stats", set, "r.steam_id = :steam_id") + ", 0))"
}

func clutchWinRatio(set string) string {
	return "(SELECT 1.0 * " + setAgg("COALESCE(SUM(r.won), 0)", "clutch", set, "r.steam_id = :steam_id") +
		" / NULLIF(" + setAgg("COUNT(*)", "clutch", set, "r.steam_id = :steam_id") + ", 0))"
}

// profileSetDelta is one cell's live statement: the window set's ratio minus the
// baseline set's, from the set CTEs (profileLiveSetsSQL) and the folds the ratio
// reads. The same shape as profileLiveKastDeltaSQL; NULL when a side is empty.
func profileSetDelta(folds string, ratio func(set string) string) string {
	return profileLiveSetsSQL + profileLiveUnionSQL + ",\n" + folds + `
SELECT :steam_id AS subject_key, '' AS dim,
	` + ratio("window_set") + `
	- ` + ratio("baseline_set") + ` AS value`
}

// profileLiveKPRDeltaSQL, profileLiveDPRDeltaSQL, profileLiveKDDeltaSQL,
// profileLiveADRDeltaSQL and profileLiveClutchDeltaSQL are the live cells
// (career_kpr, career_dpr, career_kd, career_adr, career_clutch_win_rate).
var (
	profileLiveKPRDeltaSQL    = profileSetDelta(profileKillsSetFold, kprRatio)
	profileLiveDPRDeltaSQL    = profileSetDelta(profileKillsSetFold, dprRatio)
	profileLiveKDDeltaSQL     = profileSetDelta(profileKillsSetFold, kdRatio)
	profileLiveADRDeltaSQL    = profileSetDelta(profileDamageSetFold, adrRatio)
	profileLiveClutchDeltaSQL = profileSetDelta(profileClutchSetFold, clutchWinRatio)
)

// profileCellDeltaSQL lists the cells whose baseline line runs live: the metric
// name the view reads, and its window-minus-baseline statement. The win-rate
// delta (win_pct) is profileLiveWinRateDeltaSQL. The kill, damage and clutch
// cells read the set-form folds, so they run on the same live path.
// profileCellDelta is one live cell: its metric name and window-minus-baseline
// statement.
type profileCellDelta struct {
	Metric string
	SQL    string
}

// profileCellDeltaSQL is the P1 cells, the P7 utility cells
// (profileUtilityCellDeltas, profile_utility_live.go) and the P3 style cells
// (profileStyleCellDeltas, profile_style_live.go).
var profileCellDeltaSQL = append(append([]profileCellDelta{
	{"career_kast", profileLiveKastDeltaSQL},
	{"career_opening_rate", profileLiveOpeningDeltaSQL},
	{"career_kpr", profileLiveKPRDeltaSQL},
	{"career_dpr", profileLiveDPRDeltaSQL},
	{"career_kd", profileLiveKDDeltaSQL},
	{"career_adr", profileLiveADRDeltaSQL},
	{"career_clutch_win_rate", profileLiveClutchDeltaSQL},
}, profileUtilityCellDeltas...), profileStyleCellDeltas...)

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
// baseline or either rate is empty. CellDeltas holds the window-minus-baseline
// value of each live cell by its metric name (win_pct, career_kast,
// career_opening_rate, career_kpr, career_dpr, career_kd, career_adr,
// career_clutch_win_rate, and the P7 utility cells: career_flash_success_rate,
// career_enemies_blinded_per_flash, career_enemy_blind_time_per_flash,
// career_he_damage_per_he, career_utility_damage_per_round,
// career_unused_utility_per_round, career_blind_kills, career_flash_assists,
// career_self_flashes); a cell with no entry has no live baseline.
type ProfileScopeValues struct {
	Window       ProfileSet  `json:"window"`
	Baseline     *ProfileSet `json:"baseline"`
	WinRateDelta *float64    `json:"winRateDelta"`
	// WinRateNotable is the notable-difference flag of the win-rate delta
	// (profileLiveNotableWinRateSQL): 1 notable, 0 not, nil when there is no
	// baseline or the flag is NULL.
	WinRateNotable *float64           `json:"winRateNotable"`
	CellDeltas     map[string]float64 `json:"cellDeltas"`
}

// RunProfileLive evaluates the P1 summary for scope.SteamID: the window set,
// and the baseline set and their differences unless scope.Baseline is 'none'.
// Map, side and the window count apply as the scope gives them.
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
	delta, err := runProfileDelta(ctx, st, profileLiveWinRateDeltaSQL, scope)
	if err != nil {
		return out, err
	}
	out.WinRateDelta = delta
	notable, err := runProfileDelta(ctx, st, profileLiveNotableWinRateSQL, scope)
	if err != nil {
		return out, err
	}
	out.WinRateNotable = notable
	out.CellDeltas = map[string]float64{}
	if delta != nil {
		out.CellDeltas["career_win_pct"] = *delta
	}
	for _, c := range profileCellDeltaSQL {
		d, err := runProfileDelta(ctx, st, c.SQL, scope)
		if err != nil {
			return out, err
		}
		if d != nil {
			out.CellDeltas[c.Metric] = *d
		}
	}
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

// runProfileDelta runs one window-minus-baseline difference statement for scope
// and returns its value (nil when the statement's value is NULL).
func runProfileDelta(ctx context.Context, st *store.Store, expr string, scope LiveScope) (*float64, error) {
	rows, err := RunLive(ctx, st, expr, scope)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, nil
	}
	return rows[0].Value, nil
}
