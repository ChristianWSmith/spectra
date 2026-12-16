package metrics

import (
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// Known answer for profile_window_mean_20 (the Profile sparkline mean line).
//
// One player, 76561198000000001. Each metric's values are stored on its own
// set of 25 matches, value i on the match whose id runs against value order,
// so a window ranked by id would fail.
//
// Set A (matches 175..199, value i on match 200-i, patch 1, extracted day i):
// patch order is value 1 (oldest) to value 25 (newest).
//
//   - match_kpr: values 1..25, all fresh. The window is the 20 most recent,
//     values 25 down to 6. Sum = (1+...+25) - (1+...+5) = 325 - 15 = 310, so
//     the mean is 310/20 = 15.5.
//   - kd: values 1..25 with NULL at values 12 and 24. A NULL is not ranked
//     (the sparkline draws only non-NULL points), so the ranked set is the 23
//     non-NULL values and the window is the 20 largest: all but 1, 2 and 3.
//     Sum = 325 - 12 - 24 - (1+2+3) = 283, so the mean is 283/20 = 14.15.
//
// Set B (matches 275..299, value i on match 300-i, extracted day i; values
// 1..5 are patch 2 and values 6..25 are patch 1):
//
//   - adr: patch 2 is the newer patch, so the ranked order is value 5, 4, 3, 2,
//     1 (patch 2, by extracted_at descending), then value 25 down to 6 (patch
//     1). The window is values 5..1 and 25..11 (5 + 15 = 20 matches). Sum =
//     (1+...+5) + (11+...+25) = 15 + 270 = 285, so the mean is 285/20 = 14.25.
//     The oldest-by-time values 1..5 are in the window only because their patch
//     is newer, so this proves the patch number ranks before extracted_at.
//
// A metric with no stored rows (kast here) gets no row.
// The expected rows are adr 14.25, kd 14.15 and match_kpr 15.5.
func TestWindowMeanKnownAnswer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.db")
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
	var txB *sql.Tx // the value phase, opened after the stamp below

	const steam = "76561198000000001"

	// insertMatch writes match id with the given patch and extracted day.
	insertMatch := func(id int64, patch, day int) {
		t.Helper()
		if _, err := txA.Exec(
			`INSERT INTO matches (id, path, sha256, size, map, patch_version, extracted_at, status)
			 VALUES (?, '', ?, 0, 'de_mirage', ?, ?, 'ready')`,
			id, fmt.Sprintf("windowmean%04d", id), patch, fmt.Sprintf("2026-11-%02d 12:00:00", day),
		); err != nil {
			t.Fatalf("insert match %d: %v", id, err)
		}
	}
	// seed stores metric name's per-match values: value i on match matchOf(i).
	seed := func(name string, matchOf func(i int) int64, value func(i int) *float64) {
		t.Helper()
		def, err := st.GetMetricByName(name)
		if err != nil {
			t.Fatalf("GetMetricByName(%s): %v", name, err)
		}
		for i := 1; i <= 25; i++ {
			var arg any
			if v := value(i); v != nil {
				arg = *v
			}
			if _, err := txB.Exec(
				`INSERT INTO metric_values (metric_id, match_id, subject_key, dim, value, metric_version)
				 VALUES (?, ?, ?, '', ?, ?)`,
				def.ID, matchOf(i), steam, arg, def.Version,
			); err != nil {
				t.Fatalf("insert %s value %d: %v", name, i, err)
			}
		}
	}
	plain := func(i int) *float64 { f := float64(i); return &f }
	nullAt := func(i int) *float64 {
		if i == 12 || i == 24 {
			return nil
		}
		return plain(i)
	}

	// Set A: patch 1 throughout.
	for i := 1; i <= 25; i++ {
		insertMatch(int64(200-i), 1, i)
	}
	// Set B: values 1..5 are patch 2.
	for i := 1; i <= 25; i++ {
		patch := 1
		if i <= 5 {
			patch = 2
		}
		insertMatch(int64(300-i), patch, i)
	}
	// Every match above is a completed one (the analyze stage's stamp), so
	// the analysis-dependent cells below read fresh instead of behind. This
	// runs BEFORE the values are stored: the publish the stamp does bumps the
	// metrics a changed derivation reaches, and a value stored under the
	// pre-bump version would read as stale.
	if err := txA.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}
	stampReadyAnalyzed(t, st, db)
	txB, err = db.Begin()
	if err != nil {
		t.Fatalf("seed values begin: %v", err)
	}
	defer func() { _ = txB.Rollback() }()

	seed("match_kpr", func(i int) int64 { return int64(200 - i) }, plain)
	seed("match_kd", func(i int) int64 { return int64(200 - i) }, nullAt)
	seed("match_adr", func(i int) int64 { return int64(300 - i) }, plain)
	if err := txB.Commit(); err != nil {
		t.Fatalf("seed values commit: %v", err)
	}

	def, err := st.GetMetricByName("career_profile_window_mean_20")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	rows := rawPreviewSteamRows(t, st, def.RunExpr, steam)
	want := map[string]float64{"match_adr": 14.25, "match_kd": 14.15, "match_kpr": 15.5}
	if len(rows) != len(want) {
		t.Fatalf("rows = %d, want %d (%+v)", len(rows), len(want), rows)
	}
	for _, r := range rows {
		w, ok := want[r.Dim]
		if !ok {
			t.Errorf("unexpected dim %q (a metric with no ranked value must get no row)", r.Dim)
			continue
		}
		if got := rawValue(r); math.Abs(got-w) > 1e-9 {
			t.Errorf("%s mean = %v, want %v", r.Dim, got, w)
		}
	}
}
