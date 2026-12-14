// Package floorlearn turns where players were standing into confirmed floors.
//
// A player standing (not airborne) on a map confirms the floor under their
// feet: among the floor file's columns whose centre lies within 24 units of
// the player in both x and y, the standable height nearest the feet with a
// vertical gap of at most 18 units is taken, and its floor is confirmed. A
// confirmed floor is recorded once as a spot (the column centre and the
// height), never as a floor id, because re-extraction renumbers floors.
//
// Everything here is an engine fact: the 8 samples a second, the 24-unit
// reach, the 18-unit step.
package floorlearn

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"

	"github.com/ChristianWSmith/spectra/internal/floors"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// floorFrameRate is the demo frame rate the scan's sample stride is taken
// from: the analysis sidecar stores one frame per demo frame, at 64 a second
// (the value is floorlearn's own; it does not import the replay sidecar).
const floorFrameRate = thresholds.FloorFrameRate

// FloorLearnVersion is the manual code version of the floor learning rule: which
// positions confirm a floor (Confirm, Confirmed, the spot rule). Bump it whenever that
// code changes; it is folded into ScanKey, so a bump rescans every match and republishes
// the replay analysis streams.
//
// PRE-RELEASE FREEZE (owner, 2026-12-14): frozen at 1 until the first release — NO
// contract version is ever bumped pre-release (developer data is disposable; wipe and
// re-import instead of declaring staleness). After 1.0, bump it whenever that code
// changes.
const FloorLearnVersion = 1

// scanParams are the learning parameters ScanKey folds in. defaultScanParams reads the
// registry constants; the parameters are a value so a test can move each one.
type scanParams struct {
	FrameRate, SamplesPerSecond, Reach, Step float64
}

func defaultScanParams() scanParams {
	return scanParams{
		FrameRate:        floorFrameRate,
		SamplesPerSecond: SamplesPerSecond,
		Reach:            Reach,
		Step:             Step,
	}
}

// ScanKey is the floor_scans key of a match scanned against the floor file with hash
// fileHash: the file hash folded with FloorLearnVersion and every learning parameter. A
// change to any of them makes a stored record mismatch, so the match is rescanned, and the
// replay analysis stream fingerprint carries the same key (library streamInputs).
func ScanKey(fileHash string) string {
	return scanKey(fileHash, defaultScanParams())
}

func scanKey(fileHash string, p scanParams) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "floor learn version %d\n", FloorLearnVersion)
	_, _ = fmt.Fprintf(h, "frame rate %v\n", p.FrameRate)
	_, _ = fmt.Fprintf(h, "samples per second %v\n", p.SamplesPerSecond)
	_, _ = fmt.Fprintf(h, "reach %v\n", p.Reach)
	_, _ = fmt.Fprintf(h, "step %v\n", p.Step)
	_, _ = fmt.Fprintf(h, "floor file %s\n", fileHash)
	return hex.EncodeToString(h.Sum(nil))
}

// Frame is one stored frame as floor learning reads it: the players alive at
// that frame, one entry per SteamID.
type Frame struct {
	Players []Player
}

// Player is one player's sample: feet position and whether they are airborne.
type Player struct {
	X, Y, Z float64
	Air     bool
}

const (
	// SamplesPerSecond is how often a position is judged (8 of the 64 frames
	// a second the sidecar stores).
	SamplesPerSecond = thresholds.FloorSamplesPerSecond
	// Reach is how far (world units, strictly) in x and in y a column centre
	// may be from the player's feet.
	Reach = thresholds.FloorReach
	// Step is the largest vertical gap between a height and the feet.
	Step = floors.StepHeight
)

// index addresses a floor file's columns by lattice coordinates.
type index struct {
	f    *floors.File
	cols map[[2]int32]int
}

func newIndex(f *floors.File) index {
	ix := index{f: f, cols: make(map[[2]int32]int, len(f.Columns))}
	for i, c := range f.Columns {
		ix.cols[[2]int32{c.GX, c.GY}] = i
	}
	return ix
}

// centre returns the world centre of lattice column (gx, gy).
func (ix index) centre(gx, gy int32) (float64, float64) {
	return float64(gx)*float64(ix.f.Cell) + float64(ix.f.OffX),
		float64(gy)*float64(ix.f.Cell) + float64(ix.f.OffY)
}

