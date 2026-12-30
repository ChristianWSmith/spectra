package cs2data

import (
	"strings"
	"testing"
)

// TestArchiveRefusesMissingGameSettings: an archive without an extracted loss bonus
// amount is refused (the import would otherwise store no amount and read as current).
func TestArchiveRefusesMissingGameSettings(t *testing.T) {
	base := Database{
		Weapons: []WeaponRow{{Key: "weapon_ak47", MaxRunSpeed: 215, MoveInaccuracy: 0.175}},
		Prices:  map[string]int{"AK-47": 2700},
		Sides:   map[string]string{},
	}
	noSettings := base
	if err := noSettings.validate(nil); err == nil || !strings.Contains(err.Error(), "cash_team_loser_bonus") {
		t.Errorf("no settings: err = %v, want the missing base named", err)
	}
	partial := base
	partial.GameSettings = map[string]int{"cash_team_loser_bonus": 1400}
	if err := partial.validate(nil); err == nil || !strings.Contains(err.Error(), "consecutive_rounds") {
		t.Errorf("partial settings: err = %v, want the missing step named", err)
	}
	full := base
	full.GameSettings = map[string]int{"cash_team_loser_bonus": 1400, "cash_team_loser_bonus_consecutive_rounds": 500, "weapon_hegrenade.m_flRange": 350}
	if err := full.validate(nil); err != nil {
		t.Errorf("full settings: %v", err)
	}
}
