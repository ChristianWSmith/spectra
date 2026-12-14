package metrics

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// otherSteam is the second player seeded by seedProfileWindow (match 7 only).
const otherSteam = "76561198000000002"

// seedProfileWindow opens a store with the six matches of the P1 known answer
// (TestLiveProfileWindowBaseline): one player, ranked most recent first 6..1.
// It returns the store and installs the read gate on it.
func seedProfileWindow(t *testing.T, steam string) (*store.Store, *ReadGate) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "profile_window.db")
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
	seeds := []struct {
		id          int
		mp, side    string
		won, ek, ed int
	}{
		{1, "de_mirage", "t", 0, 0, 1},
		{2, "de_mirage", "ct", 1, 1, 0},
		{3, "de_mirage", "t", 1, 1, 1},
		{4, "de_mirage", "ct", 0, 0, 2},
		{5, "de_dust2", "t", 1, 2, 0},
		{6, "de_dust2", "ct", 1, 1, 1},
	}
	for _, s := range seeds {
		if _, err := db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, 'ready', 0)`, s.id, "pw-"+string(rune('0'+s.id))+".dem", "pw-sha-"+string(rune('0'+s.id)), s.mp); err != nil {
			t.Fatalf("seed match: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO player_stats (match_id, steam_id, side, won) VALUES (?, ?, ?, ?)`, s.id, steam, s.side, s.won); err != nil {
			t.Fatalf("seed player_stats: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO player_streaks (match_id, steam_id, entry_kills, entry_deaths, best_streak) VALUES (?, ?, ?, ?, 0)`, s.id, steam, s.ek, s.ed); err != nil {
			t.Fatalf("seed player_streaks: %v", err)
		}
		// The player row: a write to the match reaches the player through it
		// (playerIDsOf reads players).
		if _, err := db.Exec(`INSERT INTO players (match_id, steam_id, side) VALUES (?, ?, ?)`, s.id, steam, s.side); err != nil {
			t.Fatalf("seed players: %v", err)
		}
	}
	// A second player's match. A write to it must leave the first player's
	// window units fresh (TestWindowUnitNotBehindForOtherPlayer).
	if _, err := db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (7, 'pw-7.dem', 'pw-sha-7', 1024, 'de_mirage', 'ready', 0)`); err != nil {
		t.Fatalf("seed other match: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO player_stats (match_id, steam_id, side, won) VALUES (7, ?, 'ct', 1)`, otherSteam); err != nil {
		t.Fatalf("seed other player_stats: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO players (match_id, steam_id, side) VALUES (7, ?, 'ct')`, otherSteam); err != nil {
		t.Fatalf("seed other players: %v", err)
	}
	// The analyze stage stamps the match's derivation stamps before a match flips to
	// ready; these raw-seeded ready matches model analyzed rows, and every
	// analysis-dependent read — the pool probes of AnalysisPending included —
	// gates on the stamp.
	stampReadyAnalyzed(t, st, db)
	_ = db.Close()
	return st, InstallReadGate(st)
}

// profileSetRows reads a stored set metric (matches and win_rate rows) for one
// scope, the same way profileWindowRows does.
func profileSetRows(t *testing.T, st *store.Store, name string, sc store.RawScope) (float64, *float64) {
	t.Helper()
	rows, err := st.ReadLiveMetricRows(name, sc)
	if err != nil {
		t.Fatalf("ReadLiveMetricRows(%s, %+v): %v", name, sc, err)
	}
	if len(rows) != 2 {
		t.Fatalf("ReadLiveMetricRows(%+v) = %d rows, want 2 (matches, win_rate)", sc, len(rows))
	}
	var matches float64
	var rate *float64
	for _, r := range rows {
		switch r.Dim {
		case "matches":
			if r.Value == nil {
				t.Fatalf("matches is NULL for %+v", sc)
			}
			matches = *r.Value
		case "win_rate":
			rate = r.Value
		}
	}
	return matches, rate
}
