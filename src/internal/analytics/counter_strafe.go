package analytics

import (
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// CounterStrafeFraction is the share of a weapon's max run speed below which a
// shot counts as fired while nearly stopped (DESIGN.md 4.8, owner ruling
// 2026-11-28: per-weapon threshold, not the fixed 34 units/s). It is the
// CS_PLAYER_SPEED_DUCK_MODIFIER of the CS:GO movement-inaccuracy rule
// (CS2.md, "Player movement speed for accuracy"): the accuracy penalty starts
// ramping from the ducking speed, so below it the shot is at full accuracy.
const CounterStrafeFraction = 0.34 // mirrors store's COUNTER_STRAFE_FRACTION; pinned by TestCounterStrafeFractionMatchesStore

// CounterStrafeRemapTop is the upper end of the movement-penalty remap
// (fMaxSpeed * 0.95, CS2.md). It bounds the penalty ramp and is NOT the
// stopped threshold; the threshold uses CounterStrafeFraction only.
const CounterStrafeRemapTop = 0.95

// CounterStrafeThresholds returns the stopped-speed threshold in units per
// second for each firearm in models.WeaponDataKeys, read from weapons.json at
// path. A missing file returns the *data.MissingWeaponDataError unchanged: the
// metric is then unavailable, and nothing is estimated.
func CounterStrafeThresholds(path string) (map[string]float32, error) {
	stats, err := data.LoadWeaponData(path)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float32, len(models.WeaponDataKeys))
	for display, key := range models.WeaponDataKeys {
		s, ok := stats[key]
		if !ok {
			continue
		}
		out[display] = CounterStrafeFraction * s.MaxRunSpeed
	}
	return out, nil
}
