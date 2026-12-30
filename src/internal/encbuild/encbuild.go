// Package encbuild is the encounter build rule as an analysis derivation's
// pure core: it turns one match's stored analysis facts (the analysis sidecar's
// frames, counted tick samples, door pose timeline and smoke voxel journals,
// plus the match's event and round facts) into the encounter windows and
// encounters the analytics layer stores.
//
// The rule is the one the import used to run during the parse (windowCollector
// in extract, removed when the build moved here), and it is byte-equivalent to it: the same frame
// merge (add + addTicks), the same smoke gate, the same encounter.Build /
// BuildWindows and the same row conversion. Nothing here reads the database or
// the render geometry: the caller supplies the occluder and the loaded facts,
// so the outputs stay separable from their store write (the sidecar project
// publishes them later).
//
// The sampling method (encounter.Sampler) and the timeline rules (Timeline)
// are the two pluggable parts. The default method is the visible-face grid
// (encounter.DefaultSampler) and the default timeline (the zero Timeline, no rules); the stamp
// fingerprints both (see analytics).
package encbuild

import (
	"errors"
	"sort"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
	"github.com/ChristianWSmith/spectra/internal/smokevox"
)

// Inputs are the facts one match's build reads. Frames and Ticks are the
// analysis sidecar's streams in stored order; Shots, Rounds and Smokes come
// from the match's events and rounds (see ShotsOf, KillsOf, RoundRangesOf and
// SmokeVolumesOf); Journals and HE feed the smoke voxel reconstruction.
type Inputs struct {
	Frames   []asidecar.Frame
	Ticks    []asidecar.TickFrame
	Doors    []encounter.DoorTrack
	Journals []smokerule.SmokeVoxRecord
	HE       []smokevox.Blast
	Shots    []encounter.Shot
	Kills    []encounter.Kill
	Rounds   map[int]encounter.Range
	Smokes   []encounter.SmokeVolume
	// TickRate is the match's recorded tick rate (0 when none): the speed rule's rate.
	TickRate float64
}

// Rule is the full rule a build runs under: the sampling method and the
// timeline rules. The zero value of Timeline and a nil Method are the default rule.
type Rule struct {
	Method   encounter.Sampler
	Timeline encounter.Timeline
}

// Result is one build's output: the stored rows, ready for the store write.
type Result struct {
	Windows []models.EncounterWindow
	Stats   encounter.Stats
	// Rule is the canonical text of the rule the build ran under (set by
	// BuildEncounters; the EncounterBuild fingerprint is computed from it).
	Rule string
}

// Build runs the rule over the inputs under occ (the map's sight-line
// occluder, door-aware). A nil or empty frame set builds nothing (no windows,
// no error), as the import did for a match with no frames.
func Build(in Inputs, occ encounter.Occluder, rule Rule) (Result, error) {
	if rule.Method == nil {
		rule.Method = encounter.DefaultSampler()
	}
	if err := rule.Timeline.Check(); err != nil {
		return Result{}, err
	}
	// The rule must describe itself: its canonical text (the fingerprint) has to
	// parse back to a valid method and timeline, so a stored stamp never names a
	// rule the build did not run.
	if _, _, err := encounter.ParseRule(encounter.RuleCanonical(rule.Method, rule.Timeline)); err != nil {
		return Result{}, err
	}
	frames := MergeFrames(in.Frames, in.Ticks, in.TickRate)
	if len(frames) == 0 {
		return Result{}, nil
	}
	smokes := joinedSmokes(in.Smokes, in.Journals, in.HE)
	rounds := in.Rounds
	gated := smokeGate(occ, rounds, smokes)
	shots := append([]encounter.Shot(nil), in.Shots...)
	if err := checkEyeHeights(frames); err != nil {
		return Result{}, err
	}
	encs, st := encounter.Build(frames, shots, rounds, gated, 0, rule.Method)
	encs, kst := encounter.BuildKills(frames, in.Kills, rounds, gated, rule.Method, encs)
	st.Add(kst)
	st.EyeMissing = encounter.CountMissingEye(frames)
	wins, encs := encounter.BuildWindows(frames, encs)
	wins, encs = encounter.ApplyTimeline(wins, encs, rule.Timeline)
	return Result{Windows: windowRows(wins, encs, smokes), Stats: st}, nil
}

