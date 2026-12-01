package store

import (
	"database/sql"
	"fmt"
)

// ReadLiveMetricRows is the fresh-value read of one live-scope metric (a
// metric that binds :window, :map, :side or :baseline, LAZY-METRICS-PLAN
// phase 4) for one player under one window, map, side and baseline. It runs
// the read gate for that scope first, so a missing or behind unit computes
// and stores before the rows are served. The rows are the same freshValueSQL
// rows every fresh read serves, keyed by the live scope tags.
func (s *Store) ReadLiveMetricRows(name string, scope RawScope) ([]RawMetricRow, error) {
	m, err := s.GetMetricByName(name)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the metric %q: %w", name, err)
	}
	// Only the named metric is gated: a live read of one statement must not
	// compute every other live metric with this scope.
	if err := s.gateValueRead(ValueReadRequest{
		Grain:     GrainLive,
		MetricIDs: []int64{m.ID},
		SteamID:   scrub(scope.SteamID),
		Window:    scrub(scope.Window),
		Map:       scrub(scope.Map),
		Side:      scrub(scope.Side),
		Baseline:  scrub(scope.Baseline),
	}); err != nil {
		return nil, err
	}
	cfg, err := s.GetConfig()
	if err != nil {
		return nil, err
	}
	// Only the live binds the statement reads carry a tag (the unit does the
	// same), so an unused bind reads as '' whatever the caller passed.
	used := map[string]bool{}
	for _, b := range StatementBinds(m.RunExpr) {
		used[b] = true
	}
	binds := map[string]sqlVal{"steam_id": argVal(scrub(scope.SteamID))}
	for _, t := range []struct{ bind, value string }{
		{":window", scope.Window}, {":map", scope.Map}, {":side", scope.Side}, {":baseline", scope.Baseline},
	} {
		if used[t.bind] {
			binds[t.bind[1:]] = argVal(scrub(t.value))
		}
	}
	q, args := freshValueSQL(freshRead{
		scope:     scopePlayer,
		metricIDs: []int64{m.ID},
		binds:     binds,
		rule:      argVal(cfg.RuleVersion),
	})
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the metric's values: %w", err)
	}
	defer rows.Close()
	var out []RawMetricRow
	for rows.Next() {
		var (
			metricID int64
			row      RawMetricRow
			value    sql.NullFloat64
		)
		if err := rows.Scan(&metricID, &row.SubjectKey, &row.Dim, &value, &row.ValueKey); err != nil {
			return nil, fmt.Errorf("couldn't read the metric's values: %w", err)
		}
		if value.Valid {
			v := value.Float64
			row.Value = &v
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("couldn't read the metric's values: %w", err)
	}
	return out, nil
}
