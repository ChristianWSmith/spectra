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
	got := models.EvaluateContent(f, func(string) bool { return false }, func(string) bool { return false }, func(string) models.MapState { return models.MapFresh })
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

// TestContentFactsUnnamedRows pins the parser-unnamed signal: an "Unknown" or
// "UNKNOWN" weapon on a counted shot or throw row sets Unnamed; the same name in
// an uncounted round does not.
func TestContentFactsUnnamedRows(t *testing.T) {
	s := openMem(t)
	id, err := s.CreateMatchRow("/d/unnamed.dem", "sha-unnamed", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := testExtracted("sha-unnamed", time.Now())
	em.Events = append(em.Events,
		models.Event{Tick: 100, Round: 0, Kind: models.EventWeaponFire, Attacker: "100", Weapon: "Unknown"},
		models.Event{Tick: 110, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200", Weapon: "Unknown"},
	)
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	f, err := s.ContentFacts(id)
	if err != nil {
		t.Fatalf("ContentFacts: %v", err)
	}
	if f.Unnamed {
		t.Fatalf("Unnamed = true from an uncounted round and a kill row, want false")
	}
	em2 := testExtracted("sha-unnamed-2", time.Now())
	em2.Events = append(em2.Events, models.Event{Tick: 120, Round: 1, Kind: models.EventWeaponFire, Attacker: "100", Weapon: "UNKNOWN"})
	id2, err := s.CreateMatchRow("/d/unnamed2.dem", "sha-unnamed-2", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SaveExtracted(id2, em2); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if f, err = s.ContentFacts(id2); err != nil || !f.Unnamed {
		t.Fatalf("counted UNKNOWN shot: Unnamed = %v (err %v), want true", f.Unnamed, err)
	}
}
