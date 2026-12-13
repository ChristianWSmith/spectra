package main

import (
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// TestReplayServiceEnemyVisibility: the bound method returns the store's merged
// per-player ranges, and an unknown match answers empty.
func TestReplayServiceEnemyVisibility(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id, err := st.CreateMatchRow("/d/replaysvc.dem", "sha-replaysvc", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := saveEncounterWindowsForTest(st, id, []models.EncounterWindow{
		{Round: 1, P1: "100", P2: "200", StartTick: 10, EndTick: 20},
		{Round: 1, P1: "100", P2: "300", StartTick: 15, EndTick: 30},
	}, "eb-v1"); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	rs := &ReplayService{st: st}

	got, err := rs.EnemyVisibility(id, 1)
	if err != nil {
		t.Fatalf("EnemyVisibility: %v", err)
	}
	want := []store.EnemyVisibilityRange{
		{SteamID: "100", Round: 1, StartTick: 10, EndTick: 30},
		{SteamID: "200", Round: 1, StartTick: 10, EndTick: 20},
		{SteamID: "300", Round: 1, StartTick: 15, EndTick: 30},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("EnemyVisibility\n got %+v\nwant %+v", got, want)
	}

	none, err := rs.EnemyVisibility(987654, 0)
	if err != nil {
		t.Fatalf("EnemyVisibility(unknown): %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("EnemyVisibility(unknown) = %+v, want empty", none)
	}
}
