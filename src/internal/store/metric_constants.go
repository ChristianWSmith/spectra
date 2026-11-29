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
	// Teammate metrics (teammate_win_with, teammate_win_without; the difference is a view step): the
	// round counts a partner-side or without-partner set needs before its rate is shown.
	"TEAMMATE_MIN_ROUNDS": {30, "rounds with a teammate, and rounds without, before a teammate win rate is shown"},
	// Matchup metrics (matchup_kd): the opposing-side matches and rounds an opponent needs.
	"MATCHUP_MIN_MATCHES": {3, "matches on opposing teams before a matchup K/D is shown"},
	"MATCHUP_MIN_ROUNDS":  {30, "rounds on opposing teams before a matchup K/D is shown"},
	// Clutch metrics (DESIGN.md 4.5): clutch situations a size, or a team, needs before its
	// win rate is shown (A2). Owner ruling 2026-11-28: 10 situations (was 1); it supersedes the
	// spec's badge-below-10 rule for these metrics.
	"CLUTCH_MIN_SITUATIONS": {10, "clutch situations at a size (or for a team) before a clutch win rate is shown"},
	// Per-round rates (DESIGN.md 4.1: kills, deaths and assists per round) and the eco and force
	// win rate (4.6). Below this many rounds the value is NULL (4.1: a denominator below 3 is hidden).
	"RATE_MIN_ROUNDS": {3, "rounds before a per-round rate (KPR, DPR, APR) or an eco and force win rate is shown"},
	// Buy-class win rate (DESIGN.md 4.6): rounds bought with one class before its win rate is shown.
	"BUY_CLASS_MIN_ROUNDS": {10, "rounds bought with one buy class before its round win rate is shown"},
	// Opening metrics (DESIGN.md 4.3): the opening attempts a player needs before an opening
	// success rate is shown (A2: NULL below the minimum).
	"OPENING_MIN_ATTEMPTS": {10, "opening attempts before an opening success rate is shown"},
	// Records (DESIGN.md 5.17): the rounds a match needs before its K/D counts for Highest K/D.
	"RECORD_KD_MIN_ROUNDS": {10, "rounds recorded in one match before its K/D counts toward the Highest K/D record"},
	// Records (DESIGN.md 5.17): the opening attempts one match needs before its opening success rate counts toward Highest opening success.
	"RECORD_OPENING_MIN_ATTEMPTS": {5, "opening attempts in one match before its opening success rate counts toward the Highest opening success record"},
	// Counter-strafing (DESIGN.md 4.8, owner ruling 2026-11-28): a shot counts as fired
	// while nearly stopped when its horizontal speed is below this fraction of the
	// weapon's max run speed (weapons table). 0.34 is CS_PLAYER_SPEED_DUCK_MODIFIER
	// (CS2.md, movement accuracy): the penalty ramp starts there. The 0.95 remap top is
	// not a threshold and has no row.
	"COUNTER_STRAFE_FRACTION": {0.34, "share of a weapon's max run speed below which a shot counts as fired while nearly stopped (counter-strafing)"},
	// Counter-strafing: shots with speed data and a weapon threshold a player needs before
	// the counter-strafing rate is shown. The spec names no minimum (DESIGN.md 4.8); 30 is a
	// placeholder that mirrors the spray-accuracy minimum, pending an owner ruling.
	"COUNTER_STRAFE_MIN_SHOTS": {30, "shots with speed data and a weapon threshold before a counter-strafing rate is shown"},
	// Utility metrics (DESIGN.md 4.7, 2026-11-28). Times are whole milliseconds (the table holds ints).
	"UTIL_BLIND_FLOOR_MS":    {300, "a flash blind shorter than this is not counted as blinded (0.3 s floor)"},
	"UTIL_BLIND_CAP_MS":      {4870, "per enemy, teammate or self, per flash: summed blind time capped at this (4.87 s)"},
	"UTIL_FLASH_WINDOW_MS":   {5000, "window from a flash detonation within which a blind, a kill or an assist is linked to that flash (5 s)"},
	"UTIL_DEFAULT_TICK_RATE": {64, "tick rate assumed when a match has none recorded"},
	"UTIL_HE_MIN":            {5, "HE detonations thrown before HE damage per HE is shown"},
	"UTIL_FLASH_MIN":         {10, "flashes thrown before flash success rate and enemies-blinded-per-flash are shown"},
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
	// Spray accuracy: a burst is a run of at least this many consecutive shots (same player, round)...
	"BURST_MIN_SHOTS": {4, "consecutive shots by one player in one round that make a burst (spray accuracy)"},
	// ...whose neighbouring shots are closer than this many milliseconds.
	"BURST_GAP_MS": {1000, "maximum milliseconds between neighbouring shots inside a burst (spray accuracy)"},
	// Spray accuracy is shown only with at least this many shots inside bursts.
	"SPRAY_MIN_BURST_SHOTS": {30, "shots inside bursts before spray accuracy is shown"},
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
