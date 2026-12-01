package metrics

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"sync"
	"sync/atomic"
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
		if _, err := db.Exec(`INSERT INTO player_stats (match_id, steam_id, side, won, entry_kills, entry_deaths) VALUES (?, ?, ?, ?, ?, ?)`, s.id, steam, s.side, s.won, s.ek, s.ed); err != nil {
			t.Fatalf("seed player_stats: %v", err)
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
	if _, err := db.Exec(`INSERT INTO player_stats (match_id, steam_id, side, won, entry_kills, entry_deaths) VALUES (7, ?, 'ct', 1, 0, 0)`, otherSteam); err != nil {
		t.Fatalf("seed other player_stats: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO players (match_id, steam_id, side) VALUES (7, ?, 'ct')`, otherSteam); err != nil {
		t.Fatalf("seed other players: %v", err)
	}
	_ = db.Close()
	return st, InstallReadGate(st)
}

// profileWindowRows reads the stored window metric for one scope and returns
// its matches count and win rate (nil when the rate is NULL).
func profileWindowRows(t *testing.T, st *store.Store, sc store.RawScope) (float64, *float64) {
	t.Helper()
	return profileSetRows(t, st, "profile_window_winrate", sc)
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

// TestProfileWindowMetricEqualsLive: the profile window metric, read through
// the read gate for the same binds, equals the live statement's window set
// (RunProfileLive) for every window, map and side the known answer covers.
func TestProfileWindowMetricEqualsLive(t *testing.T) {
	const steam = "76561198000000001"
	st, _ := seedProfileWindow(t, steam)

	cases := []LiveScope{
		{SteamID: steam, Window: "3", Map: "all", Side: "all", Baseline: "none"},
		{SteamID: steam, Window: "1", Map: "all", Side: "all", Baseline: "none"},
		{SteamID: steam, Window: "2", Map: "de_mirage", Side: "all", Baseline: "none"},
		{SteamID: steam, Window: "all", Map: "all", Side: "t", Baseline: "none"},
		{SteamID: steam, Window: "all", Map: "all", Side: "all", Baseline: "none"},
	}
	for _, lc := range cases {
		live, err := RunProfileLive(context.Background(), st, lc)
		if err != nil {
			t.Fatalf("RunProfileLive(%+v): %v", lc, err)
		}
		matches, rate := profileWindowRows(t, st, store.RawScope{
			SteamID: lc.SteamID, Window: lc.Window, Map: lc.Map, Side: lc.Side, Baseline: lc.Baseline,
		})
		if int(matches) != live.Window.Matches {
			t.Fatalf("%+v: metric matches = %v, live = %d", lc, matches, live.Window.Matches)
		}
		switch {
		case rate == nil && live.Window.WinRate == nil:
		case rate == nil || live.Window.WinRate == nil:
			t.Fatalf("%+v: metric win rate = %v, live = %v", lc, rate, live.Window.WinRate)
		case math.Abs(*rate-*live.Window.WinRate) > 1e-9:
			t.Fatalf("%+v: metric win rate = %v, live = %v", lc, *rate, *live.Window.WinRate)
		}
	}
}

// TestWindowUnitsAreDistinct: two window values are two stored units. Each
// computes once (two runs, not one shared flight), each reads back its own
// rows, and a repeat read of either is fresh (no third run).
func TestWindowUnitsAreDistinct(t *testing.T) {
	const steam = "76561198000000001"
	st, g := seedProfileWindow(t, steam)

	var runs int32
	inner := g.run
	g.run = func(ctx context.Context, st *store.Store, metricID int64, version, ruleVersion int, expr string, sc store.RawScope) error {
		atomic.AddInt32(&runs, 1)
		return inner(ctx, st, metricID, version, ruleVersion, expr, sc)
	}

	w3 := store.RawScope{SteamID: steam, Window: "3", Map: "all", Side: "all", Baseline: "none"}
	w1 := store.RawScope{SteamID: steam, Window: "1", Map: "all", Side: "all", Baseline: "none"}

	// Both windows miss at once. If the single-flight key ignored the window,
	// one read would wait on the other's compute and serve its rows.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, sc := range []store.RawScope{w3, w1} {
		wg.Add(1)
		go func(i int, sc store.RawScope) {
			defer wg.Done()
			_, errs[i] = st.ReadLiveMetricRows("profile_window_winrate", sc)
		}(i, sc)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("concurrent window read: %v", err)
		}
	}
	if n := atomic.LoadInt32(&runs); n != 2 {
		t.Fatalf("runs after two windows = %d, want 2 (one per window)", n)
	}

	m3, _ := profileWindowRows(t, st, w3)
	m1, _ := profileWindowRows(t, st, w1)
	if m3 != 3 || m1 != 1 {
		t.Fatalf("window 3 matches = %v, window 1 matches = %v; want 3 and 1", m3, m1)
	}

	// A repeat read of either window is fresh: no new run.
	profileWindowRows(t, st, w3)
	profileWindowRows(t, st, w1)
	if n := atomic.LoadInt32(&runs); n != 2 {
		t.Fatalf("runs after repeat reads = %d, want 2 (fresh units are not recomputed)", n)
	}
}
