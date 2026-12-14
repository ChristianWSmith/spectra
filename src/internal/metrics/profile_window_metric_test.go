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

// TestProfileWindowRateKnownAnswers (was TestProfileWindowMetricEqualsLive): the
// window's match count and win rate, read through the read gate for the same
// binds, for every window, map and side of the known answer. The rates are the
// fractions of the ranked matches in the window: 6..1 most recent first.
func TestProfileWindowRateKnownAnswers(t *testing.T) {
	const steam = "76561198000000001"
	st, _ := seedProfileWindow(t, steam)

	cases := []struct {
		window, mp, side string
		matches          float64
		rate             *float64
	}{
		{"3", "all", "all", 3, pf(2.0 / 3.0)},   // matches 6,5,4: wins 1,1,0
		{"1", "all", "all", 1, pf(1)},           // match 6: a win
		{"2", "de_mirage", "all", 2, pf(0.5)},   // mirage matches 4,3: wins 0,1
		{"all", "all", "t", 3, pf(2.0 / 3.0)},   // side t: matches 5,3,1: wins 1,1,0
		{"all", "all", "all", 6, pf(4.0 / 6.0)}, // every match: wins 4 of 6
		{"4", "de_dust2", "ct", 1, pf(1)},       // dust2 ct: match 6, a win
	}
	for _, c := range cases {
		matches, rate := profileWindowRows(t, st, store.RawScope{
			SteamID: steam, Window: c.window, Map: c.mp, Side: c.side, Baseline: "none",
		})
		label := c.window + "/" + c.mp + "/" + c.side
		if matches != c.matches {
			t.Fatalf("%s: matches = %v, want %v", label, matches, c.matches)
		}
		switch {
		case rate == nil && c.rate == nil:
		case rate == nil || c.rate == nil:
			t.Fatalf("%s: win rate = %v, want %v", label, rate, c.rate)
		case math.Abs(*rate-*c.rate) > 1e-9:
			t.Fatalf("%s: win rate = %v, want %v", label, *rate, *c.rate)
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
	g.run = func(ctx context.Context, st *store.Store, metricID int64, version int, expr string, sc store.RawScope) error {
		atomic.AddInt32(&runs, 1)
		return inner(ctx, st, metricID, version, expr, sc)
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
