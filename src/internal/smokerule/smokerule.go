// Package smokerule is the smoke cell rule: it turns one match's raw smoke
// observations into the resolved voxel timelines the encounter build stamps
// visibility against and the replay draws. The import records what the demo
// showed (per-generation journal bytes and origins, lifecycle events); this
// package pairs them, decodes the journals, applies growth and the HE carve.
//
// Pure: no parser, no database. The import's capture sampler
// (extract/smokevox.go) builds the raw Generation and Lifecycle values and
// stores them; the encounter build (encbuild) calls Pair and
// MaterializeSmokeVoxels on the stored journals.
package smokerule

import (
	"sort"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/smokevox"
)

// SmokeVoxRecord is one smoke generation's captured journal: the stored
// round it lived in, its entity id, the detonation tick and position
// (world = det + (cell − 15.5)·20 per axis, 20 u cells — the mapping
// pinned on golden), the expiry tick (0 when the demo never sent
// SmokeExpired for it), the log bytes verbatim (m_VoxelFrameData walked
// exactly to m_nVoxelFrameDataSize), and — materialized by
// MaterializeSmokeVoxels — the resolved cell delta stream analysis
// publishes (analysis.json) so the replay draws the SAME cells visibility
// stamped against.
type SmokeVoxRecord struct {
	Entity  int
	Round   int
	DetTick int
	ExpTick int
	DetX    float64
	DetY    float64
	DetZ    float64
	Log     []byte
	// Cells is the resolved +cell/−cell delta stream (smokevox.Delta,
	// ticks ascending). nil when the journal did not decode.
	Cells []smokevox.Delta
}

// SmokeVoxKey joins a captured journal to its window-build volume: the
// stored round plus the projectile entity id — the SAME key the replay's
// journal map uses (smokeVoxKey(round, entity) in smokevoxels.js).
type SmokeVoxKey struct {
	Round, Entity int
}

// Generation is one smoke generation's raw observation, as the parser saw
// it: the stored round, entity id, the first and last observable ticks, the
// final m_VoxelFrameData bytes (Buf) and the walked size (Size), and the last
// origin seen while observable (the detonation-position fallback).
type Generation struct {
	Entity     int
	Round      int
	FirstTick  int
	LastTick   int
	Size       int64
	Buf        []byte
	LastX      float64
	LastY      float64
	LastZ      float64
	HaveOrigin bool
}

// Lifecycle is one raw SmokeStart or SmokeExpired event: the entity id, the
// tick, and for a start the projectile's detonation position when it carried one.
type Lifecycle struct {
	Entity  int
	Tick    int
	X, Y, Z float64
	HasPos  bool
}

// RuleVersion is the smoke rule's version: bump it when Pair or the cell
// reconstruction's output changes for the same facts. The replay stream's
// fingerprint folds it in (library streamInputs.SmokeRule).
//
// PRE-RELEASE FREEZE (owner, 2026-12-14): frozen at 1 until the first release — NO
// contract version is ever bumped pre-release (developer data is disposable; wipe and
// re-import instead of declaring staleness). After 1.0, bump it when Pair or the cell
// reconstruction's output changes for the same facts.
const RuleVersion = 1

// Facts is one match's raw smoke facts as the parser saw them: every
// generation (in creation order) and every SmokeStart and SmokeExpired event
// (in event order). The import stores these; Pair applies the pairing in
// analysis (encbuild).
type Facts struct {
	Gens []Generation
	Dets []Lifecycle
	Exps []Lifecycle
}

