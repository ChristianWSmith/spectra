package main

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

func TestFilterMatch(t *testing.T) {
	cases := []struct {
		name string
		f    filter
		sym  string
		tick int
		want bool
	}{
		{"empty filter matches all", filter{to: -1}, "Bounce.Concrete", 5, true},
		{"substring is case-insensitive", filter{name: "BOUNCE", to: -1}, "Flashbang.Bounce", 5, true},
		{"substring miss", filter{name: "drop", to: -1}, "Flashbang.Bounce", 5, false},
		{"from is inclusive", filter{from: 10, to: -1}, "x", 10, true},
		{"before from", filter{from: 10, to: -1}, "x", 9, false},
		{"to is inclusive", filter{from: 0, to: 20}, "x", 20, true},
		{"after to", filter{from: 0, to: 20}, "x", 21, false},
		{"no upper bound", filter{from: 0, to: -1}, "x", 1 << 30, true},
		{"name and range both apply", filter{name: "land", from: 100, to: 200}, "Land_Wood.StepLeft", 150, true},
		{"name passes but tick out of range", filter{name: "land", from: 100, to: 200}, "Land_Wood.StepLeft", 250, false},
	}
	for _, c := range cases {
		if got := c.f.match(c.sym, c.tick); got != c.want {
			t.Errorf("%s: match(%q, %d) = %v, want %v", c.name, c.sym, c.tick, got, c.want)
		}
	}
}

func TestSelectRowsKinds(t *testing.T) {
	em := &models.ExtractedMatch{
		SoundEvents: []models.SoundEvent{
			{Tick: 10, SOSName: "Land_Wood.StepLeft", Kind: "land", Material: "Wood"},
			{Tick: 50, SOSName: "HEGrenade.Bounce", Kind: "bounce"},
		},
		Events: []models.Event{
			{Tick: 12, Kind: "kill", Attacker: "1", Victim: "2", Weapon: "AK-47"},
			{Tick: 60, Kind: "weapon_drop"},
		},
		GenericEvents: []models.GenericEvent{
			{Tick: 14, Name: "item_remove"},
		},
	}
	all := selectRows(em, filter{to: -1}, "all")
	if len(all.Sounds) != 2 || len(all.Events) != 2 || len(all.Generic) != 1 {
		t.Fatalf("all: got %d sounds, %d events, %d generic", len(all.Sounds), len(all.Events), len(all.Generic))
	}
	onlySounds := selectRows(em, filter{to: -1}, "sounds")
	if len(onlySounds.Events) != 0 || len(onlySounds.Generic) != 0 || len(onlySounds.Sounds) != 2 {
		t.Fatalf("sounds kind leaked other rows: %+v", onlySounds)
	}
	ranged := selectRows(em, filter{name: "bounce", from: 0, to: -1}, "all")
	if len(ranged.Sounds) != 1 || ranged.Sounds[0].Name != "HEGrenade.Bounce" || len(ranged.Events) != 0 {
		t.Fatalf("name filter: %+v", ranged)
	}
	windowed := selectRows(em, filter{from: 11, to: 13}, "all")
	if len(windowed.Sounds) != 0 || len(windowed.Events) != 1 || len(windowed.Generic) != 0 {
		t.Fatalf("tick window 11..13: %+v", windowed)
	}
}
