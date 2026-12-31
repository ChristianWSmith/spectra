package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// userKillsPerMatch is the kills positions statement bound to :match_id (one run per match).
const userKillsPerMatch = `SELECT match_id, round, COALESCE(apos_x, pos_x) AS x, COALESCE(apos_y, pos_y) AS y,
	attacker AS subject_key FROM events WHERE match_id = :match_id AND kind = 'kill'`

// userKillsWholeScope is the same kills without :match_id: one run over the scope's binds.
const userKillsWholeScope = `SELECT match_id, round, COALESCE(apos_x, pos_x) AS x, COALESCE(apos_y, pos_y) AS y,
	attacker AS subject_key FROM events WHERE kind = 'kill'`

// openUserScopeStore opens a store holding the two career matches of the built-in career tests:
// subject 100 kills in both, subject 200 kills once in the second.
func openUserScopeStore(t *testing.T, name string) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), name+".db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	killA := models.Event{Tick: 10, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
		PosX: pf(0), PosY: pf(0), PosZ: pf(0),
		AttackerPosX: pf(100), AttackerPosY: pf(100), AttackerPosZ: pf(0)}
	killB := models.Event{Tick: 20, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
		PosX: pf(0), PosY: pf(0), PosZ: pf(0),
		AttackerPosX: pf(400), AttackerPosY: pf(400), AttackerPosZ: pf(0)}
	otherKill := models.Event{Tick: 30, Round: 1, Kind: models.EventKill, Attacker: "200", Victim: "100",
		PosX: pf(-500), PosY: pf(-500), PosZ: pf(0),
		AttackerPosX: pf(-500), AttackerPosY: pf(-500), AttackerPosZ: pf(0)}
	seedCareerMatch(t, st, name+"-1", []models.Event{killA})
	seedCareerMatch(t, st, name+"-2", []models.Event{killB, otherKill})
	metrics.InstallReadGate(st)
	return st
}

// TestUserKindCareerScopeHeatmap: a career scope pools the profile scope's matches into one grid,
// as the built-in career heatmap does, for a per-match statement and for a statement that takes
// the scope's binds without :match_id (one run over the scope's matches).
func TestUserKindCareerScopeHeatmap(t *testing.T) {
	st := openUserScopeStore(t, "usercareer")
	us := &UserKindService{st: st}
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	career := metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: "100", Window: "all", Map: "de_test", Side: "all"}

	want, err := (&ProfileService{st: st}).GetCareerHeatmap("100", "all", "de_test", "all", "kills", f)
	if err != nil {
		t.Fatalf("GetCareerHeatmap: %v", err)
	}
	if want.Samples != 2 {
		t.Fatalf("career kills samples = %d, want 2 (the fixture moved)", want.Samples)
	}
	for name, sql := range map[string]string{"per match": userKillsPerMatch, "whole scope": userKillsWholeScope} {
		got, err := us.GetUserHeatmap(career, UserKindDef{Kind: UserKindHeatmap, Positive: sql}, f)
		if err != nil {
			t.Fatalf("%s: GetUserHeatmap: %v", name, err)
		}
		if got.Samples != want.Samples || got.Max != want.Max {
			t.Errorf("%s: samples %d max %v, want the career heatmap's %d %v", name, got.Samples, got.Max, want.Samples, want.Max)
		}
	}
	if _, err := us.GetUserHeatmap(career, UserKindDef{Kind: UserKindHeatmap, Positive: `SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key
		FROM events WHERE victim = :steam_id AND match_id = :match_id`}, f); err != nil {
		t.Errorf("a career statement binding :steam_id and :match_id: %v", err)
	}
	if _, err := us.GetUserHeatmap(career, UserKindDef{Kind: UserKindHeatmap, Positive: `SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key
		FROM events WHERE victim = :steam_id AND kind = 'kill'`}, f); err != nil {
		t.Errorf("a career statement binding :steam_id without :match_id: %v", err)
	}
	if _, err := us.GetUserHeatmap(metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: "100", Window: "all", Map: "all", Side: "all"},
		UserKindDef{Kind: UserKindHeatmap, Positive: userKillsPerMatch}, f); err == nil || !strings.Contains(err.Error(), "one map") {
		t.Errorf("a career heatmap over all maps: err = %v, want the one-map refusal", err)
	}
}

