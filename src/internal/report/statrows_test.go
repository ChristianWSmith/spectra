package report

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestStatRowsKeepsAbsentMetrics pins that a name the catalog lacks still
// gets its row, with the dash, and that a present name with no value also
// shows the dash: no requested stat is silently dropped from the table.
func TestStatRowsKeepsAbsentMetrics(t *testing.T) {
	m := &metricSet{
		defs: map[string]models.MetricRow{"match_kd": {Name: "match_kd", Title: "K/D", Format: "float2"}},
		vals: map[string]map[dimKey]float64{},
	}
	rows := m.statRows("100", "match_kd", "match_gone")
	if len(rows) != 2 {
		t.Fatalf("statRows = %v, want a row for each requested name", rows)
	}
	for i, want := range []string{"K/D", "match_gone"} {
		if rows[i][0] != want {
			t.Errorf("row %d title = %q, want %q", i, rows[i][0], want)
		}
		if rows[i][1] != reportCellDash {
			t.Errorf("row %d value = %q, want the dash", i, rows[i][1])
		}
	}
}
