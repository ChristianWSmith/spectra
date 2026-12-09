package store

import (
	"github.com/ChristianWSmith/spectra/internal/models"
)

// This file holds the round lookup for voice reads. The voice chunk index
// lives in the per-match sidecar — <matchDir>/voice/<steamid>.idx,
// internal/sidecar — so this package never reads it (and must NOT import
// sidecar: sidecar is the lower layer, importing it here would be a cycle).

// RoundForTick returns the round that owns tick: the round with the latest
// StartTick at or before it, and whether any round did (false → 0 — a tick
// before the first round). A round owns every tick up to the next round's
// start, so the win (EndTick) plays no part. The one implementation: the
// heatmap's tick→round lookup; a voice index read that needs a round
// derives it here too (the index stores ticks only).
func RoundForTick(rounds []models.Round, tick int) (int, bool) {
	best := -1
	for i, r := range rounds {
		if r.StartTick <= tick && (best < 0 || r.StartTick > rounds[best].StartTick) {
			best = i
		}
	}
	if best < 0 {
		return 0, false
	}
	return rounds[best].Number, true
}
