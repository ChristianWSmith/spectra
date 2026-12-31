package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// builtinZoneBlockRe is the HEAT_BUILTIN_ZONE_SQL object in frontend/src/lib/heatkinds.js, the one
// place the built-in zone kinds' statements are written.
var builtinZoneBlockRe = regexp.MustCompile("(?s)HEAT_BUILTIN_ZONE_SQL = \\{(.*?)\\n\\};")

// builtinZoneStatements returns the built-in zone statements by kind id, read from heatkinds.js.
func builtinZoneStatements(t *testing.T) map[string]string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("frontend", "src", "lib", "heatkinds.js"))
	if err != nil {
		t.Fatalf("read heatkinds.js: %v", err)
	}
	m := builtinZoneBlockRe.FindSubmatch(src)
	if m == nil {
		t.Fatal("heatkinds.js declares no HEAT_BUILTIN_ZONE_SQL object")
	}
	out := map[string]string{}
	for _, s := range builtinHeatStmtRe.FindAllSubmatch(m[1], -1) {
		out[string(s[1])] = strings.TrimSpace(string(s[2]))
	}
	return out
}

// TestBuiltinZoneSQLMatchesBuiltinValues reads each built-in zone statement through the sideloaded
// zones read and requires its rows to equal the built-in zone read's rows, under every filter the
// zone views send except the unknown-Z flag (the statement's filter binds do not carry it), in the
// match, map and career scopes. The fixtures are the shared zone filter fixture and the pooled
// career and map matches.
func TestBuiltinZoneSQLMatchesBuiltinValues(t *testing.T) {
	stmts := builtinZoneStatements(t)
	if len(stmts) != len(zoneValueKinds()) {
		t.Fatalf("HEAT_BUILTIN_ZONE_SQL has %d statements, want %d (one per zone kind)", len(stmts), len(zoneValueKinds()))
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-sql.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	matchID := seedZoneValueMatch(t, st)
	seedZonePoolFixtures(t, st)
	metrics.InstallReadGate(st)
	as := newTestAnalytics(t, st)
	ps := &ProfileService{st: st}
	ms := &MapService{st: st}
	us := &UserKindService{st: st}
	matchSc := metrics.UserScope{Kind: metrics.UserScopeMatch, MatchID: matchID}
	mapSc := metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}
	careerSc := metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: "100", Window: "all", Map: "de_test", Side: "all"}

	filters := []struct {
		name string
		f    HeatmapFilter
	}{
		{"none", HeatmapFilter{RoundFrom: -1, RoundTo: -1}},
		{"rounds", HeatmapFilter{RoundFrom: 2, RoundTo: 0}},
		{"round1", HeatmapFilter{RoundFrom: -1, RoundTo: 1}},
		{"player", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamID: "100"}},
		{"team", HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"}},
		{"teamT", HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "t"}},
		{"steamIDs", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamIDs: []string{"200"}}},
		{"steamIDsEmpty", HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamIDs: []string{}}},
		{"zband", HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: pf(0), ZMax: pf(120)}},
		{"zbandLow", HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: pf(1)}},
	}
	for _, kind := range zoneValueKinds() {
		def := UserKindDef{Kind: UserKindZones, Positive: stmts[kind]}
		if def.Positive == "" {
			t.Fatalf("no built-in statement for zone kind %q", kind)
		}
		for _, fc := range filters {
			built, err := as.GetZoneValues(matchID, kind, fc.f)
			if err != nil {
				t.Fatalf("built-in %s match %s: %v", kind, fc.name, err)
			}
			user, err := us.GetUserZoneValues(matchSc, def, fc.f)
			if err != nil {
				t.Fatalf("sideloaded %s match %s: %v", kind, fc.name, err)
			}
			requireSameZonePairs(t, "match "+kind+" "+fc.name, zonePairs(t, user), zonePairs(t, built))

			builtMap, err := ms.GetMapZoneValues("de_test", kind, fc.f)
			if err != nil {
				t.Fatalf("built-in %s map %s: %v", kind, fc.name, err)
			}
			userMap, err := us.GetUserZoneValues(mapSc, def, fc.f)
			if err != nil {
				t.Fatalf("sideloaded %s map %s: %v", kind, fc.name, err)
			}
			requireSameZonePairs(t, "map "+kind+" "+fc.name, zonePairs(t, userMap), zonePairs(t, builtMap))

			builtCareer, err := ps.GetCareerZoneValues("100", "de_test", kind, fc.f)
			if err != nil {
				t.Fatalf("built-in %s career %s: %v", kind, fc.name, err)
			}
			userCareer, err := us.GetUserZoneValues(careerSc, def, fc.f)
			if err != nil {
				t.Fatalf("sideloaded %s career %s: %v", kind, fc.name, err)
			}
			requireSameZonePairs(t, "career "+kind+" "+fc.name, zonePairs(t, userCareer), zonePairs(t, builtCareer))
		}
	}
}
