package store

import (
	"reflect"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// readFreezeGear is the test's read of round_player_freeze_gear for one
// match: rows in (round, steam_id, item) order — the row shape the
// Economy rounds expansion's SQL groups per player.
func readFreezeGear(t *testing.T, s *Store, matchID int64) []models.FreezeGearItem {
	t.Helper()
	// Raw read: settle the ackOnly saves that fed it (admit.go).
	settlePendingOps(t, s)
	rows, err := s.db.Query(
		`SELECT round, steam_id, item, qty FROM round_player_freeze_gear
		 WHERE match_id = ? ORDER BY round, steam_id, item`, matchID)
	if err != nil {
		t.Fatalf("query round_player_freeze_gear: %v", err)
	}
	defer rows.Close()
	var out []models.FreezeGearItem
	for rows.Next() {
		var g models.FreezeGearItem
		if err := rows.Scan(&g.Round, &g.SteamID, &g.Item, &g.Qty); err != nil {
			t.Fatalf("scan round_player_freeze_gear: %v", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate round_player_freeze_gear: %v", err)
	}
	return out
}

// TestRoundFreezeGearRoundTrip pins the Economy expansion's gear storage:
// the extractor's freeze-end per-player loadout rows survive SaveExtracted
// (round, steam id, canonical item name, quantity) and a second
// SaveExtracted REPLACES them (the childTables delete-then-insert) instead
// of failing on the primary key.
func TestRoundFreezeGearRoundTrip(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/freeze-gear.dem", "sha-freeze-gear", time.Now())
	em := testExtracted("sha-freeze-gear", time.Now())
	em.RoundSides = nil
	em.RoundMoney = nil
	em.RoundFreezeEquip = nil
	em.RoundFreezeGear = []models.FreezeGearItem{
		{Round: 1, SteamID: "100", Item: "AK-47", Qty: 1},
		{Round: 1, SteamID: "100", Item: "Flashbang", Qty: 2},
		{Round: 1, SteamID: "200", Item: "Kevlar + Helmet", Qty: 1},
		{Round: 2, SteamID: "100", Item: "Defuse Kit", Qty: 1},
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	want := em.RoundFreezeGear
	if got := readFreezeGear(t, s, id); !reflect.DeepEqual(got, want) {
		t.Errorf("round_player_freeze_gear = %+v, want %+v", got, want)
	}

	// A re-import replaces the child rows (SaveExtracted's contract) —
	// without the childTables entry this insert would collide on the key.
	// Its payload is its own copy: the first save's op may still be queued.
	em2 := *em
	em2.RoundFreezeGear = em.RoundFreezeGear[:1]
	if err := s.SaveExtracted(id, &em2); err != nil {
		t.Fatalf("SaveExtracted (re-import): %v", err)
	}
	if got := readFreezeGear(t, s, id); !reflect.DeepEqual(got, em2.RoundFreezeGear) {
		t.Errorf("after re-import round_player_freeze_gear = %+v, want %+v", got, em2.RoundFreezeGear)
	}
}

// TestRoundFreezeGearAbsentForOlderImports: the read is keyed by match and
// empty for an import that predates the table — the expansion then shows
// the missing-value dash, never a guessed loadout.
func TestRoundFreezeGearAbsentForOlderImports(t *testing.T) {
	s := openMem(t)
	id := saveTestMatch(t, s, "/d/old-import.dem", "sha-old-import", time.Now())
	if got := readFreezeGear(t, s, id); len(got) != 0 {
		t.Errorf("round_player_freeze_gear = %+v, want empty for an import with no gear", got)
	}
}
