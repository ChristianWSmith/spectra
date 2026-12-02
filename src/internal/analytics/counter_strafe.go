package analytics

// CounterStrafeFraction is the share of a weapon's max run speed below which a
// shot counts as fired while nearly stopped (DESIGN.md 4.8, owner ruling
// 2026-11-28: per-weapon threshold, not the fixed 34 units/s). It is the
// CS_PLAYER_SPEED_DUCK_MODIFIER of the CS:GO movement-inaccuracy rule
// (CS2.md, "Player movement speed for accuracy"): the accuracy penalty starts
// ramping from the ducking speed, so below it the shot is at full accuracy.
const CounterStrafeFraction = 0.34 // mirrors store's COUNTER_STRAFE_FRACTION; pinned by TestCounterStrafeFractionMatchesStore
