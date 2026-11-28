package metrics

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestRunLiveMapBind: :map 'all' counts every match; a map name counts only
// that map's matches. Matches are seeded on a temp file (the read-only
// connection needs a file, as the zone fixture does).
func TestRunLiveMapBind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "live.db")
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	// Create the schema through store.Open first, then seed through db.
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	for _, m := range []struct {
		id   int
		path string
		mp   string
	}{{1, "live-1.dem", "de_mirage"}, {2, "live-2.dem", "de_dust2"}} {
		if _, err := db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, 'ready', 0)`, m.id, m.path, "live-sha-"+m.path, m.mp); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	_ = db.Close()

	const expr = "SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE :map = 'all' OR map = :map"
	count := func(mp string) float64 {
		t.Helper()
		rows, err := RunLive(context.Background(), st, expr, LiveScope{
			SteamID: "76561198000000001", Window: "all", Map: mp, Side: "all", Mode: "all", Baseline: "none",
		})
		if err != nil {
			t.Fatalf("RunLive(%q): %v", mp, err)
		}
		if len(rows) != 1 || rows[0].Value == nil {
			t.Fatalf("RunLive(%q) rows = %+v", mp, rows)
		}
		return *rows[0].Value
	}
	if got := count("all"); got != 2 {
		t.Fatalf("map all = %v, want 2", got)
	}
	if got := count("de_mirage"); got != 1 {
		t.Fatalf("map de_mirage = %v, want 1", got)
	}
}

// TestLiveBaselineBind: :window carries the count (the N most recent matches,
// by id here), and :baseline reaches the statement as text. Bad window and
// baseline values, and the two combinations with no set, are refused before
// anything runs.
func TestLiveBaselineBind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "baseline.db")
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	for i := 1; i <= 3; i++ {
		if _, err := db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, 'de_mirage', 'ready', 0)`, i, "b.dem", "b-sha-"+string(rune('0'+i))); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	_ = db.Close()

	// The statement counts matches outside the N most recent, and only when
	// the baseline is all_other.
	const expr = "SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM matches " +
		"WHERE id NOT IN (SELECT id FROM matches ORDER BY patch_version ASC, id DESC LIMIT CASE WHEN :window = 'all' THEN -1 ELSE CAST(:window AS INTEGER) END) " +
		"AND :baseline = 'all_other'"
	run := func(sc LiveScope) float64 {
		t.Helper()
		sc.SteamID = "76561198000000001"
		rows, err := RunLive(context.Background(), st, expr, sc)
		if err != nil {
			t.Fatalf("RunLive(%+v): %v", sc, err)
		}
		if len(rows) != 1 || rows[0].Value == nil {
			t.Fatalf("RunLive(%+v) rows = %+v", sc, rows)
		}
		return *rows[0].Value
	}
	base := LiveScope{Window: "2", Map: "all", Side: "all", Mode: "all", Baseline: "all_other"}
	if got := run(base); got != 1 {
		t.Fatalf("window 2, all_other = %v, want 1 (the match before the last two)", got)
	}
	none := base
	none.Baseline = "none"
	if got := run(none); got != 0 {
		t.Fatalf("window 2, none = %v, want 0", got)
	}
	all := base
	all.Window = "all"
	if got := run(all); got != 0 {
		t.Fatalf("window all = %v, want 0", got)
	}
	for _, bad := range []LiveScope{
		{Window: "30m", Map: "all", Side: "all", Mode: "all", Baseline: "none"},
		{Window: "2", Map: "all", Side: "all", Mode: "all", Baseline: ""},
		{Window: "all", Map: "all", Side: "all", Mode: "all", Baseline: "previous"},
		{Window: "2", Map: "all", Side: "all", Mode: "all", Baseline: "same_map"},
	} {
		if _, err := RunLive(context.Background(), st, expr, bad); err == nil {
			t.Fatalf("RunLive(%+v) accepted; want a refusal", bad)
		}
	}
}
