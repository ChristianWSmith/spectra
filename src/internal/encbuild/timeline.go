package encbuild

import (
	"sort"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
)

// ShotsOf returns the weapon_fire events the build seeds from: a counted round
// with a parseable shooter (the rule the import's shot seeds applied).
func ShotsOf(events []models.Event) []encounter.Shot {
	var shots []encounter.Shot
	for _, e := range events {
		if e.Kind != "weapon_fire" || e.Round <= 0 || e.Attacker == "" {
			continue
		}
		id, ok := parseSteamID(e.Attacker)
		if !ok {
			continue
		}
		shots = append(shots, encounter.Shot{Round: e.Round, Tick: e.Tick, Shooter: id})
	}
	return shots
}

// RoundSpan is one round's stored number and tick range (the rounds table).
type RoundSpan struct {
	Number    int
	StartTick int
	EndTick   int
}

// RoundRangesOf maps each counted round to its tick span (roundRanges at
// import): a round owns every tick from its start up to the tick before the
// next round's start; the last round runs to the demo's last tick. EndTick
// is the win, never the bound.
func RoundRangesOf(rounds []RoundSpan, durationTicks int) map[int]encounter.Range {
	out := make(map[int]encounter.Range, len(rounds))
	sorted := append([]RoundSpan(nil), rounds...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].StartTick < sorted[j].StartTick })
	for i, r := range sorted {
		end := durationTicks - 1
		if i+1 < len(sorted) {
			end = sorted[i+1].StartTick - 1
		}
		if end < r.StartTick {
			end = r.EndTick
		}
		out[r.Number] = encounter.Range{Start: r.StartTick, End: end}
	}
	return out
}
