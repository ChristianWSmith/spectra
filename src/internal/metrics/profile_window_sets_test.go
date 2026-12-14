package metrics

import (
	"strconv"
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
