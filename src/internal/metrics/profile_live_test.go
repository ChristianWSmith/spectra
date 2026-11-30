package metrics

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestLiveProfileWindowBaseline: the P1 summary and the win-rate difference
// on the live path. The player's
// six matches are ranked most recent first by id (no patch or import time is
// seeded). The window is the N most recent matches; the baseline is the set
// the :baseline bind names, outside that window, and never the window itself.
func TestLiveProfileWindowBaseline(t *testing.T) {
	const steam = "76561198000000001"
	path := filepath.Join(t.TempDir(), "profile_live.db")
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
	// id, map, the player's side, won, entry kills, entry deaths. Recent first
	// is 6,5,4,3,2,1.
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
		if _, err := db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, 'ready', 0)`, s.id, "pl-"+string(rune('0'+s.id))+".dem", "pl-sha-"+string(rune('0'+s.id)), s.mp); err != nil {
			t.Fatalf("seed match: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO player_stats (match_id, steam_id, side, won, entry_kills, entry_deaths) VALUES (?, ?, ?, ?, ?, ?)`, s.id, steam, s.side, s.won, s.ek, s.ed); err != nil {
			t.Fatalf("seed player_stats: %v", err)
		}
	}
	_ = db.Close()

	scope := func(window, mp, baseline string) LiveScope {
		return LiveScope{SteamID: steam, Window: window, Map: mp, Side: "all", Baseline: baseline}
	}
	check := func(name string, got *float64, want float64) {
		t.Helper()
		if got == nil || math.Abs(*got-want) > 1e-9 {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
	}
	run := func(sc LiveScope) ProfileScopeValues {
		t.Helper()
		out, err := RunProfileLive(context.Background(), st, sc)
		if err != nil {
			t.Fatalf("RunProfileLive(%+v): %v", sc, err)
		}
		return out
	}

	// Window 3 (matches 6,5,4): wins 1,1,0 = 2/3. Baseline all_other (3,2,1):
	// wins 1,1,0 = 2/3. The difference is 0.
	out := run(scope("3", "all", "all_other"))
	if out.Window.Matches != 3 {
		t.Fatalf("window matches = %d, want 3", out.Window.Matches)
	}
	check("window win rate", out.Window.WinRate, 2.0/3.0)
	if out.Baseline == nil || out.Baseline.Matches != 3 {
		t.Fatalf("baseline = %+v, want 3 matches", out.Baseline)
	}
	check("baseline win rate", out.Baseline.WinRate, 2.0/3.0)
	check("delta (3 vs all_other)", out.WinRateDelta, 0)

	// Window 1 (match 6, a win): 1.0. all_other (5,4,3,2,1): wins 1,0,1,1,0 =
	// 3/5. The metric difference is 0.4.
	out = run(scope("1", "all", "all_other"))
	check("window(1) win rate", out.Window.WinRate, 1.0)
	check("all_other(1) win rate", out.Baseline.WinRate, 0.6)
	check("delta (1 vs all_other)", out.WinRateDelta, 0.4)

	// Window 2 (6,5): 1.0. Previous window (4,3): 0,1 = 0.5. Difference 0.5.
	out = run(scope("2", "all", "previous"))
	check("window(2) win rate", out.Window.WinRate, 1.0)
	if out.Baseline == nil || out.Baseline.Matches != 2 {
		t.Fatalf("previous baseline = %+v, want 2 matches", out.Baseline)
	}
	check("previous win rate", out.Baseline.WinRate, 0.5)
	check("delta (2 vs previous)", out.WinRateDelta, 0.5)

	// Map de_mirage, window 2 (4,3): 0,1 = 0.5. Same-map baseline (2,1):
	// 1,0 = 0.5. Difference 0.
	out = run(scope("2", "de_mirage", "same_map"))
	check("mirage window win rate", out.Window.WinRate, 0.5)
	if out.Baseline == nil || out.Baseline.Matches != 2 {
		t.Fatalf("same_map baseline = %+v, want 2 matches", out.Baseline)
	}
	check("same_map win rate", out.Baseline.WinRate, 0.5)
	check("delta (same_map)", out.WinRateDelta, 0)

	// NULL case: window all has every match and the all_other baseline is
	// empty. The baseline has no rate, so the difference is NULL, not zero.
	out = run(scope("all", "all", "all_other"))
	if out.Window.Matches != 6 {
		t.Fatalf("window all matches = %d, want 6", out.Window.Matches)
	}
	check("window all win rate", out.Window.WinRate, 4.0/6.0)
	if out.Baseline == nil || out.Baseline.Matches != 0 || out.Baseline.WinRate != nil {
		t.Fatalf("empty baseline = %+v, want 0 matches and no rate", out.Baseline)
	}
	if out.WinRateDelta != nil {
		t.Fatalf("delta over an empty baseline = %v, want NULL", *out.WinRateDelta)
	}

	// Baseline none: no baseline set and no difference.
	out = run(scope("3", "all", "none"))
	if out.Baseline != nil || out.WinRateDelta != nil {
		t.Fatalf("baseline none = %+v delta %v, want nil", out.Baseline, out.WinRateDelta)
	}

	// Refusals: previous needs a window count, same_map needs a map.
	for _, bad := range []LiveScope{
		scope("all", "all", "previous"),
		scope("3", "all", "same_map"),
		scope("30m", "all", "none"),
	} {
		if _, err := RunProfileLive(context.Background(), st, bad); err == nil {
			t.Fatalf("RunProfileLive(%+v) accepted; want a refusal", bad)
		}
	}
}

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
	seeds := []struct {
		id       int
		mp, side string
	}{
		{1, "de_mirage", "t"}, {2, "de_mirage", "ct"}, {3, "de_mirage", "t"},
		{4, "de_mirage", "ct"}, {5, "de_dust2", "t"}, {6, "de_dust2", "ct"},
	}
	for _, s := range seeds {
		if _, err := db.Exec(`INSERT INTO matches (id, path, sha256, size, map, status, side_switches) VALUES (?, ?, ?, 1024, ?, 'ready', 0)`, s.id, "ids-"+string(rune('0'+s.id))+".dem", "ids-sha-"+string(rune('0'+s.id)), s.mp); err != nil {
			t.Fatalf("seed match: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO player_stats (match_id, steam_id, side, won, entry_kills, entry_deaths) VALUES (?, ?, ?, 1, 0, 0)`, s.id, steam, s.side); err != nil {
			t.Fatalf("seed player_stats: %v", err)
		}
	}
	_ = db.Close()

	ids := func(window, mp, side string) []int64 {
		t.Helper()
		got, err := ProfileScopeMatchIDs(context.Background(), st, LiveScope{SteamID: steam, Window: window, Map: mp, Side: side, Baseline: BaselineNone})
		if err != nil {
			t.Fatalf("ProfileScopeMatchIDs(%s,%s,%s): %v", window, mp, side, err)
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