// MergeFrames replays the parse's frame and tick stream into the window
// builder's frames: every stored frame in order (a repeated tick is dropped, as
// the collector dropped it), and the counted tick samples of the frame at the
// same tick, by steam id: in-air, weapon and the horizontal speed (SampleSpeeds).
// A tick sample whose frame is absent, or whose player is not in the frame,
// changes nothing, exactly as before.
func MergeFrames(frames []asidecar.Frame, ticks []asidecar.TickFrame, tickRate float64) []encounter.Frame {
	speeds := SampleSpeeds(ticks, tickRate)
	out := make([]encounter.Frame, 0, len(frames))
	ti := 0
	haveTick := false
	var lastTick int32
	for _, fr := range frames {
		if !haveTick || fr.Tick != lastTick {
			f := encounter.Frame{Tick: int(fr.Tick), Players: make(map[uint64]encounter.Pos, len(fr.Players))}
			for _, p := range fr.Players {
				f.Players[p.SteamID] = encounter.Pos{
					X: float64(p.X), Y: float64(p.Y), Z: float64(p.Z),
					Duck: p.Duck, Side: p.Side, Yaw: float64(p.Yaw), Pitch: float64(p.Pitch),
					Eye: float64(p.EyeZ),
				}
			}
			out = append(out, f)
			lastTick, haveTick = fr.Tick, true
		}
		for ti < len(ticks) && ticks[ti].Tick < fr.Tick {
			ti++
		}
		if ti < len(ticks) && ticks[ti].Tick == fr.Tick {
			applyTick(&out[len(out)-1], ticks[ti], speeds[ti]) // stored ticks are unique: the writer dropped repeats
			ti++
		}
	}
	return out
}

// SampleSpeeds derives each counted sample's horizontal speed from the stored
// positions, indexed like ticks[i].Samples. A sample's speed is encounter.TickSpeed
// of its player's sample on the immediately preceding counted tick (the stream
// is in tick order and unique); nil when the player has no sample there or the
// rule's gates fail (round change, non-positive step, unknown rate).
func SampleSpeeds(ticks []asidecar.TickFrame, tickRate float64) [][]*float64 {
	out := make([][]*float64, len(ticks))
	for i, tf := range ticks {
		out[i] = make([]*float64, len(tf.Samples))
		if i == 0 {
			continue
		}
		prev := ticks[i-1]
		byKey := make(map[uint64]asidecar.TickSample, len(prev.Samples))
		for _, p := range prev.Samples {
			byKey[p.SteamID] = p
		}
		for k, s := range tf.Samples {
			p, ok := byKey[s.SteamID]
			if !ok {
				continue
			}
			if v, ok := encounter.TickSpeed(prev.Tick, prev.Round, p.X, p.Y, tf.Tick, tf.Round, s.X, s.Y, tickRate); ok {
				out[i][k] = &v
			}
		}
	}
	return out
}

// applyTick merges one counted tick's samples into the frame at its tick.
func applyTick(f *encounter.Frame, tf asidecar.TickFrame, speeds []*float64) {
	for k, s := range tf.Samples {
		pos, ok := f.Players[s.SteamID]
		if !ok {
			continue
		}
		pos.Air = s.InAir
		pos.Speed = speeds[k]
		pos.Weapon = s.Weapon
		f.Players[s.SteamID] = pos
	}
}

// joinedSmokes pairs each smoke volume with its reconstructed voxel timeline
// by (round, entity); an unjoined volume keeps the sphere fallback.
func joinedSmokes(smokes []encounter.SmokeVolume, journals []smokerule.SmokeVoxRecord, he []smokevox.Blast) []encounter.SmokeVolume {
	out := append([]encounter.SmokeVolume(nil), smokes...)
	if len(journals) == 0 {
		return out
	}
	recs := append([]smokerule.SmokeVoxRecord(nil), journals...)
	tls := smokerule.MaterializeSmokeVoxels(recs, he)
	for i := range out {
		if tl := tls[smokerule.SmokeVoxKey{Round: out[i].Round, Entity: out[i].Entity}]; tl != nil {
			out[i].Cells = tl
		}
	}
	return out
}

