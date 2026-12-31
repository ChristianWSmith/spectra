package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// builtinZoneBlockRe is the HEAT_BUILTIN_ZONE_SQL object in frontend/src/lib/heatkinds.js, the one
// place the built-in zone kinds' statements are written.
var builtinZoneBlockRe = regexp.MustCompile(`(?s)HEAT_BUILTIN_ZONE_SQL = \{(.*?)\n\};`)

// builtinHeatStmtRe reads each name-and-statement entry of a HEAT_*_SQL object.
var builtinHeatStmtRe = regexp.MustCompile("(?s)(\\w+): `([^`]*)`")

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

// seedTeamKillMatch stores one ready, analyzed match on de_test with a team kill (100 kills its own
// teammate 300, both ct) and an ordinary kill (200 kills 100, with no Z on the victim), with their
// zone linkages. The team kill is the case the deaths and kills credit gates tell apart.
func seedTeamKillMatch(t *testing.T, st *store.Store) int64 {
	t.Helper()
	em := &models.ExtractedMatch{
		Match: models.Match{Map: "de_test", TickRate: 64, DurationTicks: 2000, Frames: 100,
			PlaybackTimeS: 31.25, RealRounds: 1, ExtractedAt: time.Now(), ParseMS: 1},
		Players: []models.Player{
			{SteamID: "100", Name: "a", Side: "ct", FinalStatePresent: true},
			{SteamID: "200", Name: "b", Side: "t", FinalStatePresent: true},
			{SteamID: "300", Name: "c", Side: "ct", FinalStatePresent: true},
		},
		PlayerStats: []models.PlayerStats{
			{SteamID: "100", Side: "ct", Name: "a"},
			{SteamID: "200", Side: "t", Name: "b"},
			{SteamID: "300", Side: "ct", Name: "c"},
		},
		Rounds: []models.Round{{Number: 1, Winner: "t", StartTick: 0, EndTick: 2000}},
		RoundSides: []models.RoundPlayerSide{
			{Round: 1, SteamID: "100", Side: "ct"},
			{Round: 1, SteamID: "200", Side: "t"},
			{Round: 1, SteamID: "300", Side: "ct"},
		},
		Events: []models.Event{
			{Tick: 10, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "300", Weapon: "ak47",
				PosX: pf(10), PosY: pf(10), PosZ: pf(0),
				AttackerPosX: pf(11), AttackerPosY: pf(11), AttackerPosZ: pf(0)},
			{Tick: 20, Round: 1, Kind: models.EventKill, Attacker: "200", Victim: "100", Weapon: "awp",
				PosX: pf(20), PosY: pf(20), PosZ: nil},
		},
	}
	id, err := st.CreateMatchRow("/d-zone-team-kill.dem", "zone-team-kill-fixture", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, analytics.Config{}, nil); err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if err := stampMatchLive(st, id); err != nil {
		t.Fatalf("stamp analyzed rule: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	const label = "somewhere"
	at := func(seq int, role string) models.EventZone {
		return models.EventZone{Src: models.EventZoneSrcEvent, Seq: seq, Role: role, Zone: label, ZoneKey: 0}
	}
	links := []models.EventZone{
		at(0, models.EventZoneRoleAttacker), at(0, models.EventZoneRoleVictim),
		at(1, models.EventZoneRoleAttacker), at(1, models.EventZoneRoleVictim),
	}
	if err := st.WriteDerivation(id, "ZoneLinks", zoneLinksStampOf(t, st, id), links, store.Stamped(store.ReplaceEventZonesTx)); err != nil {
		t.Fatalf("ReplaceEventZones: %v", err)
	}
	return id
}

// TestBuiltinZoneSQLMatchesBuiltinValues reads each built-in zone statement through the sideloaded
// zones read and requires its rows to equal the built-in zone read's rows, under every filter the
// zone views send (including the unknown-Z flag), in the match, map and career scopes. The fixtures are the shared zone filter fixture and the pooled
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
	teamMatchID := seedTeamKillMatch(t, st)
	seedZonePoolFixtures(t, st)
	metrics.InstallReadGate(st)
	// The team kill counts as a death of its victim and never as a kill of its attacker: the
	// deaths statement must carry the victim, the kills statement must not carry the attacker.
	teamDeaths, err := (&AnalyticsService{st: st}).GetZoneValues(teamMatchID, "deaths", zoneEmptyFilter())
	if err != nil {
		t.Fatalf("built-in deaths team match: %v", err)
	}
	if got := zonePairs(t, teamDeaths)["300\x00de_test|0"]; got == nil || *got != 1 {
		t.Fatalf("team-kill fixture: victim 300 deaths = %v, want 1", got)
	}
	teamKills, err := (&AnalyticsService{st: st}).GetZoneValues(teamMatchID, "kills", zoneEmptyFilter())
	if err != nil {
		t.Fatalf("built-in kills team match: %v", err)
	}
	if _, ok := zonePairs(t, teamKills)["100\x00de_test|0"]; ok {
		t.Fatalf("team-kill fixture: attacker 100 counted a kill for a team kill")
	}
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
		{"zbandUnknown", HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: pf(0), ZMax: pf(120), IncludeUnknownZ: true}},
		{"zbandLowUnknown", HeatmapFilter{RoundFrom: -1, RoundTo: -1, ZMin: pf(1), IncludeUnknownZ: true}},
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
