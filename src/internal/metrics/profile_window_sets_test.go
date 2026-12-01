package metrics

import (
	"context"
	"math"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// steamSets is the player of the P1 known answer (seedProfileWindow). The
// scope lists below use only combinations checkLiveScopeBinds accepts: a
// previous baseline needs a window count, and same_map needs a map.
const steamSets = "76561198000000001"

// profileWindowMatchIDs reads the stored window match set for one scope: the
// dims of profile_window_matches, each a match id.
func profileWindowMatchIDs(t *testing.T, st *store.Store, sc store.RawScope) map[int64]bool {
	t.Helper()
	rows, err := st.ReadLiveMetricRows("profile_window_matches", sc)
	if err != nil {
		t.Fatalf("ReadLiveMetricRows(profile_window_matches, %+v): %v", sc, err)
	}
	ids := map[int64]bool{}
	for _, r := range rows {
		id, err := strconv.ParseInt(r.Dim, 10, 64)
		if err != nil {
			t.Fatalf("dim %q is not a match id: %v", r.Dim, err)
		}
		ids[id] = true
	}
	return ids
}

// TestProfileWindowMatchesEqualsLive: the window match set metric, read through
// the read gate for the same binds, equals ProfileScopeMatchIDs (the live
// statement) for every window, map and side the known answer covers.
func TestProfileWindowMatchesEqualsLive(t *testing.T) {
	st, _ := seedProfileWindow(t, steamSets)

	cases := []LiveScope{
		{SteamID: steamSets, Window: "3", Map: "all", Side: "all", Baseline: "none"},
		{SteamID: steamSets, Window: "1", Map: "all", Side: "all", Baseline: "none"},
		{SteamID: steamSets, Window: "2", Map: "de_mirage", Side: "all", Baseline: "none"},
		{SteamID: steamSets, Window: "all", Map: "all", Side: "t", Baseline: "none"},
		{SteamID: steamSets, Window: "all", Map: "all", Side: "all", Baseline: "none"},
		{SteamID: steamSets, Window: "4", Map: "de_dust2", Side: "ct", Baseline: "none"},
	}
	for _, lc := range cases {
		live, err := ProfileScopeMatchIDs(context.Background(), st, lc)
		if err != nil {
			t.Fatalf("ProfileScopeMatchIDs(%+v): %v", lc, err)
		}
		got := profileWindowMatchIDs(t, st, store.RawScope{
			SteamID: lc.SteamID, Window: lc.Window, Map: lc.Map, Side: lc.Side,
		})
		if len(got) != len(live) {
			t.Fatalf("%+v: metric match ids = %v, live = %v", lc, got, live)
		}
		for id := range live {
			if !got[id] {
				t.Fatalf("%+v: metric match ids = %v, missing live id %d", lc, got, id)
			}
		}
	}
}

// TestProfileBaselineEqualsLive: the baseline metric, read through the read
// gate for the same binds, equals RunProfileLive's baseline set (matches and
// win rate) for each baseline value the statement reads.
func TestProfileBaselineEqualsLive(t *testing.T) {
	st, _ := seedProfileWindow(t, steamSets)

	cases := []LiveScope{
		{SteamID: steamSets, Window: "3", Map: "all", Side: "all", Baseline: "all_other"},
		{SteamID: steamSets, Window: "2", Map: "all", Side: "all", Baseline: "all_other"},
		{SteamID: steamSets, Window: "all", Map: "all", Side: "all", Baseline: "all_other"},
		{SteamID: steamSets, Window: "1", Map: "all", Side: "all", Baseline: "previous"},
		{SteamID: steamSets, Window: "2", Map: "all", Side: "all", Baseline: "previous"},
		{SteamID: steamSets, Window: "1", Map: "de_mirage", Side: "all", Baseline: "same_map"},
		{SteamID: steamSets, Window: "2", Map: "de_mirage", Side: "ct", Baseline: "same_map"},
	}
	for _, lc := range cases {
		live, err := RunProfileLive(context.Background(), st, lc)
		if err != nil {
			t.Fatalf("RunProfileLive(%+v): %v", lc, err)
		}
		if live.Baseline == nil {
			t.Fatalf("%+v: live baseline is nil", lc)
		}
		matches, rate := profileSetRows(t, st, "profile_baseline_winrate", store.RawScope{
			SteamID: lc.SteamID, Window: lc.Window, Map: lc.Map, Side: lc.Side, Baseline: lc.Baseline,
		})
		if int(matches) != live.Baseline.Matches {
			t.Fatalf("%+v: metric baseline matches = %v, live = %d", lc, matches, live.Baseline.Matches)
		}
		switch {
		case rate == nil && live.Baseline.WinRate == nil:
		case rate == nil || live.Baseline.WinRate == nil:
			t.Fatalf("%+v: metric baseline win rate = %v, live = %v", lc, rate, live.Baseline.WinRate)
		case math.Abs(*rate-*live.Baseline.WinRate) > 1e-9:
			t.Fatalf("%+v: metric baseline win rate = %v, live = %v", lc, *rate, *live.Baseline.WinRate)
		}
	}
}

// TestWindowUnitBehindAfterMatchWrite: a write to a match of a player marks
// that player's window unit behind, and the next read recomputes it to the
// live value. The write is DeleteMatchData, the same path that marks writes
// behind (markMatchWritesBehind) in the store.
func TestWindowUnitBehindAfterMatchWrite(t *testing.T) {
	st, g := seedProfileWindow(t, steamSets)

	var runs int32
	inner := g.run
	g.run = func(ctx context.Context, st *store.Store, metricID int64, version, ruleVersion int, expr string, sc store.RawScope) error {
		atomic.AddInt32(&runs, 1)
		return inner(ctx, st, metricID, version, ruleVersion, expr, sc)
	}

	sc := store.RawScope{SteamID: steamSets, Window: "all", Map: "all", Side: "all"}
	// First read computes the unit; a repeat read is fresh.
	profileWindowRows(t, st, sc)
	profileWindowRows(t, st, sc)
	if n := atomic.LoadInt32(&runs); n != 1 {
		t.Fatalf("runs after computing and repeating the read = %d, want 1", n)
	}

	m, err := st.GetMetricByName("profile_window_winrate")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	fresh := func() bool {
		ok, err := st.UnitFresh(m.ID, m.Version, m.Touched, cfg.RuleVersion, sc)
		if err != nil {
			t.Fatalf("UnitFresh: %v", err)
		}
		return ok
	}
	if !fresh() {
		t.Fatal("window unit is not fresh after its compute")
	}

	// Match 6 (the player's most recent) is removed: a write to a match that
	// the player plays.
	if err := st.DeleteMatchData(6); err != nil {
		t.Fatalf("DeleteMatchData(6): %v", err)
	}
	if fresh() {
		t.Fatal("window unit is still fresh after a match write for its player, want behind")
	}

	matches, rate := profileWindowRows(t, st, sc)
	if n := atomic.LoadInt32(&runs); n != 2 {
		t.Fatalf("runs after the behind read = %d, want 2 (one recompute)", n)
	}
	live, err := RunProfileLive(context.Background(), st, LiveScope{SteamID: steamSets, Window: "all", Map: "all", Side: "all", Baseline: "none"})
	if err != nil {
		t.Fatalf("RunProfileLive: %v", err)
	}
	if int(matches) != live.Window.Matches {
		t.Fatalf("recomputed matches = %v, live = %d", matches, live.Window.Matches)
	}
	switch {
	case rate == nil && live.Window.WinRate == nil:
	case rate == nil || live.Window.WinRate == nil:
		t.Fatalf("recomputed win rate = %v, live = %v", rate, live.Window.WinRate)
	case math.Abs(*rate-*live.Window.WinRate) > 1e-9:
		t.Fatalf("recomputed win rate = %v, live = %v", *rate, *live.Window.WinRate)
	}
	if !fresh() {
		t.Fatal("window unit is not fresh after the recompute")
	}
}

// TestWindowUnitNotBehindForOtherPlayer: a write to a match of another player
// leaves this player's window unit fresh (no recompute on the next read).
func TestWindowUnitNotBehindForOtherPlayer(t *testing.T) {
	st, g := seedProfileWindow(t, steamSets)

	var runs int32
	inner := g.run
	g.run = func(ctx context.Context, st *store.Store, metricID int64, version, ruleVersion int, expr string, sc store.RawScope) error {
		atomic.AddInt32(&runs, 1)
		return inner(ctx, st, metricID, version, ruleVersion, expr, sc)
	}

	sc := store.RawScope{SteamID: steamSets, Window: "all", Map: "all", Side: "all"}
	before, _ := profileWindowRows(t, st, sc)
	if n := atomic.LoadInt32(&runs); n != 1 {
		t.Fatalf("runs after the first read = %d, want 1", n)
	}

	m, err := st.GetMetricByName("profile_window_winrate")
	if err != nil {
		t.Fatalf("GetMetricByName: %v", err)
	}
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	// Match 7 belongs to the other player only.
	if err := st.DeleteMatchData(7); err != nil {
		t.Fatalf("DeleteMatchData(7): %v", err)
	}
	ok, err := st.UnitFresh(m.ID, m.Version, m.Touched, cfg.RuleVersion, sc)
	if err != nil {
		t.Fatalf("UnitFresh: %v", err)
	}
	if !ok {
		t.Fatal("this player's window unit went behind after another player's match write")
	}

	after, _ := profileWindowRows(t, st, sc)
	if n := atomic.LoadInt32(&runs); n != 1 {
		t.Fatalf("runs after the other player's write = %d, want 1 (fresh unit not recomputed)", n)
	}
	if after != before {
		t.Fatalf("matches changed to %v from %v for an unrelated write", after, before)
	}
}
