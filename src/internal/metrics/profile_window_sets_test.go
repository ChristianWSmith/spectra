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

// TestProfileWindowMatchesKnownAnswers (was TestProfileWindowMatchesEqualsLive):
// the window match set, read through the read gate for the same binds, for each
// window, map and side of the known answer (the ids of the matches the window
// selects, after the map and side filters).
func TestProfileWindowMatchesKnownAnswers(t *testing.T) {
	st, _ := seedProfileWindow(t, steamSets)

	cases := []struct {
		sc   LiveScope
		want []int64
	}{
		{LiveScope{Window: "3", Map: "all", Side: "all"}, []int64{4, 5, 6}},
		{LiveScope{Window: "1", Map: "all", Side: "all"}, []int64{6}},
		{LiveScope{Window: "2", Map: "de_mirage", Side: "all"}, []int64{3, 4}},
		{LiveScope{Window: "all", Map: "all", Side: "t"}, []int64{1, 3, 5}},
		{LiveScope{Window: "all", Map: "all", Side: "all"}, []int64{1, 2, 3, 4, 5, 6}},
		{LiveScope{Window: "4", Map: "de_dust2", Side: "ct"}, []int64{6}},
	}
	for _, c := range cases {
		got := profileWindowMatchIDs(t, st, store.RawScope{
			SteamID: steamSets, Window: c.sc.Window, Map: c.sc.Map, Side: c.sc.Side,
		})
		if len(got) != len(c.want) {
			t.Fatalf("%+v: metric match ids = %v, want %v", c.sc, got, c.want)
		}
		for _, id := range c.want {
			if !got[id] {
				t.Fatalf("%+v: metric match ids = %v, missing id %d", c.sc, got, id)
			}
		}
	}
}

// TestProfileBaselineKnownAnswers (was TestProfileBaselineEqualsLive): the
// baseline set, read through the read gate for the same binds, for each baseline
// value. Each row is the baseline's match count and win rate (nil when empty).
func TestProfileBaselineKnownAnswers(t *testing.T) {
	st, _ := seedProfileWindow(t, steamSets)

	cases := []struct {
		sc      LiveScope
		matches int
		rate    *float64
	}{
		{LiveScope{Window: "3", Map: "all", Side: "all", Baseline: "all_other"}, 3, pf(2.0 / 3.0)},      // 3,2,1: wins 1,1,0
		{LiveScope{Window: "2", Map: "all", Side: "all", Baseline: "all_other"}, 4, pf(0.5)},            // 4,3,2,1: wins 0,1,1,0
		{LiveScope{Window: "all", Map: "all", Side: "all", Baseline: "all_other"}, 0, nil},              // empty
		{LiveScope{Window: "1", Map: "all", Side: "all", Baseline: "previous"}, 1, pf(1)},               // 5: a win
		{LiveScope{Window: "2", Map: "all", Side: "all", Baseline: "previous"}, 2, pf(0.5)},             // 4,3: wins 0,1
		{LiveScope{Window: "1", Map: "de_mirage", Side: "all", Baseline: "same_map"}, 3, pf(2.0 / 3.0)}, // mirage 3,2,1 outside window {4}: wins 1,1,0
		{LiveScope{Window: "2", Map: "de_mirage", Side: "ct", Baseline: "same_map"}, 0, nil},            // the ct mirage matches (4,2) are all in the window
	}
	for _, c := range cases {
		matches, rate := profileSetRows(t, st, "profile_baseline_winrate", store.RawScope{
			SteamID: steamSets, Window: c.sc.Window, Map: c.sc.Map, Side: c.sc.Side, Baseline: c.sc.Baseline,
		})
		if int(matches) != c.matches {
			t.Fatalf("%+v: baseline matches = %v, want %v", c.sc, matches, c.matches)
		}
		switch {
		case rate == nil && c.rate == nil:
		case rate == nil || c.rate == nil:
			t.Fatalf("%+v: baseline win rate = %v, want %v", c.sc, rate, c.rate)
		case math.Abs(*rate-*c.rate) > 1e-9:
			t.Fatalf("%+v: baseline win rate = %v, want %v", c.sc, *rate, *c.rate)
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
	// Match 6 is gone: matches 1..5 remain, wins 0,1,1,0,1 = 3 of 5.
	if matches != 5 {
		t.Fatalf("recomputed matches = %v, want 5", matches)
	}
	if rate == nil || math.Abs(*rate-0.6) > 1e-9 {
		t.Fatalf("recomputed win rate = %v, want 0.6", rate)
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