// smokeGate wraps the map/door occluder with the smoke model: a segment is
// blocked when geometry blocks it or a live smoke cloud covers it. The volumes'
// round is resolved from the tick (rounds are tick-disjoint in production).
func smokeGate(occ encounter.Occluder, rounds map[int]encounter.Range, smokes []encounter.SmokeVolume) encounter.Occluder {
	if len(smokes) == 0 {
		return occ
	}
	byRound := make(map[int][]encounter.SmokeVolume, len(smokes))
	for _, v := range smokes {
		byRound[v.Round] = append(byRound[v.Round], v)
	}
	spans := make([]roundSpan, 0, len(rounds))
	for r, rng := range rounds {
		spans = append(spans, roundSpan{round: r, start: rng.Start, end: rng.End})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	return func(tick int, a, b [3]float64) bool {
		if occ(tick, a, b) {
			return true
		}
		r, ok := roundOfTick(spans, tick)
		if !ok {
			return false // outside every round: no window can live here
		}
		return encounter.SmokedAt(r, tick, a, b, byRound[r])
	}
}

// roundSpan is one counted round's tick range, for the gate's tick→round lookup.
type roundSpan struct {
	round      int
	start, end int
}

// roundOfTick resolves tick to its round (ok=false when in no round).
func roundOfTick(spans []roundSpan, tick int) (int, bool) {
	for i := sort.Search(len(spans), func(k int) bool { return spans[k].start > tick }) - 1; i >= 0; i-- {
		if tick <= spans[i].end {
			return spans[i].round, true
		}
	}
	return 0, false
}

// windowRows converts built windows and encounters into the stored rows, with
// the smoke flag stamped per sample at build time.
func windowRows(wins []encounter.Window, encs []encounter.Encounter, smokes []encounter.SmokeVolume) []models.EncounterWindow {
	rows := make([]models.EncounterWindow, len(wins))
	for i, w := range wins {
		rows[i] = models.EncounterWindow{
			Round: w.Round, P1: strconv.FormatUint(w.P1, 10), P2: strconv.FormatUint(w.P2, 10),
			StartTick: w.Start, EndTick: w.End,
		}
		for _, sm := range w.Samples {
			rows[i].Samples = append(rows[i].Samples, models.WindowSample{
				Tick: sm.Tick, P1Eye: sm.P1Eye, P1World: sm.P1World, P2Eye: sm.P2Eye, P2World: sm.P2World,
				P1Air: sm.P1Air, P2Air: sm.P2Air, P1Speed: sm.P1Speed, P2Speed: sm.P2Speed,
				P1Weapon: sm.P1Weapon, P2Weapon: sm.P2Weapon,
				P1Pitch: sm.P1Pitch, P2Pitch: sm.P2Pitch,
				P1Yaw: sm.P1Yaw, P2Yaw: sm.P2Yaw,
				Smoked: encounter.SmokedAt(w.Round, sm.Tick, sm.P1Eye, sm.P2Eye, smokes),
			})
		}
	}
	for _, e := range encs {
		if e.Window < 0 || e.Window >= len(rows) {
			continue
		}
		rows[e.Window].Encounters = append(rows[e.Window].Encounters, models.Encounter{
			Shooter: strconv.FormatUint(e.Shooter, 10), Enemy: strconv.FormatUint(e.Enemy, 10),
			StartTick: e.Start, EndTick: e.End, SeedTick: e.Seed,
		})
	}
	return rows
}

// ErrNoEyeHeights is the build's refusal of a demo that records no eye height for any
// alive sample (a demo-format change, not a stale import: re-importing would not help).
var ErrNoEyeHeights = errors.New("this demo doesn't record eye heights, so its encounter windows can't be built")

// checkEyeHeights refuses a build whose alive samples all lack a recorded eye height. A
// partial gap is not refused: those samples take no part in the sight test (Stats.EyeMissing).
func checkEyeHeights(frames []encounter.Frame) error {
	total := 0
	for _, f := range frames {
		total += len(f.Players)
	}
	if total > 0 && encounter.CountMissingEye(frames) == total {
		return ErrNoEyeHeights
	}
	return nil
}
