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
			SteamID: "76561198000000001", Window: "all", Map: mp, Side: "all", Mode: "all",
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
