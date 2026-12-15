package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestZoneSetSummaryActiveFlag: the list's in-use flag follows the store's resolution: a map with no
// selection marks its extracted set, a selection moves the flag to the chosen set, and clearing the
// selection puts it back on the extracted set.
func TestZoneSetSummaryActiveFlag(t *testing.T) {
	s := openMem(t)
	ext, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("A")})
	if err != nil {
		t.Fatal(err)
	}
	user, err := s.SaveUserZoneSet(models.ZoneSet{Name: "mine", Map: "de_mirage", Zones: []models.Zone{squareZone("B")}})
	if err != nil {
		t.Fatal(err)
	}
	activeIDs := func() map[int64]bool {
		t.Helper()
		rows, err := s.ListZoneSetSummaries("de_mirage", nil)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]bool{}
		for _, r := range rows {
			if r.Active {
				out[r.ID] = true
			}
		}
		return out
	}
	if got := activeIDs(); !got[ext] || got[user.ID] || len(got) != 1 {
		t.Fatalf("no selection: active = %v, want only the extracted set %d", got, ext)
	}
	if err := s.SetActiveZoneSet("de_mirage", user.ID); err != nil {
		t.Fatal(err)
	}
	if got := activeIDs(); !got[user.ID] || got[ext] || len(got) != 1 {
		t.Fatalf("selected: active = %v, want only %d", got, user.ID)
	}
	if err := s.ClearActiveZoneSet("de_mirage"); err != nil {
		t.Fatal(err)
	}
	if got := activeIDs(); !got[ext] || len(got) != 1 {
		t.Fatalf("cleared: active = %v, want only the extracted set %d", got, ext)
	}
}
