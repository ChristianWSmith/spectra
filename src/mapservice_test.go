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

func TestMapServiceListAndGetFoldWorkshop(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedMapRow(t, st, "a", "de_mirage", 30, "ready")
	seedMapRow(t, st, "b", "workshop/123456/de_mirage", 24, "ready")
	seedMapRow(t, st, "c", "de_dust2", 16, "ready")
	seedMapRow(t, st, "d", "de_nuke", 99, "queued") // not ready: excluded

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
	if list[1].Map != "de_mirage" || list[1].MatchCount != 2 || list[1].RoundCount != 54 {
		t.Errorf("de_mirage summary = %+v, want 2 matches and 54 rounds", list[1])
	}
	if list[1].LastImportedAt == nil {
		t.Errorf("de_mirage LastImportedAt is nil, want the import stamp")
	}

	got, err := svc.GetMap("de_mirage")
	if err != nil {
		t.Fatalf("GetMap: %v", err)
	}
	if got.Map != list[1].Map || got.MatchCount != 2 || got.RoundCount != 54 {
		t.Errorf("GetMap(de_mirage) = %+v, want the ListMaps row", got)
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