// nearest returns the standable height of column c nearest z whose gap is at
// most Step, as its index in the column (ok false when none is).
//
// A tie goes to the higher height (the column is scanned top down), so the
// choice is fixed by the file, never by map order.
func nearest(c *floors.Column, z float64) (int, bool) {
	best, bestGap := -1, math.Inf(1)
	for i := len(c.Heights) - 1; i >= 0; i-- {
		gap := math.Abs(float64(c.Heights[i])/100 - z)
		if gap <= Step && gap < bestGap {
			best, bestGap = i, gap
		}
	}
	return best, best >= 0
}

// resolve returns the floor a spot at column centre (x, y) and height z
// belongs to in the file: the column whose centre is exactly (x, y), then the
// nearest height within Step. ok is false when the spot no longer lands on a
// floor. A spot is a place; this is the only place a floor id is looked up.
func (ix index) resolve(x, y, z float64) (uint32, bool) {
	cell := float64(ix.f.Cell)
	gxf := (x - float64(ix.f.OffX)) / cell
	gyf := (y - float64(ix.f.OffY)) / cell
	if gxf != math.Trunc(gxf) || gyf != math.Trunc(gyf) {
		return 0, false
	}
	i, ok := ix.cols[[2]int32{int32(gxf), int32(gyf)}]
	if !ok {
		return 0, false
	}
	c := &ix.f.Columns[i]
	h, ok := nearest(c, z)
	if !ok {
		return 0, false
	}
	return c.Floors[h], true
}

// Confirmed returns the floors that the stored spots of one map confirm in f.
// Spots that no longer land on a floor are ignored.
func Confirmed(f *floors.File, spots []store.FloorSpot) map[uint32]bool {
	ix := newIndex(f)
	out := make(map[uint32]bool)
	for _, sp := range spots {
		if id, ok := ix.resolve(sp.X, sp.Y, sp.Z); ok {
			out[id] = true
		}
	}
	return out
}

// Confirm judges the samples in frames (absolute frame numbers first+k) and
// returns the spots of floors not yet in known, in the order they were first
// confirmed. known is updated in place, so a later call does not repeat a
// floor. stride is the number of frames per sample.
func Confirm(f *floors.File, known map[uint32]bool, mapName string, matchID int64,
	frames []Frame, first, stride int) []store.FloorSpot {
	if stride < 1 {
		stride = 1
	}
	ix := newIndex(f)
	cell := float64(f.Cell)
	var out []store.FloorSpot
	for k, fr := range frames {
		if (first+k)%stride != 0 {
			continue
		}
		for _, p := range fr.Players {
			if p.Air {
				continue
			}
			x, y, z := p.X, p.Y, p.Z
			bestGap := math.Inf(1)
			var bestX, bestY, bestZ float64
			var bestID uint32
			found := false
			// Columns whose centre is within Reach (strictly) of the feet.
			g0x := int32(math.Floor((x-Reach-float64(f.OffX))/cell)) - 1
			g1x := int32(math.Floor((x+Reach-float64(f.OffX))/cell)) + 1
			g0y := int32(math.Floor((y-Reach-float64(f.OffY))/cell)) - 1
			g1y := int32(math.Floor((y+Reach-float64(f.OffY))/cell)) + 1
			// Columns are judged x first, then y; a tie goes to the first.
			for gx := g0x; gx <= g1x; gx++ {
				for gy := g0y; gy <= g1y; gy++ {
					i, ok := ix.cols[[2]int32{gx, gy}]
					if !ok {
						continue
					}
					cx, cy := ix.centre(gx, gy)
					if !(math.Abs(cx-x) < Reach && math.Abs(cy-y) < Reach) {
						continue
					}
					c := &f.Columns[i]
					h, ok := nearest(c, z)
					if !ok {
						continue
					}
					gap := math.Abs(float64(c.Heights[h])/100 - z)
					if gap < bestGap {
						bestGap = gap
						bestX, bestY, bestZ = cx, cy, float64(c.Heights[h])/100
						bestID = c.Floors[h]
						found = true
					}
				}
			}
			if !found || known[bestID] {
				continue
			}
			known[bestID] = true
			out = append(out, store.FloorSpot{Map: mapName, X: bestX, Y: bestY, Z: bestZ, MatchID: matchID})
		}
	}
	return out
}
