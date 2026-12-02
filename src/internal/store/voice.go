package store

import (
	"github.com/ChristianWSmith/spectra/internal/models"
)

// This file holds the round lookup for voice reads. The voice chunk index
// lives in the per-match sidecar — <matchDir>/voice/<steamid>.idx,
// internal/sidecar — so this package never reads it (and must NOT import
// sidecar: sidecar is the lower layer, importing it here would be a cycle).

// RoundForTick returns the round number whose [StartTick, EndTick] range
// contains tick, and whether any round did (false → 0 — a tick outside
// every round, e.g. before the first freeze). Rounds are chronological and
// non-overlapping; a warmup-less gap between rounds attributes to the
// preceding round via inclusive EndTick. The one implementation: the
// heatmap's tick→round lookup; a voice index read that needs a round
// derives it here too (the index stores ticks only).
func RoundForTick(rounds []models.Round, tick int) (int, bool) {
	for _, r := range rounds {
		if tick >= r.StartTick && tick <= r.EndTick {
			return r.Number, true
		}
	}
	return 0, false
}
