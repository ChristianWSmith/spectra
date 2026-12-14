package encounter

import "math"

// SpeedRuleCanonical is the canonical text of the tick-speed rule the encounter build reads
// (TickSpeed). It is a declared input of the EncounterBuild fingerprint, so a change to the
// formula or its gates moves the stamp.
func SpeedRuleCanonical() string {
	return "tick_speed:formula=hypot(dx,dy)*tickRate/dt;gate=same_round,dt>0,tickRate>0;prev=same_player_on_immediately_preceding_counted_tick;"
}

// TickSpeed is the horizontal (x/y) movement speed of one player between two positioned
// counted ticks, in world units per second: the quantity the game's movement-inaccuracy
// rule reads. ok is false (the speed is NULL, never a guessed 0) on a round change, a
// non-positive tick step, or an unknown tick rate (<= 0).
func TickSpeed(prevTick int32, prevRound int, prevX, prevY float64, tick int32, round int, x, y, tickRate float64) (float64, bool) {
	dt := tick - prevTick
	if prevRound != round || dt <= 0 || tickRate <= 0 {
		return 0, false
	}
	return math.Hypot(x-prevX, y-prevY) * tickRate / float64(dt), true
}
