package storetest

import (
	"fmt"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// UpsertExtractedZoneSet stores a map's extracted zones the way the
// map-pack extraction does: through ApplyExtraction, the production
// write (a run carries each map's pack record and its zones in one
// payload). store.UpsertExtractedZoneSet had no production caller — the
// extraction writes the zone set inline beside its pack — so tests reach
// the same path through here.
//
// The map's pack row travels with the zones because that is the
// production shape: an extracted zone set never exists without its map's
// pack record. An existing pack is passed through unchanged (the write
// replaces the row in place, so a fixture's pack stays exactly as
// seeded); a map with no pack yet gets the minimal record the write
// needs, so a zone-only fixture leaves a pack row behind where the
// extraction would have left both.
//
// The set id is read back after the write (the map keeps ONE extracted
// set) — the id the deleted entry point used to hand back. The
// official-map refusal comes from the pack write's own gate, the gate
// production runs first.
//
// TWIN: internal/store's seedExtractedZoneSet (_test.go) is the same
// logic for that package's own tests, which cannot import this one
// (import cycle: this package imports internal/store). Keep the two
// identical — same ApplyExtraction payload, same pack pass-through,
// same id read-back.
func UpsertExtractedZoneSet(t testing.TB, st *store.Store, mapName string, zones []models.Zone) (int64, error) {
	t.Helper()
	pack, ok, err := st.MapPack(mapName)
	if err != nil {
		return 0, err
	}
	if !ok {
		pack = models.MapPack{Map: mapName}
	}
	if _, err := st.ApplyExtraction(store.ExtractionWrite{
		Packs: []store.MapPackWrite{{Pack: pack, Zones: zones}},
	}); err != nil {
		return 0, err
	}
	sets, err := st.ListZoneSets(mapName, []string{"extracted"})
	if err != nil {
		return 0, err
	}
	if len(sets) != 1 {
		return 0, fmt.Errorf("extracted zone set of %s = %d rows, want 1", mapName, len(sets))
	}
	return sets[0].ID, nil
}
