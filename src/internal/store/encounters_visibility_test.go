package store

import (
	"reflect"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestListEnemyVisibilityMerges: a player's ranges merge across every enemy it
// fights, overlapping or touching spans become one, and a gap keeps two.
func TestListEnemyVisibilityMerges(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/vis.dem", "sha-vis", time.Now())
	if err := saveEncounterWindowsForTest(s, id, []models.EncounterWindow{
		{Round: 1, P1: "100", P2: "200", StartTick: 1, EndTick: 10},
		{Round: 1, P1: "100", P2: "300", StartTick: 5, EndTick: 20},  // overlaps the first: one range for 100
		{Round: 1, P1: "100", P2: "200", StartTick: 21, EndTick: 25}, // touches: still one range
		{Round: 1, P1: "100", P2: "400", StartTick: 40, EndTick: 50}, // gap: second range for 100
		{Round: 2, P1: "100", P2: "200", StartTick: 3, EndTick: 4},
	}, testEncounterBuild); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	got, err := s.ListEnemyVisibility(id, 0)
	if err != nil {
		t.Fatalf("ListEnemyVisibility: %v", err)
	}
	want := []EnemyVisibilityRange{
		{SteamID: "100", Round: 1, StartTick: 1, EndTick: 25},
		{SteamID: "100", Round: 1, StartTick: 40, EndTick: 50},
		{SteamID: "100", Round: 2, StartTick: 3, EndTick: 4},
		{SteamID: "200", Round: 1, StartTick: 1, EndTick: 10},
		{SteamID: "200", Round: 1, StartTick: 21, EndTick: 25},
		{SteamID: "200", Round: 2, StartTick: 3, EndTick: 4},
		{SteamID: "300", Round: 1, StartTick: 5, EndTick: 20},
		{SteamID: "400", Round: 1, StartTick: 40, EndTick: 50},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ListEnemyVisibility(all)\n got %+v\nwant %+v", got, want)
	}

	one, err := s.ListEnemyVisibility(id, 2)
	if err != nil {
		t.Fatalf("ListEnemyVisibility(round 2): %v", err)
	}
	if len(one) != 2 || one[0].Round != 2 || one[1].Round != 2 {
		t.Fatalf("ListEnemyVisibility(round 2) = %+v, want only round 2 rows", one)
	}
}

// TestListEnemyVisibilityUnknownMatch: a match with no windows (or no such
// match) answers an empty list, not an error.
func TestListEnemyVisibilityUnknownMatch(t *testing.T) {
	s := openMem(t)
	got, err := s.ListEnemyVisibility(987654, 0)
	if err != nil {
		t.Fatalf("ListEnemyVisibility: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("ListEnemyVisibility(unknown) = %+v, want empty", got)
	}
}
