package store

import (
	"slices"
	"testing"
)

// seedMapMatch inserts a match row with the given raw map, round count and
// status (the lifecycle path is bypassed: only the columns the maps read matter).
func seedMapMatch(t *testing.T, s *Store, sha, mapName string, rounds int, status string) int64 {
	t.Helper()
	id, err := s.CreateMatchRow("/demos/"+sha+".dem", sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if _, err := s.db.Exec(`UPDATE matches SET map = ?, real_rounds = ? WHERE id = ?`, mapName, rounds, id); err != nil {
		t.Fatalf("seed map: %v", err)
	}
	if err := s.SetMatchStatus(id, status, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	return id
}

func TestReadyMatchIDsForMapFoldsWorkshop(t *testing.T) {
	s := openMem(t)
	plain := seedMapMatch(t, s, "a", "de_mirage", 30, "ready")
	workshop := seedMapMatch(t, s, "b", "workshop/123456/de_mirage", 24, "ready")
	seedMapMatch(t, s, "c", "de_mirage", 16, "queued")          // not ready
	seedMapMatch(t, s, "d", "workshop/9/de_mirage", 0, "error") // not ready
	seedMapMatch(t, s, "e", "de_dust2", 30, "ready")            // other map

	got, err := s.ReadyMatchIDsForMap("de_mirage")
	if err != nil {
		t.Fatalf("ReadyMatchIDsForMap: %v", err)
	}
	want := []int64{plain, workshop}
	if !slices.Equal(got, want) {
		t.Errorf("ReadyMatchIDsForMap(de_mirage) = %v, want %v", got, want)
	}

	none, err := s.ReadyMatchIDsForMap("de_nuke")
	if err != nil {
		t.Fatalf("ReadyMatchIDsForMap(de_nuke): %v", err)
	}
	if len(none) != 0 {
		t.Errorf("ReadyMatchIDsForMap(de_nuke) = %v, want empty", none)
	}
}

func TestReadyMatchMapsReturnsReadyRowsOnly(t *testing.T) {
	s := openMem(t)
	seedMapMatch(t, s, "a", "workshop/1/de_inferno", 26, "ready")
	seedMapMatch(t, s, "b", "de_inferno", 12, "queued")

	rows, err := s.ReadyMatchMaps()
	if err != nil {
		t.Fatalf("ReadyMatchMaps: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("ReadyMatchMaps returned %d rows, want 1", len(rows))
	}
	if rows[0].Map != "workshop/1/de_inferno" || rows[0].RealRounds != 26 {
		t.Errorf("row = %+v, want raw workshop map with 26 rounds", rows[0])
	}
	if !rows[0].ImportedAt.Valid {
		t.Errorf("ImportedAt not set on a row created by CreateMatchRow")
	}
}
