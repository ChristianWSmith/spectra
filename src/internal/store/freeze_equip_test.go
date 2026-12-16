package store

import (
	"reflect"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestRoundFreezeEquipRoundTrip pins the Hero input's storage: the
// extractor's freeze-end per-player equipment rows survive SaveExtracted →
// GetRoundFreezeEquip keyed round → side → values (the shape Classify
// consumes), and a second SaveExtracted REPLACES them (the childTables
// delete-then-insert) instead of failing on the primary key.
func TestRoundFreezeEquipRoundTrip(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/freeze-equip.dem", "sha-freeze-equip", time.Now())
	em := testExtracted("sha-freeze-equip", time.Now())
	em.RoundSides = nil
	em.RoundMoney = nil
	em.RoundFreezeEquip = []models.RoundFreezeEquip{
		{Round: 1, SteamID: "100", Side: "ct", Equip: 800},
		{Round: 1, SteamID: "200", Side: "t", Equip: 3700},
		{Round: 2, SteamID: "100", Side: "ct", Equip: 3600},
		{Round: 2, SteamID: "200", Side: "t", Equip: 900},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// A re-import replaces the child rows (SaveExtracted's contract) —
	// without the childTables entry this insert would collide on the key.
	// Its payload is its own copy: the first save's op may still be queued.
	em2 := *em
	em2.RoundFreezeEquip = em.RoundFreezeEquip[:2]
	if err := s.SaveExtracted(id, &em2); err != nil {
		t.Fatalf("SaveExtracted (re-import): %v", err)
	}

	got, err := s.GetRoundFreezeEquip(id)
	if err != nil {
		t.Fatalf("GetRoundFreezeEquip: %v", err)
	}
	want := map[int]map[string][]int{
		1: {"ct": {800}, "t": {3700}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetRoundFreezeEquip = %v, want %v", got, want)
	}
}

// TestRoundFreezeEquipAbsentForOtherMatches: the read is keyed by match and
// empty for a match with no stored samples (an import from before the
// table existed) — the classification then counts zero qualifying players
// rather than guessing.
func TestRoundFreezeEquipAbsentForOtherMatches(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/old-import.dem", "sha-old-import", time.Now())
	got, err := s.GetRoundFreezeEquip(id)
	if err != nil {
		t.Fatalf("GetRoundFreezeEquip: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("GetRoundFreezeEquip = %v, want empty for an import with no samples", got)
	}
}
