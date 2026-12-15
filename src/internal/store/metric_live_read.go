package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
)

// liveWant is the scope tag a live read spells for one bind: the value
// the statement reads when it reads the bind, ” otherwise (a unit carries
// only the tags its statement reads, and freshValueSQL compares the rest
// against ”).
func liveWant(used map[string]bool, bind, value string) string {
	if used[bind] {
		return scrub(value)
	}
	return ""
}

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
	// The overlay unit this read covers (plan 5.7): this player's unit of
	// this exact live scope — the tags the statement does not read stay ''
	// on both sides, exactly as freshValueSQL spells them.
	ctx := context.Background()
	units, err := s.collectOverlay(ctx, []int64{m.ID}, overlayMatch{
		covers: func(sc RawScope) bool {
			if sc.MatchID != 0 || sc.Round != 0 || sc.SteamID != scrub(scope.SteamID) {
				return false
			}
			return sc.Window == liveWant(used, ":window", scope.Window) &&
				sc.Map == liveWant(used, ":map", scope.Map) &&
				sc.Side == liveWant(used, ":side", scope.Side) &&
				sc.Baseline == liveWant(used, ":baseline", scope.Baseline)
		},
		rowOK: func(r RawMetricRow) bool { return r.SubjectKey == scrub(scope.SteamID) },
	})
	if err != nil {
		return nil, fmt.Errorf("couldn't read the metric's values: %w", err)
	}
	q, args := freshValueSQL(freshRead{
		scope:     scopePlayer,
		metricIDs: []int64{m.ID},
		binds:     binds,
		skip:      overlayRefs(units),
	})
	rows, err := s.queryMetric(ctx, []int64{m.ID}, q, args...)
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
	if extra := overlayRows(units); len(extra) > 0 {
		for _, r := range extra {
			out = append(out, RawMetricRow{
				SubjectKey: r.SubjectKey,
				Dim:        r.Dim,
				Value:      r.Value,
				ValueKey:   r.ValueKey,
				RowJSON:    r.RowJSON,
			})
		}
		// One metric, so the canonical order reduces to subject_key (the
		// SELECT's ORDER BY); stable keeps the stored rows' order on ties.
		slices.SortStableFunc(out, func(a, b RawMetricRow) int {
			return strings.Compare(a.SubjectKey, b.SubjectKey)
		})
	}
	return out, nil
}
