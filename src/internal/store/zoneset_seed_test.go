package store

import (
	"fmt"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// seedExtractedZoneSet stores a map's extracted zones through
// ApplyExtraction, the production write (the map-pack extraction carries
// each map's pack record and its zones in one payload) — the same path
// storetest.UpsertExtractedZoneSet drives for tests outside this
// package, which cannot come in here and this package's tests cannot go
// out to storetest (import cycle: storetest imports store). The deleted
// Store.UpsertExtractedZoneSet had no production caller, so this is the
// entry point the in-package tests use.
//
// The map's pack row travels with the zones because that is the
// production shape: an extracted zone set never exists without its
// map's pack record. An existing pack is passed through unchanged (the
// write replaces the row in place, so a fixture's pack stays exactly as
// seeded); a map with no pack yet gets the minimal record the write
// needs, so a zone-only fixture leaves a pack row behind where the
// extraction would have left both.
//
// The set id is read back after the write (the map keeps ONE extracted
// set) — the id the deleted entry point used to hand back. The
// official-map refusal comes from the pack write's own gate, the gate
// production runs first.
//
// TWIN: storetest.UpsertExtractedZoneSet (internal/store/storetest) is
// this same logic for the out-of-package tests. Keep the two identical —
// same ApplyExtraction payload, same pack pass-through, same id
// read-back.
func seedExtractedZoneSet(t *testing.T, s *Store, mapName string, zones []models.Zone) (int64, error) {
	t.Helper()
	pack, ok, err := s.MapPack(mapName)
	if err != nil {
		return 0, err
	}
	if !ok {
		pack = models.MapPack{Map: mapName}
	}
	if _, err := s.ApplyExtraction(ExtractionWrite{
		Packs: []MapPackWrite{{Pack: pack, Zones: zones}},
	}); err != nil {
		return 0, err
	}
	sets, err := s.ListZoneSets(mapName, []string{"extracted"})
	if err != nil {
		return 0, err
	}
	if len(sets) != 1 {
		return 0, fmt.Errorf("extracted zone set of %s = %d rows, want 1", mapName, len(sets))
	}
	return sets[0].ID, nil
}
