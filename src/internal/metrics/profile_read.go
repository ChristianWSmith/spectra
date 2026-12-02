package metrics

import (
	"fmt"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The Profile's window match ids (DESIGN 3.1; LAZY-METRICS-PLAN phase 4).
// The scope's window is the stored profile_window_matches metric, which binds
// :steam_id, :window, :map and :side. A read goes through the read gate
// (store.ReadLiveMetricRows), which computes the window's unit when it is
// missing or behind and then serves the stored rows. Nothing here runs SQL of
// its own: the statement is the builtin in schema.sql.

// metricProfileWindowMatches is the stored metric of the window's match ids.
const metricProfileWindowMatches = "profile_window_matches"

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
