package store

import (
	"reflect"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestContentFactsReadCountedRowsOnly pins the facts a match's content notices
// read: distinct firearm and grenade names from counted rounds only. Warmup
// (round 0) and post-match rows are not content the match used.
func TestContentFactsReadCountedRowsOnly(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/d/content.dem", "sha-content", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := testExtracted("sha-content", time.Now())
	em.Match.Map = "de_new"
	em.Events = append(em.Events,
		models.Event{Tick: 100, Round: 1, Kind: models.EventWeaponFire, Attacker: "100", Weapon: "Test Rifle"},
		models.Event{Tick: 110, Round: 1, Kind: models.EventWeaponFire, Attacker: "100", Weapon: "Test Rifle"},
		models.Event{Tick: 120, Round: 1, Kind: models.EventWeaponFire, Attacker: "100", Weapon: "AK-47"},
		models.Event{Tick: 130, Round: 0, Kind: models.EventWeaponFire, Attacker: "100", Weapon: "Warmup Gun"},
		models.Event{Tick: 140, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Test Grenade"},
		models.Event{Tick: 150, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Smoke Grenade", PostMatch: true},
		// The parser fires weapon_fire for a grenade throw and for a knife swing.
		models.Event{Tick: 140, Round: 1, Kind: models.EventWeaponFire, Attacker: "100", Weapon: "Test Grenade"},
		models.Event{Tick: 170, Round: 1, Kind: models.EventWeaponFire, Attacker: "100", Weapon: "Knife"},
	)
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	f, err := s.ContentFacts(id)
	if err != nil {
		t.Fatalf("ContentFacts: %v", err)
	}
	if f.Map != "de_new" {
		t.Errorf("Map = %q, want de_new", f.Map)
	}
	// Guns: the thrown grenade is out (it is a grenade); the knife stays in the
	// facts and EvaluateContent excludes it.
	if want := []string{"AK-47", "Knife", "Test Rifle"}; !reflect.DeepEqual(f.Guns, want) {
		t.Errorf("Guns = %v, want %v", f.Guns, want)
	}
	if want := []string{"Test Grenade"}; !reflect.DeepEqual(f.Grenades, want) {
		t.Errorf("Grenades = %v, want %v", f.Grenades, want)
	}
	// Through the evaluation: only the unsupported map, the unsupported firearm
	// and the unsupported grenade are notices (no data is read yet, so the
	// known AK-47 is Missing too).
	got := models.EvaluateContent(f, func(string) bool { return false }, func(string) bool { return false })
	want := []models.ContentNotice{
		{Kind: models.ContentMap, Name: "de_new"},
		{Kind: models.ContentGun, Name: "AK-47", Missing: true},
		{Kind: models.ContentGun, Name: "Test Rifle"},
		{Kind: models.ContentGrenade, Name: "Test Grenade"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("notices = %+v, want %+v", got, want)
	}
}

// TestWeaponFactKeysTrackExtractedData pins that the data half of the gun
// rule reads the weapons table as it stands: empty before the CS2 data is
// read, and the extracted keys after.
func TestWeaponFactKeysTrackExtractedData(t *testing.T) {
	s := openMem(t)
	keys, err := s.WeaponFactKeys()
	if err != nil {
		t.Fatalf("WeaponFactKeys: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("before extraction: keys = %v, want none", keys)
	}
	if err := s.ReplaceWeaponFacts([]WeaponFact{{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 1}}); err != nil {
		t.Fatalf("ReplaceWeaponFacts: %v", err)
	}
	keys, err = s.WeaponFactKeys()
	if err != nil {
		t.Fatalf("WeaponFactKeys: %v", err)
	}
	if !keys["weapon_ak47"] || len(keys) != 1 {
		t.Fatalf("after extraction: keys = %v, want weapon_ak47 only", keys)
	}
}
