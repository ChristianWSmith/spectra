package store

import (
	"strings"
	"testing"
)

// TestReadUnboundedHasNoRowCap: the component read path returns every row
// past the console's DefaultRowLimit (never Truncated) and keeps the
// read-only validation (a write verb is refused before execution).
func TestReadUnboundedHasNoRowCap(t *testing.T) {
	s := openROFileStore(t)
	seedROData(t, s)
	want := DefaultRowLimit + 1000
	res, err := s.ReadUnbounded(
		`WITH RECURSIVE c(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM c WHERE x < ?) SELECT x FROM c`,
		[]any{want},
	)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(res.Rows) != want || res.Truncated {
		t.Fatalf("rows = %d truncated = %v, want %d untruncated", len(res.Rows), res.Truncated, want)
	}
	if _, err := s.ReadUnbounded(`DELETE FROM events`, nil); err == nil {
		t.Fatal("ReadUnbounded accepted a write verb")
	}
	if n := roCount(t, s, "events"); n != 1 {
		t.Fatalf("events = %d after a refused write, want 1", n)
	}
}

// TestComponentReadRefusesStoredMetricValues: a component's query(sql) may
// not name metric_values in any spelling (bare, quoted, schema-qualified,
// bracketed, a string literal naming it). The refusal names the replacement
// so a component author knows the freshness-checked path.
func TestComponentReadRefusesStoredMetricValues(t *testing.T) {
	s := openROFileStore(t)
	seedROData(t, s)
	for _, q := range []string{
		`SELECT value FROM metric_values`,
		`SELECT COUNT(*) FROM "metric_values"`,
		`SELECT COUNT(*) FROM main.metric_values`,
		`SELECT COUNT(*) FROM [METRIC_VALUES]`,
		`SELECT * FROM 'metric_values'`,
		`WITH v AS (SELECT * FROM metric_values) SELECT * FROM v`,
	} {
		_, err := s.ReadUnbounded(q, nil)
		if err == nil {
			t.Errorf("ReadUnbounded(%q) accepted a read of metric_values", q)
			continue
		}
		want := "use metric(...) so stale rows are excluded"
		if !strings.Contains(err.Error(), "stored metric values") || !strings.Contains(err.Error(), want) {
			t.Errorf("ReadUnbounded(%q) error = %v, want a refusal naming stored metric values and %q", q, err, want)
		}
	}
}

// TestComponentReadRefusesMetricStoredTables: a component's query(sql) may not
// name metric_runs or metric_deps (or metric_values) in any spelling, and each
// refusal uses the same error style and names the metric(...) replacement.
func TestComponentReadRefusesMetricStoredTables(t *testing.T) {
	s := openROFileStore(t)
	seedROData(t, s)
	want := "use metric(...) so stale rows are excluded"
	for _, table := range []string{"metric_values", "metric_runs", "metric_deps"} {
		for _, q := range []string{
			`SELECT * FROM ` + table,
			`SELECT COUNT(*) FROM "` + table + `"`,
			`SELECT COUNT(*) FROM main.` + table,
			`SELECT COUNT(*) FROM [` + strings.ToUpper(table) + `]`,
			`SELECT * FROM '` + table + `'`,
			`WITH v AS (SELECT * FROM ` + table + `) SELECT * FROM v`,
			`SELECT * FROM events WHERE id IN (SELECT id FROM ` + table + `)`,
		} {
			_, err := s.ReadUnbounded(q, nil)
			if err == nil {
				t.Errorf("ReadUnbounded(%q) accepted a read of %s", q, table)
				continue
			}
			if !strings.Contains(err.Error(), "stored metric values") || !strings.Contains(err.Error(), want) {
				t.Errorf("ReadUnbounded(%q) error = %v, want a refusal naming stored metric values and %q", q, err, want)
			}
		}
	}
}

// TestComponentGateAcceptsFactsAndMetricTables: the component gate's pass
// side. Raw fact tables and ordinary identifiers validate, and a statement
// that names none of the stored tables is not refused. metric('…') is a
// component-runtime call (spectra.metric), not SQL, so it never reaches this
// gate; its freshness path is covered by the root package test.
func TestComponentGateAcceptsFactsAndMetricTables(t *testing.T) {
	for _, q := range []string{
		`SELECT COUNT(*) FROM events`,
		`SELECT round_id, COUNT(*) FROM rounds GROUP BY round_id`,
		`WITH k AS (SELECT * FROM kill_tags) SELECT COUNT(*) FROM k`,
		`SELECT name FROM metrics`,
		`SELECT 'events' AS note`,
	} {
		if err := ValidateComponentReadSQL(q); err != nil {
			t.Errorf("ValidateComponentReadSQL(%q) refused a fact read: %v", q, err)
		}
	}
}

// TestComponentReadRawTablesStillRun: the metric_values gate leaves raw
// tables readable (events here), with no row cap.
func TestComponentReadRawTablesStillRun(t *testing.T) {
	s := openROFileStore(t)
	seedROData(t, s)
	res, err := s.ReadUnbounded(`SELECT COUNT(*) AS n FROM events`, nil)
	if err != nil {
		t.Fatalf("raw-table read refused: %v", err)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("rows = %d, want 1 aggregate row", len(res.Rows))
	}
}
