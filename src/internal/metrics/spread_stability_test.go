package metrics

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// Known answer for the career ADR spread (DESIGN 4.13): career_adr_sigma
// (the population standard deviation of per-match ADR) and
// career_adr_spread_share (that deviation as a share of the absolute mean).
//
// Four players, each with per-match adr values stored on their own matches.
// A NULL value is a match with no ADR and is not counted.
//
//   - Player A: adr 10, 20, 30, NULL. Non-NULL values {10, 20, 30}, n = 3.
//     Mean = 60/3 = 20. Mean of squares = (100 + 400 + 900)/3 = 1400/3.
//     Population variance = 1400/3 - 400 = 200/3, so σ = sqrt(200/3)
//     = 8.164966. Share = σ / 20 = 0.408248.
//   - Player B: adr 7 and NULL. One non-NULL value, so n < 2.
//     σ is NULL (undefined) and the share is NULL.
//   - Player C: adr 0, 0 and 0. σ = 0. The mean is 0, so the share is NULL
//     (divide by zero). σ is 0, not NULL, because n = 3.
//   - Player D: adr NULL on both matches. n = 0, so σ and the share are NULL.
//
// Expected: A σ 8.164966 and share 0.408248; B NULL and NULL;
// C 0 and NULL; D NULL and NULL.
func TestSpreadStabilityKnownAnswer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spread.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open conn: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	// Two seed phases around the stamp, one transaction each: this ad-hoc
	// connection carries no synchronous pragma, so an autocommit INSERT per
	// row costs one full WAL fsync apiece — the trap seedKillCreditAll
	// documents (killcredit_fixture_test.go).
	txA, err := db.Begin()
	if err != nil {
		t.Fatalf("seed begin: %v", err)
	}
	defer func() { _ = txA.Rollback() }()

	players := map[string]string{
		"A": "76561198000000011",
		"B": "76561198000000012",
		"C": "76561198000000013",
		"D": "76561198000000014",
	}
	// Each player gets matches 1000+k*10+j, so their match ids never collide.
	type entry struct {
		player string
		value  *float64
	}
	f := func(v float64) *float64 { return &v }
	entries := []entry{
		{"A", f(10)}, {"A", f(20)}, {"A", f(30)}, {"A", nil},
		{"B", f(7)}, {"B", nil},
		{"C", f(0)}, {"C", f(0)}, {"C", f(0)},
		{"D", nil}, {"D", nil},
	}
	for i := range entries {
		id := int64(1000 + i)
		if _, err := txA.Exec(
			`INSERT INTO matches (id, path, sha256, size, map, patch_version, extracted_at, status)
			 VALUES (?, '', ?, 0, 'de_mirage', 1, '2026-11-20 12:00:00', 'ready')`,
			id, fmt.Sprintf("spreadstab%04d", id),
		); err != nil {
			t.Fatalf("insert match %d: %v", id, err)
		}
	}
	if err := txA.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}
	// The matches are completed ones (the analyze stage's stamp), so the
	// analysis-dependent metric below reads fresh instead of behind. The stamp
	// publishes the live fingerprints first, which can move match_adr's version
	// (it reads damage_credit), so the metric is read after it.
	stampReadyAnalyzed(t, st, db)
	adr, err := st.GetMetricByName("match_adr")
	if err != nil {
		t.Fatalf("GetMetricByName(adr): %v", err)
	}
	txB, err := db.Begin()
	if err != nil {
		t.Fatalf("seed values begin: %v", err)
	}
	defer func() { _ = txB.Rollback() }()
	for i, e := range entries {
		id := int64(1000 + i)
		var arg any
		if e.value != nil {
			arg = *e.value
		}
		if _, err := txB.Exec(
			`INSERT INTO metric_values (metric_id, match_id, subject_key, dim, value, metric_version)
			 VALUES (?, ?, ?, '', ?, ?)`,
			adr.ID, id, players[e.player], arg, adr.Version,
		); err != nil {
			t.Fatalf("insert adr value for %s: %v", e.player, err)
		}
	}
	if err := txB.Commit(); err != nil {
		t.Fatalf("seed values commit: %v", err)
	}

	sigma, err := st.GetMetricByName("career_adr_sigma")
	if err != nil {
		t.Fatalf("GetMetricByName(career_adr_sigma): %v", err)
	}
	share, err := st.GetMetricByName("career_adr_spread_share")
	if err != nil {
		t.Fatalf("GetMetricByName(career_adr_spread_share): %v", err)
	}

	wantSigma := map[string]float64{"A": math.Sqrt(200.0 / 3.0), "C": 0}
	wantShare := map[string]float64{"A": math.Sqrt(200.0/3.0) / 20}
	for _, c := range []struct {
		name string
		def  models.MetricRow
		want map[string]float64
	}{
		{"career_adr_sigma", sigma, wantSigma},
		{"career_adr_spread_share", share, wantShare},
	} {
		for label, steam := range players {
			rows := rawPreviewSteamRows(t, st, c.def.RunExpr, steam)
			if len(rows) != 1 {
				t.Fatalf("%s player %s: rows = %d, want 1", c.name, label, len(rows))
			}
			v := rawValue(rows[0])
			want, has := c.want[label]
			if !has {
				want = math.NaN()
			}
			if math.IsNaN(want) != math.IsNaN(v) || (!math.IsNaN(v) && math.Abs(v-want) > 1e-6) {
				t.Errorf("%s player %s = %v, want %v", c.name, label, v, want)
			}
		}
	}
}
