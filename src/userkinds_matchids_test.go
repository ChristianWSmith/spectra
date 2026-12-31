package main

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
)

// userZonesByMatchIDs counts the scope's kills by subject 100 through :match_ids: the statement
// selects the scope's matches itself, once, and returns one row for the whole scope.
const userZonesByMatchIDs = `SELECT attacker AS subject_key, 'de_test|A' AS dim, COUNT(*) AS value
	FROM events WHERE kind = 'kill' AND attacker = :steam_id
	AND match_id IN (SELECT value FROM json_each(:match_ids)) GROUP BY attacker`

// userKillsByMatchIDs is the kills positions statement selected through :match_ids (no :match_id).
const userKillsByMatchIDs = `SELECT match_id, round, COALESCE(apos_x, pos_x) AS x, COALESCE(apos_y, pos_y) AS y,
	attacker AS subject_key FROM events WHERE kind = 'kill'
	AND match_id IN (SELECT value FROM json_each(:match_ids))`

// TestUserKindMatchIDsAreTheBuiltInSet: a career window and a map select, through :match_ids, the
// same match set the built-in reads pool (ReadProfileScopeMatchIDs and ReadyMatchIDsForMap). The
// fixture has two matches; window "1" selects one of them, so the scope's count must follow the
// window, not the whole store.
func TestUserKindMatchIDsAreTheBuiltInSet(t *testing.T) {
	st := openUserScopeStore(t, "usermatchids")
	us := &UserKindService{st: st}
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}

	for _, window := range []string{"1", "all"} {
		career := metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: "100", Window: window, Map: "de_test", Side: "all"}
		set, err := metrics.ReadProfileScopeMatchIDs(st, metrics.LiveScope{SteamID: "100", Window: window,
			Map: "de_test", Side: "all", Baseline: metrics.BaselineNone})
		if err != nil {
			t.Fatalf("window %s: ReadProfileScopeMatchIDs: %v", window, err)
		}
		// Each fixture match holds exactly one kill by subject 100, so the count is the set's size.
		rows, err := us.GetUserZoneValues(career, UserKindDef{Kind: UserKindZones, Positive: userZonesByMatchIDs}, noFilter)
		if err != nil {
			t.Fatalf("window %s: GetUserZoneValues: %v", window, err)
		}
		if len(rows) != 1 || rows[0].Value == nil || int(*rows[0].Value) != len(set) {
			t.Fatalf("window %s: zones rows %+v, want the built-in set's %d matches", window, rows, len(set))
		}
		g, err := us.GetUserHeatmap(career, UserKindDef{Kind: UserKindHeatmap, Positive: userKillsByMatchIDs}, f)
		if err != nil {
			t.Fatalf("window %s: GetUserHeatmap: %v", window, err)
		}
		if g.Samples != len(set) {
			t.Fatalf("window %s: heatmap samples %d, want %d", window, g.Samples, len(set))
		}
	}

	mapScope := metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}
	ids, err := st.ReadyMatchIDsForMap("de_test")
	if err != nil {
		t.Fatalf("ReadyMatchIDsForMap: %v", err)
	}
	rows, err := us.GetUserZoneValues(mapScope, UserKindDef{Kind: UserKindZones, Positive: userZonesByMatchIDs,
		Params: map[string]any{}}, noFilter)
	if err != nil || len(rows) != 0 {
		t.Fatalf("map zones with :steam_id, no player set: err = %v rows %+v, want the statement to run with the player bind NULL", err, rows)
	}
	mapZones := `SELECT attacker AS subject_key, 'de_test|A' AS dim, COUNT(*) AS value
		FROM events WHERE kind = 'kill' AND attacker <> ''
		AND match_id IN (SELECT value FROM json_each(:match_ids)) GROUP BY attacker`
	rows, err = us.GetUserZoneValues(mapScope, UserKindDef{Kind: UserKindZones, Positive: mapZones}, noFilter)
	if err != nil {
		t.Fatalf("map zones: %v", err)
	}
	total := 0.0
	for _, r := range rows {
		if r.Value != nil {
			total += *r.Value
		}
	}
	// Three kills in the two matches of the map (two by 100, one by 200).
	if total != 3 || len(ids) != 2 {
		t.Fatalf("map zones total %v over %d ready matches, want 3 kills over 2 matches (rows %+v)", total, len(ids), rows)
	}
}
