package metrics

// Known answers for the notable-difference flag of the win-rate difference
// (DESIGN 3.3; profileLiveNotableWinRateSQL). The flag is 1 when the window's
// win rate differs from the baseline's by at least one population sd of the
// player's per-match win values in the baseline (each match is 0 or 1).
//
// The player has six matches, most recent first by id: 6,5,4,3,2,1. Their won
// values are 6=1, 5=1, 4=0, 3=1, 2=1, 1=0 (the same seeds as
// TestLiveProfileWindowBaseline, which fixes the win rates used here).
//
// Hand-derived expectations (population sd = sqrt(mean squared deviation)):
//   window 1 (6: 1.0), all_other (5,4,3,2,1 = 1,0,1,1,0): mean 0.6,
//     sd = sqrt((3*0.4^2 + 2*0.6^2)/5) = sqrt(0.24) = 0.4899. |1.0 - 0.6| = 0.4
//     is below 0.4899, so the flag is 0.
//   window 2 (6,5: 1.0), all_other (4,3,2,1 = 0,1,1,0): mean 0.5, sd 0.5.
//     |1.0 - 0.5| = 0.5 is exactly one sd, so the flag is 1.
//   window 2 (6,5: 1.0), previous (4,3 = 0,1): mean 0.5, sd 0.5. Exactly one
//     sd again, so the flag is 1.
//   window 3 (6,5,4: 2/3), all_other (3,2,1 = 1,1,0): mean 2/3, sd sqrt(2)/3.
//     The difference is 0, so the flag is 0.
//   window 1 (6: 1.0), previous (5 only = 1): baseline sd is 0, so NULL.
//   window all (every match: 4/6), all_other (empty): no baseline, so NULL.
//   baseline none: the flag is not computed, so it is nil.

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

func TestLiveProfileNotableWinRate(t *testing.T) {
	const steam = "76561198000000002"
	path := filepath.Join(t.TempDir(), "profile_notable.db")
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
	// id, map, side, won. Recent first is 6,5,4,3,2,1.
	seeds := []struct {
		id   int
		mp   string
		side string
		won  int
	}{
		{1, "de_mirage", "t", 0},
		{2, "de_mirage", "ct", 1},
		{3, "de_mirage", "t", 1},
		{4, "de_mirage", "ct", 0},
		{5, "de_dust2", "t", 1},
		{6, "de_dust2", "ct", 1},
	}
	for _, s := range seeds {
		if _, err := db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, 'ready', 0)`, s.id, "nt-"+string(rune('0'+s.id))+".dem", "nt-sha-"+string(rune('0'+s.id)), s.mp); err != nil {
			t.Fatalf("seed match: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO player_stats (match_id, steam_id, side, won, entry_kills, entry_deaths) VALUES (?, ?, ?, ?, 0, 0)`, s.id, steam, s.side, s.won); err != nil {
			t.Fatalf("seed player_stats: %v", err)
		}
	}
	_ = db.Close()

	run := func(window, baseline string) ProfileScopeValues {
		t.Helper()
		out, err := RunProfileLive(context.Background(), st, LiveScope{
			SteamID: steam, Window: window, Map: "all", Side: "all", Mode: "all", Baseline: baseline,
		})
		if err != nil {
			t.Fatalf("RunProfileLive(window %s, baseline %s): %v", window, baseline, err)
		}
		return out
	}
	wantFlag := func(name string, got *float64, want float64) {
		t.Helper()
		if got == nil || math.Abs(*got-want) > 1e-9 {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
	}

	wantFlag("window 1 vs all_other (0.4 < sd 0.4899)", run("1", "all_other").WinRateNotable, 0)
	wantFlag("window 2 vs all_other (exactly one sd)", run("2", "all_other").WinRateNotable, 1)
	wantFlag("window 2 vs previous (exactly one sd)", run("2", "previous").WinRateNotable, 1)
	wantFlag("window 3 vs all_other (no difference)", run("3", "all_other").WinRateNotable, 0)

	// NULL: a baseline of one match has sd 0; an empty baseline has no rate.
	if got := run("1", "previous").WinRateNotable; got != nil {
		t.Fatalf("flag over a zero-sd baseline = %v, want NULL", *got)
	}
	if got := run("all", "all_other").WinRateNotable; got != nil {
		t.Fatalf("flag over an empty baseline = %v, want NULL", *got)
	}

	// Baseline none computes no comparison, so there is no flag.
	if got := run("3", "none").WinRateNotable; got != nil {
		t.Fatalf("flag with baseline none = %v, want nil", *got)
	}
}