// TestUserKindCareerScopeZones: a zones statement in a career scope runs once with the scope's
// binds, and its rows come back as the statement returned them (two kills over both matches, not
// a per-match figure). A zones statement binding :match_id is refused in that scope.
func TestUserKindCareerScopeZones(t *testing.T) {
	st := openUserScopeStore(t, "usercareerzones")
	us := &UserKindService{st: st}
	career := metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: "100", Window: "all", Map: "all", Side: "all"}
	kills := UserKindDef{Kind: UserKindZones,
		Positive: `SELECT attacker AS subject_key, 'de_test|A' AS dim, COUNT(*) AS value
			FROM events WHERE kind = 'kill' AND attacker = :steam_id GROUP BY attacker`}
	rows, err := us.GetUserZoneValues(career, kills, noFilter)
	if err != nil {
		t.Fatalf("GetUserZoneValues: %v", err)
	}
	if len(rows) != 1 || rows[0].Subject != "100" || rows[0].Value == nil || *rows[0].Value != 2 {
		t.Fatalf("career zones rows %+v, want one row for 100 with 2 kills", rows)
	}
	perMatch := UserKindDef{Kind: UserKindZones,
		Positive: `SELECT attacker AS subject_key, 'de_test|A' AS dim, COUNT(*) AS value
			FROM events WHERE match_id = :match_id AND kind = 'kill' GROUP BY attacker`}
	if _, err := us.GetUserZoneValues(career, perMatch, noFilter); err == nil || !strings.Contains(err.Error(), ":match_id") {
		t.Fatalf("a career zones statement binding :match_id: err = %v, want a refusal naming it", err)
	}
	steamParam := kills
	steamParam.Params = map[string]any{"steam_id": "100"}
	if _, err := us.GetUserZoneValues(career, steamParam, noFilter); err == nil || !strings.Contains(err.Error(), "steam_id") {
		t.Fatalf("a param named like a scope bind: err = %v, want a refusal", err)
	}
}

// TestUserKindMapScope: a map scope pools the map's ready matches as GetMapHeatmap does and binds
// :map_name; a career-only bind is refused there; a name that is not a map is refused.
func TestUserKindMapScope(t *testing.T) {
	st := openUserScopeStore(t, "usermap")
	us := &UserKindService{st: st}
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	mapScope := metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}

	want, err := (&MapService{st: st}).GetMapHeatmap("de_test", "all", "kills", f)
	if err != nil {
		t.Fatalf("GetMapHeatmap: %v", err)
	}
	if want.Samples != 3 {
		t.Fatalf("map kills samples = %d, want 3 (the fixture moved)", want.Samples)
	}
	got, err := us.GetUserHeatmap(mapScope, UserKindDef{Kind: UserKindHeatmap, Positive: userKillsPerMatch}, f)
	if err != nil {
		t.Fatalf("GetUserHeatmap(map): %v", err)
	}
	if got.Samples != want.Samples || got.Max != want.Max {
		t.Errorf("map scope samples %d max %v, want the map heatmap's %d %v", got.Samples, got.Max, want.Samples, want.Max)
	}
	zones := UserKindDef{Kind: UserKindZones,
		Positive: `SELECT attacker AS subject_key, 'de_test|A' AS dim, COUNT(*) AS value
			FROM events WHERE kind = 'kill' AND attacker <> '' AND :map_name = 'de_test' GROUP BY attacker`}
	rows, err := us.GetUserZoneValues(mapScope, zones, noFilter)
	if err != nil {
		t.Fatalf("GetUserZoneValues(map, noFilter): %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("map zones rows %+v, want one row per attacker", rows)
	}
	// :steam_id is the view's player filter in a zones statement: a map view that sets no player
	// binds it NULL, so the statement runs and the row is the all-players subject.
	steamZones := UserKindDef{Kind: UserKindZones, Positive: `SELECT :steam_id AS subject_key, 'de_test|A' AS dim, 1 AS value`}
	srows, err := us.GetUserZoneValues(mapScope, steamZones, noFilter)
	if err != nil || len(srows) != 1 || srows[0].Subject != "" {
		t.Errorf("a map zones statement binding :steam_id: rows %+v err %v, want one all-players row", srows, err)
	}
	if _, err := us.GetUserHeatmap(metrics.UserScope{Kind: metrics.UserScopeMap, Map: "all"}, UserKindDef{Kind: UserKindHeatmap, Positive: userKillsPerMatch}, f); err == nil {
		t.Error("a map scope with no map ran")
	}
}
