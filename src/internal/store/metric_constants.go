package store

import (
	"regexp"
	"strconv"
)

// metricConstant is one named number that metric SQL may use through `{{CONST:NAME}}`.
// Its value is written into the run form at seed time and at every save, so the owner
// edits a threshold here and nowhere else.
type metricConstant struct {
	Value   float64
	Comment string
}

// metricConstants is the ONE table of constants that metric SQL substitutes. Add a row
// here to name a new threshold; an unknown name in `{{CONST:…}}` is an error at save.
var metricConstants = map[string]metricConstant{
	// Counter-strafing (DESIGN.md 4.8, owner ruling 2026-11-28): a shot counts as fired
	// while nearly stopped when its horizontal speed is below this fraction of the
	// weapon's max run speed (weapons table). 0.34 is CS_PLAYER_SPEED_DUCK_MODIFIER
	// (CS2.md, movement accuracy): the penalty ramp starts there. The 0.95 remap top is
	// not a threshold and has no row.
	"COUNTER_STRAFE_FRACTION": {0.34, "share of a weapon's max run speed below which a shot counts as fired while nearly stopped (counter-strafing)"},
	// Utility metrics (DESIGN.md 4.7, 2026-11-28). Times are whole milliseconds (the table holds ints).
	"UTIL_BLIND_FLOOR_MS":    {300, "a flash blind shorter than this is not counted as blinded (0.3 s floor)"},
	"UTIL_BLIND_CAP_MS":      {4870, "per enemy, teammate or self, per flash: summed blind time capped at this (4.87 s)"},
	"UTIL_FLASH_WINDOW_MS":   {5000, "window from a flash detonation within which a blind, a kill or an assist is linked to that flash (5 s)"},
	"UTIL_DEFAULT_TICK_RATE": {64, "tick rate assumed when a match has none recorded"},
	// Unused utility value at death (DESIGN.md 4.7): list prices ($) of the six utility
	// items, from the CS2 game files, key m_nPrice in scripts/weapons.vdata_c. They must
	// equal models.UtilityPrice (pinned by TestUtilityPriceConstantsMatchModels).
	"UTIL_PRICE_FLASH":      {200, "Flashbang list price, game-file m_nPrice"},
	"UTIL_PRICE_SMOKE":      {300, "Smoke Grenade list price, game-file m_nPrice"},
	"UTIL_PRICE_HE":         {300, "HE Grenade list price, game-file m_nPrice"},
	"UTIL_PRICE_MOLOTOV":    {400, "Molotov list price, game-file m_nPrice"},
	"UTIL_PRICE_INCENDIARY": {500, "Incendiary Grenade list price, game-file m_nPrice"},
	"UTIL_PRICE_DECOY":      {50, "Decoy Grenade list price, game-file m_nPrice"},
	// Aim metrics (DESIGN.md 4.8). Times are whole milliseconds, angles whole degrees.
	// The engagement window: an engagement counts damage or fire only within this span of its sighting.
	"AIM_ENGAGE_WINDOW_MS": {2000, "milliseconds after a sighting within which the player must damage or fire at the enemy for an engagement to count (2 s)"},
	// A shot counts toward time to first shot only when its view direction is within this angle of the enemy's head.
	"AIM_SHOT_CONE_DEG": {10, "degrees between the shot's view direction and the enemy's head within which a shot counts toward time to first shot"},
	// A kill ends its encounter: the victim has no frame at the kill tick, so the window ends at the last
	// visible tick before it. Time to kill accepts a kill up to this many milliseconds after the window end.
	"AIM_TTK_KILL_GRACE_MS": {250, "milliseconds after an encounter's last visible tick within which a kill still counts as inside that encounter (time to kill)"},
	// Spray accuracy: a burst is a run of at least this many consecutive shots (same player, round)...
	"BURST_MIN_SHOTS": {4, "consecutive shots by one player in one round that make a burst (spray accuracy)"},
	// ...whose neighbouring shots are closer than this many milliseconds.
	"BURST_GAP_MS": {1000, "maximum milliseconds between neighbouring shots inside a burst (spray accuracy)"},
}

// MetricConstantValue returns the value of a named metric constant (the same value
// the `{{CONST:NAME}}` macro writes into SQL). ok is false for an unknown name.
func MetricConstantValue(name string) (float64, bool) {
	c, ok := metricConstants[name]
	return c.Value, ok
}

// constMacro expands `{{CONST:NAME}}` to the named constant's value. An unknown name is left
// as the macro text, so the expander's unknown-macro check reports it.
var constMacro = regexp.MustCompile(`\{\{CONST:(\w+)\}\}`)

// expandConstMacros applies the constant macro (see metricConstants).
func expandConstMacros(seed string) string {
	return expandMacro(seed, constMacro, func(g []string) string {
		c, ok := metricConstants[g[1]]
		if !ok {
			return g[0]
		}
		return strconv.FormatFloat(c.Value, 'f', -1, 64)
	})
}