// Pair pairs every generation with its lifecycle events and returns the
// journal batch, deterministically ordered (round, entity, detonation tick).
// A generation with no log bytes, or with no detonation position anywhere
// (event origin or observable origin), is dropped: the replay cannot place
// cells without them, and guessing is forbidden.
func Pair(gens []Generation, dets, exps []Lifecycle) []SmokeVoxRecord {
	out := make([]SmokeVoxRecord, 0, len(gens))
	for _, g := range gens {
		if g.Size <= 0 || int64(len(g.Buf)) < g.Size {
			continue // never observed a log frame
		}
		det := NearestLifecycle(dets, g, -64, 0)
		rec := SmokeVoxRecord{
			Entity:  g.Entity,
			Round:   g.Round,
			DetTick: det.Tick,
			DetX:    det.X,
			DetY:    det.Y,
			DetZ:    det.Z,
			Log:     append([]byte(nil), g.Buf[:g.Size]...),
		}
		if det.Tick == 0 {
			// No SmokeStart inside the window: the log's first frame is
			// pinned to detonation +[0..4] ticks on golden, so the first
			// observable tick IS the detonation for pairing purposes.
			rec.DetTick = g.FirstTick
		}
		if !det.HasPos {
			if !g.HaveOrigin {
				continue // no honest position: never a guessed one
			}
			rec.DetX, rec.DetY, rec.DetZ = g.LastX, g.LastY, g.LastZ
		}
		if exp := NearestLifecycle(exps, g, 0, 64); exp.Tick != 0 {
			rec.ExpTick = exp.Tick
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Round != out[j].Round {
			return out[i].Round < out[j].Round
		}
		if out[i].Entity != out[j].Entity {
			return out[i].Entity < out[j].Entity
		}
		return out[i].DetTick < out[j].DetTick
	})
	return out
}

// NearestLifecycle pairs a generation with the lifecycle event of the same
// entity id inside the tick window [g.FirstTick+lo, g.LastTick+hi], preferring
// the closest to the generation's start (the format probe's nearestSmokeRec
// rule). Returns a zero-valued event when nothing pairs.
func NearestLifecycle(recs []Lifecycle, g Generation, lo, hi int) Lifecycle {
	best, bestD := Lifecycle{}, int(^uint(0)>>1)
	for _, r := range recs {
		if r.Entity != g.Entity || r.Tick < 0 {
			continue
		}
		if r.Tick < g.FirstTick+lo || r.Tick > g.LastTick+hi {
			continue
		}
		d := r.Tick - g.FirstTick
		if d < 0 {
			d = -d
		}
		if d < bestD {
			best, bestD = r, d
		}
	}
	return best
}

// MaterializeSmokeVoxels runs the canonical reconstruction (internal/smokevox)
// over every journal: decode → growth → HE carve, once, after the match's
// detonation rows exist. Each record gains its resolved cell delta stream, and
// the returned map gives the window stamping the SAME timelines (visibility
// and the replay's voxel propagation are one truth). A journal that does not
// decode keeps Cells nil: absence is ordinary, never a guess.
func MaterializeSmokeVoxels(recs []SmokeVoxRecord, blasts []smokevox.Blast) map[SmokeVoxKey]*smokevox.Timeline {
	out := make(map[SmokeVoxKey]*smokevox.Timeline, len(recs))
	for i := range recs {
		r := &recs[i]
		frames, err := smokevox.DecodeLog(r.Log)
		if err != nil || len(frames) == 0 {
			continue
		}
		tl := smokevox.Reconstruct(frames, r.DetTick)
		if tl == nil {
			continue
		}
		tl.Det = [3]float64{r.DetX, r.DetY, r.DetZ}
		tl.ExpTick = r.ExpTick
		tl.ApplyBlasts(blasts)
		r.Cells = tl.Deltas()
		out[SmokeVoxKey{Round: r.Round, Entity: r.Entity}] = tl
	}
	return out
}

// HEBlasts is the carve's input: the match's HE detonation rows only (HE
// `grenadeBlast` rows, C4 excluded v1). A row with no position cannot place a
// carve sphere: skipped, never a guessed origin.
func HEBlasts(events []models.Event) []smokevox.Blast {
	var out []smokevox.Blast
	for _, e := range events {
		if e.Kind != models.EventGrenade || models.UtilityWeaponKind(e.Weapon) != "he" {
			continue
		}
		if e.PosX == nil || e.PosY == nil || e.PosZ == nil {
			continue
		}
		out = append(out, smokevox.Blast{Tick: e.Tick, X: *e.PosX, Y: *e.PosY, Z: *e.PosZ})
	}
	return out
}
