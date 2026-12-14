package store

import (
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestMapPackReplacesInPlace pins the rolling release: a map has one pack row, and a re-extraction
// replaces its fields in place (no version history). Absent optional fields read back empty.
func TestMapPackReplacesInPlace(t *testing.T) {
	s := openMem(t)
	first := models.MapPack{Map: "de_dust2", Radar: `{"file":"radar.png","width":2048,"height":2048}`,
		Transform: `{"pos_x":-2476,"pos_y":3239,"scale":4.4}`, Sites: `{}`, Spawns: `{}`, Source: `{"note":"a"}`,
		ExtractedAt: time.Now().Add(-time.Hour), ExtractorVersion: 1}
	if err := s.UpsertMapPack(first); err != nil {
		t.Fatalf("insert: %v", err)
	}
	second := models.MapPack{Map: "de_dust2", Radar: `{"file":"radar.png","width":2048,"height":2048}`,
		Sites: `{"a":{"x":0.3,"y":0.4}}`, Spawns: `{}`, Source: `{"note":"b"}`, ExtractorVersion: 2}
	if err := s.UpsertMapPack(second); err != nil {
		t.Fatalf("replace: %v", err)
	}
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
	if ok, _ := s.HasMapPack("de_mirage"); ok {
		t.Error("HasMapPack true for a map with no row")
	}
}

// TestMapPackRejectsNonOfficialMap: pack rows are for official maps only.
func TestMapPackRejectsNonOfficialMap(t *testing.T) {
	s := openMem(t)
	if err := s.UpsertMapPack(models.MapPack{Map: "cs_office", Radar: "{}", Sites: "{}", Spawns: "{}", Source: "{}"}); err == nil {
		t.Error("UpsertMapPack accepted a non-official map")
	}
}

// TestWeaponFactsReplaceAndRead: the weapons table is replaced as a whole and reads back sorted.
func TestWeaponFactsReplaceAndRead(t *testing.T) {
	s := openMem(t)
	if err := s.ReplaceWeaponFacts([]WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215}, {Key: "weapon_awp", MaxRunSpeed: 200}}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceWeaponFacts([]WeaponFact{{Key: "weapon_m4a1", MaxRunSpeed: 225}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.WeaponFacts()
	if err != nil || len(got) != 1 || got[0].Key != "weapon_m4a1" {
		t.Errorf("WeaponFacts = %+v, %v; want only the second write", got, err)
	}
}
