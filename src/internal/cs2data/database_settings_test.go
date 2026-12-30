package cs2data

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestArchiveAcceptsAbsentGameSettings: a game value the install did not give is absent from
// the archive, and the archive still imports (the readers treat it as unknown).
func TestArchiveAcceptsAbsentGameSettings(t *testing.T) {
	base := Database{
		Weapons: []WeaponRow{{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.175}},
		Prices:  map[string]int{"AK-47": 2700},
		Sides:   map[string]string{},
	}
	for name, settings := range map[string]map[string]int{
		"none":    nil,
		"partial": {models.GameSettingLossBonus: 1400},
		"full":    {models.GameSettingLossBonus: 1400, models.GameSettingLossBonusStep: 500, models.GameSettingHEBlastReach: 350},
	} {
		d := base
		d.GameSettings = settings
		if err := d.validate(nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestArchiveRefusesInvalidGameSettings: a value that is present must be a known name with a
// non-negative integer.
func TestArchiveRefusesInvalidGameSettings(t *testing.T) {
	base := Database{
		Weapons: []WeaponRow{{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.175}},
		Prices:  map[string]int{"AK-47": 2700},
		Sides:   map[string]string{},
	}
	for name, settings := range map[string]map[string]int{
		"negative amount": {models.GameSettingLossBonus: -1},
		"unknown name":    {"sv_cheats": 1},
	} {
		d := base
		d.GameSettings = settings
		if err := d.validate(nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
