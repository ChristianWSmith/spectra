package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// seedCareerMatch stores one more match (map de_test, players 100/200 on
// ct/t, one counted round) into an open store. sha keeps each match's
// import key distinct.
func seedCareerMatch(t *testing.T, st *store.Store, sha string, events []models.Event) int64 {
	t.Helper()
	id, err := st.CreateMatchRow("/d-"+sha+".dem", sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{
		Match: models.Match{
			Map: "de_test", TickRate: 64, DurationTicks: 1000, Frames: 100,
			PlaybackTimeS: 15.625, RealRounds: 1, ExtractedAt: time.Now(), ParseMS: 1,
		},
		Players: []models.Player{
			{SteamID: "100", Name: "a", Side: "ct", FinalStatePresent: true},
			{SteamID: "200", Name: "b", Side: "t", FinalStatePresent: true},
		},
		// player_stats rows are what the profile scope (ProfileScopeMatchIDs)
		// selects matches by.
		PlayerStats: []models.PlayerStats{
			{SteamID: "100", Side: "ct", Name: "a"},
			{SteamID: "200", Side: "t", Name: "b"},
		},
		Rounds:     []models.Round{{Number: 1, Winner: "ct", StartTick: 0, EndTick: 1000}},
		RoundSides: []models.RoundPlayerSide{{Round: 1, SteamID: "100", Side: "ct"}, {Round: 1, SteamID: "200", Side: "t"}},
		Events:     events,
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	return id
}

// TestCareerHeatmapPoolsMatchesIntoOneGrid seeds two matches. The subject
// (100) takes a kill in each, at far-apart attacker positions (100,100) and
// (400,400); a kill by 200 in the second match must stay out. The career
// heatmap must rasterize the subject's two kills into ONE grid: Samples is
// 2 and the bounds span both positions (a sum of per-match grids would
// carry each match's own bounds instead).
func TestCareerHeatmapPoolsMatchesIntoOneGrid(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "career.db"))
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
	seedCareerMatch(t, st, "career-1", []models.Event{killA})
	seedCareerMatch(t, st, "career-2", []models.Event{killB, otherKill})

	ps := &ProfileService{st: st}
	grid, err := ps.GetCareerHeatmap("100", "all", "de_test", "all", "kills",
		HeatmapFilter{RoundFrom: -1, RoundTo: -1})
	if err != nil {
		t.Fatalf("GetCareerHeatmap(kills): %v", err)
	}
	if grid.Samples != 2 {
		t.Fatalf("samples = %d, want 2 (the subject's kill in each match)", grid.Samples)
	}
	if grid.MinX != 100-heatmapPad || grid.MaxX != 400+heatmapPad {
		t.Errorf("bounds x=[%v,%v], want one shared raster over [%v,%v]",
			grid.MinX, grid.MaxX, 100-heatmapPad, 400+heatmapPad)
	}
	if grid.Kind != "kills" || len(grid.Cells) != heatmapGridSide*heatmapGridSide {
		t.Errorf("grid kind=%q cells=%d, want kills and %d cells",
			grid.Kind, len(grid.Cells), heatmapGridSide*heatmapGridSide)
	}

	// Team filters resolve the party's side in each row's own match: the
	// subject is ct in both matches, so ct keeps both kills and t keeps none.
	teamCT, err := ps.GetCareerHeatmap("100", "all", "de_test", "all", "kills",
		HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"})
	if err != nil {
		t.Fatalf("GetCareerHeatmap(team ct): %v", err)
	}
	if teamCT.Samples != 2 {
		t.Errorf("team ct samples = %d, want 2 (subject is ct in both matches)", teamCT.Samples)
	}
	teamT, err := ps.GetCareerHeatmap("100", "all", "de_test", "all", "kills",
		HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "t"})
	if err != nil {
		t.Fatalf("GetCareerHeatmap(team t): %v", err)
	}
	if teamT.Samples != 0 {
		t.Errorf("team t samples = %d, want 0", teamT.Samples)
	}
}

// TestCareerHeatmapRejectsMapAllAndPresence pins the guard rails: the
// career heatmap needs one map (the scope's 'all' is an error, not a
// pooled read across maps) and presence is out of scope for v1.
func TestCareerHeatmapRejectsMapAllAndPresence(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "career-guard.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ps := &ProfileService{st: st}
	none := HeatmapFilter{RoundFrom: -1, RoundTo: -1}

	_, err = ps.GetCareerHeatmap("100", "all", "all", "all", "kills", none)
	if err == nil || !strings.Contains(err.Error(), "one map") {
		t.Fatalf("map 'all': err = %v, want the one-map error", err)
	}
	_, err = ps.GetCareerHeatmap("100", "all", "de_test", "all", "presence", none)
	if err == nil {
		t.Fatal("presence: want an error (out of scope for v1)")
	}
}

// TestCareerHeatmapKDCombinesKillsAndDeaths seeds one match where the subject
// (100) kills at (100,100) and dies at (400,400). The career kd raster must be
// the signed combine of the career kills and deaths rasters (the same
// combineSignedHeatmaps the match kd kind uses), cell for cell.
func TestCareerHeatmapKDCombinesKillsAndDeaths(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "career-kd.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	kill := models.Event{Tick: 10, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200",
		PosX: pf(0), PosY: pf(0), PosZ: pf(0),
		AttackerPosX: pf(100), AttackerPosY: pf(100), AttackerPosZ: pf(0)}
	death := models.Event{Tick: 20, Round: 1, Kind: models.EventKill, Attacker: "200", Victim: "100",
		PosX: pf(400), PosY: pf(400), PosZ: pf(0),
		AttackerPosX: pf(300), AttackerPosY: pf(300), AttackerPosZ: pf(0)}
	seedCareerMatch(t, st, "career-kd", []models.Event{kill, death})

	ps := &ProfileService{st: st}
	none := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	kills, err := ps.GetCareerHeatmap("100", "all", "de_test", "all", "kills", none)
	if err != nil {
		t.Fatalf("GetCareerHeatmap(kills): %v", err)
	}
	deaths, err := ps.GetCareerHeatmap("100", "all", "de_test", "all", "deaths", none)
	if err != nil {
		t.Fatalf("GetCareerHeatmap(deaths): %v", err)
	}
	kd, err := ps.GetCareerHeatmap("100", "all", "de_test", "all", "kd", none)
	if err != nil {
		t.Fatalf("GetCareerHeatmap(kd): %v", err)
	}
	if kd.Kind != "kd" {
		t.Fatalf("kind = %q, want \"kd\"", kd.Kind)
	}
	want := combineSignedHeatmaps(kills, deaths)
	if len(kd.Cells) != len(want.Cells) || kd.MinX != want.MinX || kd.MaxX != want.MaxX {
		t.Fatalf("kd grid shape/bounds differ from combine(kills, deaths)")
	}
	for i := range want.Cells {
		if kd.Cells[i] != want.Cells[i] {
			t.Fatalf("cell %d = %v, want combine(kills, deaths) = %v", i, kd.Cells[i], want.Cells[i])
		}
	}
}
