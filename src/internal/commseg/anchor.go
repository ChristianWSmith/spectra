package commseg

import (
	"fmt"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

// Anchor sets each segment's positional anchor (the comm_segments anchor columns) from the
// analysis sidecar's counted tick samples. The grid point is the largest multiple of rate
// (the match's tick rate, one second of demo ticks) at or before the segment's start tick,
// and it must lie in the segment's own round: a grid point before the round's start is no
// sample. The speaker's sample at that tick decides the status: no sample or no position is
// no_sample, an alive bit off is dead, and a position is sampled. Nothing is interpolated,
// and the replay sidecar is never read.
//
// A sampled point's zone is resolved with rz (the map's zone set and floor bands, floor-aware
// through zones.Resolver); zoneList is the same zone set, for the label. A point on no floor
// band or in no zone has a NULL zone.
func Anchor(segs []models.CommSegment, rounds []models.Round, ticks []asidecar.TickFrame, rate int, rz *zones.Resolver, zoneList []models.Zone) ([]models.CommSegment, error) {
	if rate < 1 {
		return nil, fmt.Errorf("talk anchors: the match has no tick rate")
	}
	roundStart := make(map[int]int, len(rounds))
	for _, r := range rounds {
		roundStart[r.Number] = r.StartTick
	}
	grid := make(map[int32][]asidecar.TickSample)
	for _, tf := range ticks {
		if int(tf.Tick)%rate == 0 {
			grid[tf.Tick] = tf.Samples
		}
	}
	for i := range segs {
		s := &segs[i]
		s.PosStatus, s.AnchorX, s.AnchorY, s.AnchorZ, s.AnchorZone = models.PosNoSample, nil, nil, nil, nil
		start, ok := roundStart[s.Round]
		if !ok {
			continue
		}
		g := s.StartTick - (((s.StartTick % rate) + rate) % rate)
		if g < start {
			continue
		}
		speaker, err := strconv.ParseUint(s.SteamID, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("talk anchors: speaker %q: %w", s.SteamID, err)
		}
		sample, ok := sampleOf(grid[int32(g)], speaker)
		if !ok {
			continue
		}
		if !sample.Alive {
			s.PosStatus = models.PosDead
			continue
		}
		if !sample.HasPosition {
			continue
		}
		x, y, z := sample.X, sample.Y, sample.Z
		s.PosStatus, s.AnchorX, s.AnchorY, s.AnchorZ = models.PosSampled, &x, &y, &z
		if idx := rz.Resolve(x, y, &z); idx >= 0 && idx < len(zoneList) {
			label := zoneList[idx].Label
			if label == "" {
				label = zoneList[idx].Name
			}
			s.AnchorZone = &label
		}
	}
	return segs, nil
}

// sampleOf returns the speaker's sample in one counted tick, if the tick has one.
func sampleOf(samples []asidecar.TickSample, speaker uint64) (asidecar.TickSample, bool) {
	for _, s := range samples {
		if s.SteamID == speaker {
			return s, true
		}
	}
	return asidecar.TickSample{}, false
}
