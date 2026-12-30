package main

import (
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// heatmapKindComms is the comms heatmap: where players are when they talk.
const heatmapKindComms = "comms"

// voicePacketSeconds is the talk time one voice packet deposits. The audio
// packets are 10 ms each, so the cells read as seconds of talk.
const voicePacketSeconds = 0.01

// commsTally counts one deposit walk's voice packets by the reason each one
// was or was not plotted. The reasons are exclusive, so their sum is the
// packets the walk saw. Counted by the deposit walk only.
type commsTally struct {
	Packets  int // every voice fact the walk saw
	Plotted  int
	Caster   int // a caster's packets are never plotted
	NoFrame  int // no position frame at the packet's tick
	NoRound  int // the tick falls outside every round
	Freeze   int // the tick is inside a round's freeze time
	NoSample int // the speaker has no position in that frame (dead)
}

// commsHeatmap is the one-match comms grid. A match whose voice is absent or
// unknown plots nothing and carries its status in Voice; a present match
// streams its sidecar like presence does (sidecarRaster, progress included).
func (s *AnalyticsService) commsHeatmap(matchID int64, f HeatmapFilter) (HeatmapGrid, error) {
	v, err := s.st.MatchVoice(matchID)
	if err != nil {
		return HeatmapGrid{}, err
	}
	if v.Status != models.VoicePresent {
		g := emptyHeatGrid(heatmapKindComms)
		g.Voice = v.Status
		return g, nil
	}
	src, err := presenceSourceFor(s.st, matchID)
	if err != nil {
		return HeatmapGrid{}, err
	}
	return sidecarRaster(commsKind(nil), []presenceSource{src}, f, heatmapProgressFor(s.app), false)
}

// commsKind is the comms kind. A non-nil tally records the deposit walk's
// breakdown.
func commsKind(tally *commsTally) sidecarKind {
	return sidecarKind{kind: heatmapKindComms, readVoice: true,
		walk: func(src presenceSource, d sidecarData, extent bool,
			progress func(done, total int), emit func(heatPoint) error) error {
			return commsWalk(src, d, extent, progress, emit, tally)
		}}
}

// commsWalk emits one match's comms points. Each non-caster voice packet
// deposits voicePacketSeconds at its speaker's own position at the packet's
// tick, taken from the frame at exactly that tick. A packet with no frame at
// its tick, a tick outside every round, a tick inside freeze time, or a
// speaker absent from that frame (dead) is not plotted. Both walks yield the
// same points, so the bounds are the deposited points.
//
// Voice facts are sorted by tick and frames are in stored (tick) order, so one
// merge pass matches them. A fact before the current frame has no frame at its
// tick and is skipped; the facts left after the last frame are too.
func commsWalk(src presenceSource, d sidecarData, extent bool,
	progress func(done, total int), emit func(heatPoint) error, tally *commsTally) error {
	count := func(f func(t *commsTally)) {
		if tally != nil && !extent {
			f(tally)
		}
	}
	n := len(d.frames)
	vi := 0
	for j, fr := range d.frames {
		if j&63 == 0 && n > 0 {
			progress(j, n)
		}
		for vi < len(d.voice) && d.voice[vi].Tick < fr.Tick {
			count(func(t *commsTally) { t.Packets++; t.NoFrame++ })
			vi++
		}
		if vi == len(d.voice) {
			break
		}
		if d.voice[vi].Tick != fr.Tick {
			continue
		}
		rn, found := store.RoundForTick(src.rounds, int(fr.Tick))
		freeze := found && inFreezeTime(src.rounds, int(fr.Tick))
		for ; vi < len(d.voice) && d.voice[vi].Tick == fr.Tick; vi++ {
			v := d.voice[vi]
			count(func(t *commsTally) { t.Packets++ })
			if v.Caster {
				count(func(t *commsTally) { t.Caster++ })
				continue
			}
			if !found {
				count(func(t *commsTally) { t.NoRound++ })
				continue
			}
			if freeze {
				count(func(t *commsTally) { t.Freeze++ })
				continue
			}
			p, ok := commsSpeaker(fr.Players, v.Speaker)
			if !ok {
				count(func(t *commsTally) { t.NoSample++ })
				continue
			}
			count(func(t *commsTally) { t.Plotted++ })
			if err := emit(heatPoint{X: float64(p.X), Y: float64(p.Y), Z: float64(p.Z), HasZ: true,
				Weight: voicePacketSeconds, MatchID: src.matchID, Round: rn,
				Subject: strconv.FormatUint(v.Speaker, 10)}); err != nil {
				return err
			}
		}
	}
	for ; vi < len(d.voice); vi++ {
		count(func(t *commsTally) { t.Packets++; t.NoFrame++ })
	}
	return nil
}

// commsSpeaker is the speaker's position in a frame: the first sighting of the
// steam id. A speaker not in the frame is dead there (frames list alive players
// only) and reads ok=false.
func commsSpeaker(players []extract.PositionPlayer, steamID uint64) (extract.PositionPlayer, bool) {
	for _, p := range players {
		if p.SteamID == steamID {
			return p, true
		}
	}
	return extract.PositionPlayer{}, false
}
