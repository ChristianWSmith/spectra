package store

import (
	"context"
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// seedMapMatch inserts a match row with the given raw map, round count and
// status (the lifecycle path is bypassed: only the columns the maps read matter).
func seedMapMatch(t *testing.T, s *Store, sha, mapName string, rounds int, status string) int64 {
	t.Helper()
	id, err := s.CreateMatchRow("/demos/"+sha+".dem", sha, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	// CreateMatchRow is ack-only: the row applies at a fence (Manual
	// mode), and the direct UPDATE below must see it.
	if err := s.Fence(context.Background(), writeback.AllTables); err != nil {
		t.Fatalf("settle the match row: %v", err)
	}
	if _, err := s.db.Exec(`UPDATE matches SET map = ?, real_rounds = ? WHERE id = ?`, mapName, rounds, id); err != nil {
		t.Fatalf("seed map: %v", err)
	}
	if err := s.SetMatchStatus(id, status, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	return id
}

func TestReadyMatchIDsForMapExcludesWorkshop(t *testing.T) {
	s := openMem(t)
	plain := seedMapMatch(t, s, "a", "de_mirage", 30, "ready")
	seedMapMatch(t, s, "b", "workshop/123456/de_mirage", 24, "ready") // a workshop map: not a de_mirage match
	seedMapMatch(t, s, "c", "de_mirage", 16, "queued")                // not ready
	seedMapMatch(t, s, "d", "workshop/9/de_mirage", 0, "error")       // not ready
	seedMapMatch(t, s, "e", "de_dust2", 30, "ready")                  // other map

	got, err := s.ReadyMatchIDsForMap("de_mirage")
	if err != nil {
		t.Fatalf("ReadyMatchIDsForMap: %v", err)
	}
	if want := []int64{plain}; !slices.Equal(got, want) {
		t.Errorf("ReadyMatchIDsForMap(de_mirage) = %v, want %v", got, want)
	}

	none, err := s.ReadyMatchIDsForMap("de_nuke")
	if err != nil {
		t.Fatalf("ReadyMatchIDsForMap(de_nuke): %v", err)
	}
	if len(none) != 0 {
		t.Errorf("ReadyMatchIDsForMap(de_nuke) = %v, want empty", none)
	}

	// An id that is not an official map name has no match set, even when a
	// ready row carries exactly that workshop string.
	for _, bad := range []string{"workshop/123456/de_mirage", "cs_office", ""} {
		got, err := s.ReadyMatchIDsForMap(bad)
		if err != nil {
			t.Fatalf("ReadyMatchIDsForMap(%q): %v", bad, err)
		}
		if len(got) != 0 {
			t.Errorf("ReadyMatchIDsForMap(%q) = %v, want empty", bad, got)
		}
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
