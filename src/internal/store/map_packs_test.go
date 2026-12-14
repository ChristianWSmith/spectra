package store

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// seedMapPack writes a pack row through the extraction's pack write
// (ApplyExtraction, the store's only pack-row writer).
func seedMapPack(t *testing.T, s *Store, p models.MapPack) {
	t.Helper()
	if _, err := s.ApplyExtraction(ExtractionWrite{Packs: []MapPackWrite{{Pack: p}}}); err != nil {
		t.Fatalf("write pack %s: %v", p.Map, err)
	}
}

// TestMapPackReplacesInPlace pins the rolling release: a map has one pack row, and a re-extraction
// replaces its fields in place (no version history). Absent optional fields read back empty.
func TestMapPackReplacesInPlace(t *testing.T) {
	s := openMem(t)
	first := models.MapPack{Map: "de_dust2", Radar: `{"file":"radar.png","width":2048,"height":2048}`,
		Transform: `{"pos_x":-2476,"pos_y":3239,"scale":4.4}`, Sites: `{}`, Spawns: `{}`, Source: `{"note":"a"}`,
		ExtractedAt: time.Now().Add(-time.Hour), ExtractorVersion: 1}
	seedMapPack(t, s, first)
	second := models.MapPack{Map: "de_dust2", Radar: `{"file":"radar.png","width":2048,"height":2048}`,
		Sites: `{"a":{"x":0.3,"y":0.4}}`, Spawns: `{}`, Source: `{"note":"b"}`, ExtractorVersion: 2}
	seedMapPack(t, s, second)
	got, ok, err := s.MapPack("de_dust2")
	if err != nil || !ok {
		t.Fatalf("MapPack = %v, %v", ok, err)
	}
	if got.Sites != second.Sites || got.Source != second.Source {
		t.Errorf("row after re-extraction = %+v, want the second write", got)
	}
	if got.ExtractorVersion != second.ExtractorVersion {
		t.Errorf("extractor_version = %d, want %d (replaced with the row)", got.ExtractorVersion, second.ExtractorVersion)
	}
	if got.Transform != "" || got.Layers != "" {
		t.Errorf("absent transform/layers read back as %q / %q, want empty", got.Transform, got.Layers)
	}
	names, err := s.MapPackNames()
	if err != nil || len(names) != 1 || names[0] != "de_dust2" {
		t.Errorf("MapPackNames = %v, %v; want one row", names, err)
	}
	if _, ok, _ := s.MapPack("de_mirage"); ok {
		t.Error("MapPack found a map with no row")
	}
}

// TestMapPackRejectsNonOfficialMap: pack rows are for official maps only.
func TestMapPackRejectsNonOfficialMap(t *testing.T) {
	s := openMem(t)
	bad := MapPackWrite{Pack: models.MapPack{Map: "cs_office", Radar: "{}", Sites: "{}", Spawns: "{}", Source: "{}"}}
	if _, err := s.ApplyExtraction(ExtractionWrite{Packs: []MapPackWrite{bad}}); err == nil {
		t.Error("the pack write accepted a non-official map")
	}
}

// TestWeaponFactsReplaceAndRead: the weapons table is replaced as a whole and reads back sorted.
func TestWeaponFactsReplaceAndRead(t *testing.T) {
	s := openMem(t)
	seedWeaponFacts(t, s, []WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215}, {Key: "weapon_awp", MaxRunSpeed: 200}})
	seedWeaponFacts(t, s, []WeaponFact{{Key: "weapon_m4a1", MaxRunSpeed: 225}})
	got, err := s.WeaponFacts()
	if err != nil || len(got) != 1 || got[0].Key != "weapon_m4a1" {
		t.Errorf("WeaponFacts = %+v, %v; want only the second write", got, err)
	}
}
