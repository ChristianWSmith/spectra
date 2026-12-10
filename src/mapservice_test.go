package main

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// seedMapRow inserts a match with a raw map name, rounds and status.
func seedMapRow(t *testing.T, st *store.Store, sha, mapName string, rounds int, status string) {
	t.Helper()
	id, err := st.CreateMatchRow("/demos/"+sha+".dem", sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{Match: models.Match{
		Path: "/demos/" + sha + ".dem", SHA256: sha, Size: 1,
		Map: mapName, RealRounds: rounds, ExtractedAt: time.Now(),
	}}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(id, status, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
}

// seedMapPatch inserts a ready match with a raw map, patch version, rounds
// and import/extract stamps.
func seedMapPatch(t *testing.T, st *store.Store, sha, mapName string, patch, rounds int, stamp time.Time) {
	t.Helper()
	id, err := st.CreateMatchRow("/demos/"+sha+".dem", sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{Match: models.Match{
		Path: "/demos/" + sha + ".dem", SHA256: sha, Size: 1,
		Map: mapName, PatchVersion: patch, RealRounds: rounds, ExtractedAt: stamp,
	}}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(id, "ready", ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
}

func TestMapServiceListAndGetExcludeWorkshop(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedMapRow(t, st, "a", "de_mirage", 30, "ready")
	seedMapRow(t, st, "b", "workshop/123456/de_mirage", 24, "ready") // excluded, not folded
	seedMapRow(t, st, "c", "de_dust2", 16, "ready")
	seedMapRow(t, st, "d", "de_nuke", 99, "queued")   // not ready: excluded
	seedMapRow(t, st, "e", "cs_office", 26, "ready")  // not a defuse map: excluded
	seedMapRow(t, st, "f", "de_mirage", 12, "queued") // not ready: excluded

	svc := &MapService{st: st}
	list, err := svc.ListMaps()
	if err != nil {
		t.Fatalf("ListMaps: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("ListMaps returned %d maps, want 2: %+v", len(list), list)
	}
	if list[0].Map != "de_dust2" || list[0].MatchCount != 1 || list[0].RoundCount != 16 {
		t.Errorf("de_dust2 summary = %+v", list[0])
	}
	if list[1].Map != "de_mirage" || list[1].MatchCount != 1 || list[1].RoundCount != 30 {
		t.Errorf("de_mirage summary = %+v, want 1 match and 30 rounds", list[1])
	}

	got, err := svc.GetMap("de_mirage")
	if err != nil {
		t.Fatalf("GetMap: %v", err)
	}
	if got.Map != list[1].Map || got.MatchCount != 1 || got.RoundCount != 30 {
		t.Errorf("GetMap(de_mirage) = %+v, want the ListMaps row", got)
	}
	// A workshop-named id is not an official map: GetMap rejects it.
	if _, err := svc.GetMap("workshop/123456/de_mirage"); err == nil {
		t.Errorf("GetMap(workshop id) succeeded, want an error")
	}
}

func TestMapServiceLatestPatchThenImport(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	// Patch beats import time: the patch-1000 match was imported first but
	// still counts as the latest, and the newest import at that patch wins.
	seedMapPatch(t, st, "a", "de_mirage", 14089, 26, base.Add(3*time.Hour))
	seedMapPatch(t, st, "b", "de_mirage", 14100, 20, base)
	seedMapPatch(t, st, "c", "de_mirage", 14100, 30, base.Add(time.Hour))
	seedMapPatch(t, st, "d", "de_mirage", 0, 16, base.Add(9*time.Hour)) // unknown patch: never latest over a known one
	// An unknown-patch-only map falls back to import time.
	seedMapPatch(t, st, "e", "de_dust2", 0, 10, base)
	seedMapPatch(t, st, "f", "de_dust2", 0, 12, base.Add(time.Hour))

	svc := &MapService{st: st}
	list, err := svc.ListMaps()
	if err != nil {
		t.Fatalf("ListMaps: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("ListMaps = %+v, want 2 maps", list)
	}
	mirage := list[1]
	if mirage.LatestPatch != 14100 {
		t.Errorf("de_mirage LatestPatch = %d, want 14100", mirage.LatestPatch)
	}
	if mirage.LatestImportedAt == nil || !mirage.LatestImportedAt.Equal(base.Add(time.Hour)) {
		t.Errorf("de_mirage LatestImportedAt = %v, want %v", mirage.LatestImportedAt, base.Add(time.Hour))
	}
	if mirage.MatchCount != 4 || mirage.RoundCount != 26+20+30+16 {
		t.Errorf("de_mirage counts = %+v", mirage)
	}
	dust := list[0]
	if dust.LatestPatch != 0 || dust.LatestImportedAt == nil || !dust.LatestImportedAt.Equal(base.Add(time.Hour)) {
		t.Errorf("de_dust2 latest = %+v, want patch 0 and the newer import", dust)
	}
}

func TestMapServiceGetMapZeroMatchesAndBadID(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := &MapService{st: st}

	zero, err := svc.GetMap("de_overpass")
	if err != nil {
		t.Fatalf("GetMap(valid, no matches): %v", err)
	}
	if zero != (models.MapSummary{Map: "de_overpass"}) {
		t.Errorf("GetMap(no matches) = %+v, want zero summary with the id", zero)
	}

	for _, bad := range []string{"", "workshop/1/de_mirage", "Dust2", "de_", "de_Mirage"} {
		if _, err := svc.GetMap(bad); err == nil {
			t.Errorf("GetMap(%q) succeeded, want an error", bad)
		}
	}
}
