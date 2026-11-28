package metrics

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// openLiveRefStore opens a temp store file, seeds two matches on two maps
// and the given metric rows (name, run_expr) through a second handle, and
// returns the store. The read-only connection needs a file, as in
// TestRunLiveMapBind.
func openLiveRefStore(t *testing.T, metrics map[string]string) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "live_refs.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.CloseRO()
		_ = st.Close()
	})
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for i, mp := range []string{"de_mirage", "de_dust2"} {
		if _, err := db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, 'ready', 0)`, i+1, "live-refs-"+mp+".dem", "live-refs-sha-"+mp, mp); err != nil {
			t.Fatalf("seed match: %v", err)
		}
	}
	for name, runExpr := range metrics {
		if _, err := db.Exec(`INSERT INTO metrics (name, title, expr, run_expr, origin) VALUES (?, ?, ?, ?, 'user')`, name, name, runExpr, runExpr); err != nil {
			t.Fatalf("seed metric %s: %v", name, err)
		}
	}
	return st
}

// TestRunLiveRefExpandsMapFilter: a live statement that reads metric('mapcount')
// gets the referenced metric's run SQL expanded inline, so the map bind filters
// it like any other live statement: 'all' counts both matches, de_mirage one.
func TestRunLiveRefExpandsMapFilter(t *testing.T) {
	const mapCount = "SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM matches WHERE :map = 'all' OR map = :map"
	st := openLiveRefStore(t, map[string]string{"mapcount": mapCount})
	const expr = "SELECT subject_key, dim, value FROM metric('mapcount')"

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

// TestExpandLiveRefsText: the expansion substitutes the reference span with
// the parenthesized run SQL and keeps the rest of the statement.
func TestExpandLiveRefsText(t *testing.T) {
	const inner = "SELECT :steam_id AS subject_key, '' AS dim, 1 AS value"
	st := openLiveRefStore(t, map[string]string{"one": inner})
	scope := LiveScope{SteamID: "76561198000000001", Window: "all", Map: "all", Side: "all", Mode: "all", Baseline: "none"}
	got, err := expandLiveRefs(context.Background(), st, "SELECT subject_key, dim, value FROM metric('one') o", scope, 0, map[string]bool{})
	if err != nil {
		t.Fatalf("expandLiveRefs: %v", err)
	}
	want := "SELECT subject_key, dim, value FROM (" + inner + ") o"
	if got != want {
		t.Fatalf("expanded = %q, want %q", got, want)
	}
	if _, err := expandLiveRefs(context.Background(), st, "SELECT metric('one') FROM matches", scope, 0, map[string]bool{}); err == nil || !strings.Contains(err.Error(), "FROM or JOIN") {
		t.Fatalf("bare metric() call err = %v, want a FROM or JOIN refusal", err)
	}
}

// TestRunLiveRefCycle: a metric whose run SQL references itself is refused
// with the cycle error. The save path refuses such a metric, so the row is
// seeded directly.
func TestRunLiveRefCycle(t *testing.T) {
	st := openLiveRefStore(t, map[string]string{
		"selfref": "SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM metric('selfref')",
	})
	scope := LiveScope{SteamID: "76561198000000001", Window: "all", Map: "all", Side: "all", Mode: "all", Baseline: "none"}
	_, err := RunLive(context.Background(), st, "SELECT subject_key, dim, value FROM metric('selfref')", scope)
	if err == nil || !strings.Contains(err.Error(), "a metric can't reference itself: selfref") {
		t.Fatalf("RunLive cycle err = %v, want the self-reference error", err)
	}
}
