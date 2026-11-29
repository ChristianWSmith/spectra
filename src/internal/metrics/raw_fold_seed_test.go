package metrics

import (
	"testing"
)

// TestRawFoldSeeds runs every F2 raw-SQL fold seed through the sweep's own unit on the synthetic corpus. Each statement
// must gate, run for every scope it needs, and store at least one row. The
// snapshot equality check is recorded in spectra-verify/f2/RESULTS-raw.md.
func TestRawFoldSeeds(t *testing.T) {
	st := seededStore(t)

	res, err := st.RunReadOnly(
		`SELECT name FROM metrics WHERE origin = 'builtin' AND name LIKE 'raw\_%' ESCAPE '\' ORDER BY name`,
		nil, 200, 5000,
	)
	if err != nil {
		t.Fatalf("list raw fold seeds: %v", err)
	}
	if len(res.Rows) != 19 {
		t.Fatalf("raw seeds = %d, want 19 (the 23 F2 twins of the builtins were retired by F3; 16 remain, plus raw_player_round_deaths, ruling 41, plus raw_round_score_through and raw_round_kills_total, 2026-11-28)", len(res.Rows))
	}
	for _, r := range res.Rows {
		name := r[0].(string)
		t.Run(name, func(t *testing.T) {
			m, err := st.GetMetricByName(name)
			if err != nil {
				t.Fatalf("GetMetricByName: %v", err)
			}
			if err := runRawMetric(t.Context(), st, m, 0); err != nil {
				t.Fatalf("runRawMetric: %v", err)
			}
			cnt, err := st.RunReadOnly(
				`SELECT COUNT(*) FROM metric_values WHERE metric_id = ?`, []any{m.ID}, 1, 5000)
			if err != nil {
				t.Fatalf("count values: %v", err)
			}
			if n := cnt.Rows[0][0].(int64); n == 0 {
				t.Errorf("%s stored no rows on the synthetic corpus", name)
			}
		})
	}
}
