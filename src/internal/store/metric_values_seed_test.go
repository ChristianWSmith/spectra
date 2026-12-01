package store

import (
	"fmt"
	"time"
)

// Test seeding only. Production writes metric_values through
// ReplaceRawMetricValues (one unit per run, with its metric_runs record);
// this helper stores a hand-built fresh set for one metric so tests can
// seed a value without running a statement. It has no production caller.

// InsertMetricValues stores the whole fresh set for ONE metric, stamped
// with both versions and computed_at, in one transaction.
func (s *Store) InsertMetricValues(metricID int64, metricVersion, ruleVersion int, rows []MetricValueRow) error {
	if len(rows) == 0 {
		return nil // nothing to commit — the metric simply has no rows (absent → behind)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("couldn't save the metric values: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.Prepare(
		`INSERT INTO metric_values (metric_id, match_id, subject_key, dim, value, value_key, metric_version, rule_version, computed_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("couldn't save the metric values: %w", err)
	}
	defer stmt.Close()
	now := time.Now()
	for _, r := range rows {
		if _, err := stmt.Exec(metricID, r.MatchID, scrub(r.SubjectKey), scrub(r.Dim), r.Value, scrub(r.ValueKey), metricVersion, ruleVersion, now); err != nil {
			return fmt.Errorf("couldn't save the metric values: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("couldn't save the metric values: %w", err)
	}
	return nil
}
