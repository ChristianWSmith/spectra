package metrics

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestProfileScopeMatchIDs: the trend's scope keeps the matches the window
// selects, after the map and side filters, on the same ranking as the P1
// window (most recent first by id here). Matches 1..6 as in the P1 fixture.
func TestProfileScopeMatchIDs(t *testing.T) {
	const steam = "76561198000000002"
	path := filepath.Join(t.TempDir(), "profile_scope_ids.db")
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
	InstallReadGate(st)
	// One transaction for the whole seed: this ad-hoc connection carries no
	// synchronous pragma, so an autocommit INSERT per row costs one full WAL
	// fsync apiece — the trap seedKillCreditAll documents
	// (killcredit_fixture_test.go).
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("seed begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	seeds := []struct {
		id       int
		mp, side string
	}{
		{1, "de_mirage", "t"}, {2, "de_mirage", "ct"}, {3, "de_mirage", "t"},
		{4, "de_mirage", "ct"}, {5, "de_dust2", "t"}, {6, "de_dust2", "ct"},
	}
	for _, s := range seeds {
		if _, err := tx.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, 'ready', 0)`, s.id, "ids-"+string(rune('0'+s.id))+".dem", "ids-sha-"+string(rune('0'+s.id)), s.mp); err != nil {
			t.Fatalf("seed match: %v", err)
		}
		if _, err := tx.Exec(`INSERT INTO player_stats (match_id, steam_id, side, won) VALUES (?, ?, ?, 1)`, s.id, steam, s.side); err != nil {
			t.Fatalf("seed player_stats: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}
	_ = db.Close()

	ids := func(window, mp, side string) []int64 {
		t.Helper()
		got, err := ReadProfileScopeMatchIDs(st, LiveScope{SteamID: steam, Window: window, Map: mp, Side: side, Baseline: BaselineNone})
		if err != nil {
			t.Fatalf("ReadProfileScopeMatchIDs(%s,%s,%s): %v", window, mp, side, err)
		}
		var out []int64
		for id := int64(1); id <= 6; id++ {
			if got[id] {
				out = append(out, id)
			}
		}
		return out
	}
	eq := func(name string, got, want []int64) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s = %v, want %v", name, got, want)
			}
		}
	}
	eq("all-time", ids("all", "all", "all"), []int64{1, 2, 3, 4, 5, 6})
	eq("last 3", ids("3", "all", "all"), []int64{4, 5, 6})
	eq("last 2 on de_mirage", ids("2", "de_mirage", "all"), []int64{3, 4})
	eq("all on the ct side", ids("all", "all", "ct"), []int64{2, 4, 6})
}
