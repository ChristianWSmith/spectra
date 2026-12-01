package metrics

import (
	"fmt"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The Profile's window and baseline values (DESIGN 3.1, 3.2, 3.3; LAZY-METRICS-
// PLAN phase 4, step 9). Each value is a stored metric that binds :steam_id,
// :window, :map, :side and, for the baseline cells, :baseline. A profile read
// goes through the read gate (store.ReadLiveMetricRows), which computes the
// window's unit when it is missing or behind and then serves the stored rows.
// Nothing here runs SQL of its own: the statements are the builtins in
// schema.sql.
//
// The metric names and what they hold:
//
//	profile_window_winrate     dim matches, win_rate of the window
//	profile_window_matches     one row per window match, dim = match id
//	profile_baseline_winrate   dim matches, win_rate of the baseline set
//	profile_winrate_delta      window win rate minus baseline win rate
//	profile_winrate_notable    the notable flag of that difference
//	profile_kast_delta and the other *_delta metrics: one window-minus-baseline
//	                           cell each (profileCellMetrics)
//
// A cell whose metric is NULL has no entry in CellDeltas: the view shows no
// baseline line for it.

// The stored metric names the profile reads.
const (
	metricProfileWindowWinRate   = "profile_window_winrate"
	metricProfileWindowMatches   = "profile_window_matches"
	metricProfileBaselineWinRate = "profile_baseline_winrate"
	metricProfileWinRateDelta    = "profile_winrate_delta"
	metricProfileWinRateNotable  = "profile_winrate_notable"
)

// profileCellMetrics maps each window-minus-baseline cell (its CellDeltas key,
// the career_ name the view shows) to the stored metric that holds it. The
// win-rate difference (career_win_pct) is metricProfileWinRateDelta and is
// added by ReadProfileScope itself.
var profileCellMetrics = []struct{ Cell, Metric string }{
	{"career_kast", "profile_kast_delta"},
	{"career_opening_rate", "profile_opening_delta"},
	{"career_kpr", "profile_kpr_delta"},
	{"career_dpr", "profile_dpr_delta"},
	{"career_kd", "profile_kd_delta"},
	{"career_adr", "profile_adr_delta"},
	{"career_clutch_win_rate", "profile_clutch_win_delta"},
	{"career_flash_success_rate", "profile_utility_flash_success_rate"},
	{"career_enemies_blinded_per_flash", "profile_utility_enemies_blinded_per_flash"},
	{"career_enemy_blind_time_per_flash", "profile_utility_enemy_blind_time_per_flash"},
	{"career_he_damage_per_he", "profile_utility_he_damage_per_he"},
	{"career_utility_damage_per_round", "profile_utility_utility_damage_per_round"},
	{"career_unused_utility_per_round", "profile_utility_unused_utility_per_round"},
	{"career_blind_kills", "profile_utility_blind_kills"},
	{"career_flash_assists", "profile_utility_flash_assists"},
	{"career_self_flashes", "profile_utility_self_flashes"},
	{"career_trade_involvement_per_round", "profile_style_trade_involvement_per_round"},
	{"career_kill_after_death_share", "profile_style_kill_after_death_share"},
	{"career_utility_enabled_kill_share", "profile_style_utility_enabled_kill_share"},
	{"career_damage_share", "profile_style_damage_share"},
	{"career_assist_share", "profile_style_assist_share"},
	{"career_opening_attempt_pct", "profile_style_opening_attempt_pct"},
}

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
// value of each cell by its career_ name (career_win_pct, career_kast,
// career_opening_rate, career_kpr, career_dpr, career_kd, career_adr,
// career_clutch_win_rate, the P7 utility cells and the P3 style cells); a cell
// with no entry has no baseline value.
type ProfileScopeValues struct {
	Window       ProfileSet  `json:"window"`
	Baseline     *ProfileSet `json:"baseline"`
	WinRateDelta *float64    `json:"winRateDelta"`
	// WinRateNotable is the notable-difference flag of the win-rate delta:
	// 1 notable, 0 not, nil when there is no baseline or the flag is NULL.
	WinRateNotable *float64           `json:"winRateNotable"`
	CellDeltas     map[string]float64 `json:"cellDeltas"`
}

// ReadProfileScope returns the P1 summary for scope.SteamID: the window set,
// and the baseline set and their differences unless scope.Baseline is 'none'.
// Map, side, the window count and the baseline apply as the scope gives them.
// Each value is read from its stored metric through the read gate.
func ReadProfileScope(st *store.Store, scope LiveScope) (ProfileScopeValues, error) {
	var out ProfileScopeValues
	if err := checkLiveScopeBinds(scope); err != nil {
		return out, err
	}
	win, err := readProfileSet(st, metricProfileWindowWinRate, scope)
	if err != nil {
		return out, err
	}
	out.Window = win
	if scope.Baseline == BaselineNone {
		return out, nil
	}
	base, err := readProfileSet(st, metricProfileBaselineWinRate, scope)
	if err != nil {
		return out, err
	}
	out.Baseline = &base
	delta, err := readProfileDelta(st, metricProfileWinRateDelta, scope)
	if err != nil {
		return out, err
	}
	out.WinRateDelta = delta
	notable, err := readProfileDelta(st, metricProfileWinRateNotable, scope)
	if err != nil {
		return out, err
	}
	out.WinRateNotable = notable
	out.CellDeltas = map[string]float64{}
	if delta != nil {
		out.CellDeltas["career_win_pct"] = *delta
	}
	for _, c := range profileCellMetrics {
		d, err := readProfileDelta(st, c.Metric, scope)
		if err != nil {
			return out, err
		}
		if d != nil {
			out.CellDeltas[c.Cell] = *d
		}
	}
	return out, nil
}

// ReadProfileScopeMatchIDs returns the ids of the matches the scope's window
// selects, after its map and side filters, read from the stored
// profile_window_matches metric. The baseline is ignored (the window set is the
// only one read).
func ReadProfileScopeMatchIDs(st *store.Store, scope LiveScope) (map[int64]bool, error) {
	scope.Baseline = BaselineNone
	if err := checkLiveScopeBinds(scope); err != nil {
		return nil, err
	}
	rows, err := readLiveRows(st, metricProfileWindowMatches, scope)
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

// readLiveRows reads the fresh rows of one live-scope metric for scope, through
// the read gate. The scope is checked against the grammar first, so a window
// or baseline outside it is refused rather than read.
func readLiveRows(st *store.Store, name string, scope LiveScope) ([]store.RawMetricRow, error) {
	if err := checkLiveScopeBinds(scope); err != nil {
		return nil, err
	}
	return st.ReadLiveMetricRows(name, store.RawScope{
		SteamID: scope.SteamID, Window: scope.Window, Map: scope.Map, Side: scope.Side, Baseline: scope.Baseline,
	})
}

// readProfileSet reads one set metric (dim matches and dim win_rate) and folds
// its rows into a ProfileSet.
func readProfileSet(st *store.Store, name string, scope LiveScope) (ProfileSet, error) {
	var set ProfileSet
	rows, err := readLiveRows(st, name, scope)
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

// readProfileDelta reads one window-minus-baseline metric (one row, dim ”) and
// returns its value; nil when the row is NULL or the metric has no row.
func readProfileDelta(st *store.Store, name string, scope LiveScope) (*float64, error) {
	rows, err := readLiveRows(st, name, scope)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, nil
	}
	return rows[0].Value, nil
}
