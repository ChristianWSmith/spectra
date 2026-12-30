// Package commseg turns one match's raw voice facts into talk segments: one row per
// continuous stretch of voice chunks by one player, inside one round. The grouping
// (Group) is pure; Step runs it for a match and stamps the CommSegments derivation.
package commseg

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// ErrOutOfOrder is returned when one speaker's chunks arrive with a tick lower than the
// tick before them. The analysis voice section is tick-sorted per speaker by construction,
// so this is a corrupt input, never something to sort away.
var ErrOutOfOrder = errors.New("talk segments: a speaker's voice facts are out of tick order")

// Group builds the talk segments from voice facts in delivery order.
//
// facts may interleave speakers, but each speaker's facts must be in non-decreasing tick
// order, equal ticks in delivery order (the voice section's order). For each speaker:
//   - casters are dropped, and so is any speaker not in players (the playing participants);
//   - a fact whose tick no round owns (before the first round's start) is dropped, since
//     talk has no round to belong to;
//   - a new segment starts when the round changes (a round's start tick splits a
//     segment, so a segment belongs to exactly one round), or when the gap to the previous
//     chunk is greater than silence ticks. A gap equal to silence stays in the segment.
//
// Each segment carries the round, the speaker, its first and last tick, and its chunk
// count. The result is sorted by round, start tick and speaker.
func Group(facts []asidecar.VoiceFact, rounds []models.Round, players map[uint64]bool, silence int) ([]models.CommSegment, error) {
	// track is one speaker's open segment: its last chunk's tick and round, and its index in out.
	type track struct {
		last  int32
		round int
		seg   int
	}
	type seg struct {
		models.CommSegment
		speaker uint64
	}
	lastTick := make(map[uint64]int32)
	open := make(map[uint64]track)
	var out []seg
	for _, f := range facts {
		if prev, seen := lastTick[f.Speaker]; seen && f.Tick < prev {
			return nil, fmt.Errorf("%w: speaker %d tick %d after %d", ErrOutOfOrder, f.Speaker, f.Tick, prev)
		}
		lastTick[f.Speaker] = f.Tick
		if f.Caster || !players[f.Speaker] {
			continue
		}
		round, ok := store.RoundForTick(rounds, int(f.Tick))
		if !ok {
			continue
		}
		if t, live := open[f.Speaker]; live && t.round == round && int(f.Tick-t.last) <= silence {
			s := &out[t.seg]
			s.EndTick = int(f.Tick)
			s.ChunkCount++
			t.last = f.Tick
			open[f.Speaker] = t
			continue
		}
		out = append(out, seg{
			CommSegment: models.CommSegment{
				Round:      round,
				SteamID:    strconv.FormatUint(f.Speaker, 10),
				StartTick:  int(f.Tick),
				EndTick:    int(f.Tick),
				ChunkCount: 1,
			},
			speaker: f.Speaker,
		})
		open[f.Speaker] = track{last: f.Tick, round: round, seg: len(out) - 1}
	}
	slices.SortStableFunc(out, func(a, b seg) int {
		if a.Round != b.Round {
			return a.Round - b.Round
		}
		if a.StartTick != b.StartTick {
			return a.StartTick - b.StartTick
		}
		switch {
		case a.speaker < b.speaker:
			return -1
		case a.speaker > b.speaker:
			return 1
		}
		return 0
	})
	res := make([]models.CommSegment, len(out))
	for i, s := range out {
		res[i] = s.CommSegment
	}
	return res, nil
}
