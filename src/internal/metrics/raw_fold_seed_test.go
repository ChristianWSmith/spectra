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
	// 18 raw_ builtins. The count was 19 at 935377c6 (2026-11-28). Since then three
	// left the raw_ prefix or the schema: raw_rounds_played and raw_kills_by_weapon
	// became match-scope rows (match_raw_rounds_played, match_kills_by_weapon,
	// PV-07, 2026-11-30) and raw_round_duration_s was removed (2026-12-01). Two were
	// added: raw_round_xvy and raw_round_clutch (the XvY family, 2026-11-30).
	// 19 - 3 + 2 = 18.
	if len(res.Rows) != 18 {
		t.Fatalf("raw seeds = %d, want 18 (19 at 935377c6, less the three moved or removed raw rows, plus raw_round_xvy and raw_round_clutch; see the comment above)", len(res.Rows))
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
