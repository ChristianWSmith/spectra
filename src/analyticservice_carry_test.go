package main

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestValidateCarryCaps pins the grenade carry limits the save path enforces (CS2.md "Grenade
// purchase / carry limits"): four grenades in total, two of them flashbangs, one of every other
// kind. The limits are the registered thresholds, so a loadout at the limit passes and one past it
// is refused on the side and loadout that holds it.
func TestValidateCarryCaps(t *testing.T) {
	item := func(id string, qty int) models.LoadoutItem { return models.LoadoutItem{ID: id, Qty: qty} }
	base := func() models.BuyLoadouts {
		return models.BuyLoadouts{
			Force: models.SideLoadouts{
				T:  []models.LoadoutItem{item("Flashbang", 2), item("Smoke Grenade", 1)},
				CT: []models.LoadoutItem{item("Kevlar Vest", 1)},
			},
			Full: models.SideLoadouts{
				T:  []models.LoadoutItem{item("Flashbang", 2), item("Smoke Grenade", 1), item("HE Grenade", 1)},
				CT: []models.LoadoutItem{item("Flashbang", 1), item("Molotov", 1), item("Decoy Grenade", 1)},
			},
		}
	}
	if err := validateCarryCaps(base()); err != nil {
		t.Fatalf("a loadout at the limits: %v", err)
	}
	cases := []struct {
		name string
		edit func(*models.BuyLoadouts)
		want string
	}{
		{"three flashbangs", func(l *models.BuyLoadouts) {
			l.Full.CT = []models.LoadoutItem{item("Flashbang", 3)}
		}, "flashbangs"},
		{"two smokes", func(l *models.BuyLoadouts) {
			l.Force.T = []models.LoadoutItem{item("Smoke Grenade", 2)}
		}, "one of each grenade kind"},
		{"five grenades", func(l *models.BuyLoadouts) {
			l.Full.T = []models.LoadoutItem{item("Flashbang", 2), item("Smoke Grenade", 1), item("HE Grenade", 1), item("Molotov", 1)}
		}, "5 grenades"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := base()
			tc.edit(&l)
			err := validateCarryCaps(l)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("validateCarryCaps = %v, want an error naming %q", err, tc.want)
			}
		})
	}
}
