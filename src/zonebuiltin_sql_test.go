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
