package store

import (
	"fmt"
	"testing"
	"time"
)

// Test seeding only. Production writes metric_values through
// ReplaceRawMetricValues (one unit per run, with its metric_runs record);
// this helper stores a hand-built fresh set for one metric so tests can
// seed a value without running a statement. It has no production caller.

// MetricValueRow is ONE fresh stored value the compute pass inserts
// (phase 2). MatchID 0 is the profile (career) grain; SubjectKey is the
// row's subject — a player's SteamID64 (humans only — the statement
// already applied store.HumanOnly + subject <> ”, so the pass never
// filters here), a team key, or ” for a match subject (its address IS
// MatchID); Dim is the partition value (” = unpartitioned — §6.5) and
// ValueKey the identity slot (§3.3): the argmax winner's player key on
// an identity row, ” on every number-valued row (valuesFromPlan maps
// it from the plan's idkey column).
type MetricValueRow struct {
	MatchID    int64
	SubjectKey string
	Dim        string
	Value      float64
	ValueKey   string
}

// clearMetricValues removes ALL of one metric's stored rows and its run
// records in one transaction: the whole-metric reset tests use to put a
// metric back to absent.
func clearMetricValues(t *testing.T, s *Store, metricID int64) {
	t.Helper()
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatalf("clear: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM metric_values WHERE metric_id = ?`, metricID); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if _, err := tx.Exec(`DELETE FROM metric_runs WHERE metric_id = ?`, metricID); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("clear: %v", err)
	}
}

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
