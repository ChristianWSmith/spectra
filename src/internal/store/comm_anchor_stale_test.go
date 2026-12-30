package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestZoneSetChangeMarksTalkAnchorsBehind: a write that moves a map's effective zone set deletes
// that map's CommSegments stamp (the anchor zone is resolved against the set), so its talk
// segments rebuild on the next recompute. Another map's stamp survives.
func TestZoneSetChangeMarksTalkAnchorsBehind(t *testing.T) {
	s := openMem(t)
	id := saveZoneMapMatch(t, s, "de_mirage", "sha-comm-anchor")
	otherID := saveZoneMapMatch(t, s, "de_dust2", "sha-comm-anchor-other")
	if _, err := seedExtractedZoneSet(t, s, "de_mirage", []models.Zone{squareZone("A")}); err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	if _, err := seedExtractedZoneSet(t, s, "de_dust2", []models.Zone{squareZone("D")}); err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	for _, m := range []int64{id, otherID} {
		if err := s.WriteDerivation(m, CommSegmentsDerivation, "fp", []models.CommSegment(nil),
			Stamped(ReplaceCommSegmentsTx)); err != nil {
			t.Fatalf("WriteDerivation(%d): %v", m, err)
		}
	}

	mine, err := s.SaveUserZoneSet(models.ZoneSet{Name: "anchor-mine", Map: "de_mirage", Zones: []models.Zone{squareZone("Z")}})
	if err != nil {
		t.Fatalf("SaveUserZoneSet: %v", err)
	}
	if err := s.SetActiveZoneSet("de_mirage", mine.ID); err != nil {
		t.Fatalf("SetActiveZoneSet: %v", err)
	}
	if _, ok, err := s.DerivationStamp(id, CommSegmentsDerivation); err != nil || ok {
		t.Fatalf("de_mirage CommSegments stamp after the zone change = (ok %v, err %v); want deleted", ok, err)
	}
	if got, ok, err := s.DerivationStamp(otherID, CommSegmentsDerivation); err != nil || !ok || got != "fp" {
		t.Fatalf("de_dust2 CommSegments stamp = (%q, %v, %v); want untouched", got, ok, err)
	}
}
