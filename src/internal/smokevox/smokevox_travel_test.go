package smokevox

import (
	"sort"
	"testing"
)

// legacyFlood is the pre-travel-budget growth, kept as the reference the
// open-smoke identity is pinned against: a 6-neighbour flood per frame
// over the in-bounds (≤144 u horizontal disc × seed z-envelope) cells that
// no rejection blocks. It returns the births per frame ordinal.
func legacyFlood(frames []Frame) []Step {
	seedFrame := -1
	for i, f := range frames {
		if len(f.Cells) > 0 {
			seedFrame = i
			break
		}
	}
	if seedFrame < 0 {
		return nil
	}
	var blocked [voxBits / 64]uint64
	for _, f := range frames {
		for _, r := range f.Rejs {
			for b := 0; b < 64; b++ {
				if r.Mask&(1<<b) != 0 {
					set(blocked[:], Cell(r.Word*64+b))
				}
			}
		}
	}
	seedZLo, seedZHi := Dim-1, 0
	for _, c := range frames[seedFrame].Cells {
		blocked[c/64] &^= 1 << (c % 64)
		_, _, z := Decode(c)
		if z < seedZLo {
			seedZLo = z
		}
		if z > seedZHi {
			seedZHi = z
		}
	}
	var filled [voxBits / 64]uint64
	var out []Step
	seeded := false
	for _, f := range frames {
		if !seeded {
			if len(f.Cells) == 0 {
				continue
			}
			var added []Cell
			for _, c := range frames[seedFrame].Cells {
				if !has(filled[:], c) {
					set(filled[:], c)
					added = append(added, c)
				}
			}
			seeded = true
			out = append(out, Step{Tick: f.Ord, Cells: added})
			continue
		}
		if f.Stop {
			break
		}
		var layer []Cell
		for idx := 0; idx < voxBits; idx++ {
			if !has(filled[:], Cell(idx)) {
				continue
			}
			x, y, z := Decode(Cell(idx))
			for _, n := range neighbors(x, y, z) {
				nc := Morton(n[0], n[1], n[2])
				if has(filled[:], nc) || has(blocked[:], nc) || !inBounds(n[0], n[1], n[2], seedZLo, seedZHi) {
					continue
				}
				layer = append(layer, nc)
			}
		}
		if len(layer) == 0 {
			break
		}
		var added []Cell
		for _, nc := range layer {
			if !has(filled[:], nc) {
				set(filled[:], nc)
				added = append(added, nc)
			}
		}
		if len(added) > 0 {
			out = append(out, Step{Tick: f.Ord, Cells: added})
		}
	}
	return out
}

// cumulative returns the sorted cell set after every step of a flood
// reference (ordinal → set), for comparing with a Timeline's CellsAt.
func cumulative(steps []Step) map[int][]Cell {
	out := map[int][]Cell{}
	var acc []Cell
	for _, s := range steps {
		acc = append(acc, s.Cells...)
		sorted := append([]Cell(nil), acc...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
		out[s.Tick] = sorted
	}
	return out
}

// travelFrames builds a journal: frame 0 carries the seed cells, frame 1
// the rejections (the wall), the last frame stops seeding. Grid coordinates.
func travelFrames(seed, blockedCells [][3]int, n int) []Frame {
	frames := []Frame{{Ord: 0}}
	for _, c := range seed {
		frames[0].Cells = append(frames[0].Cells, Morton(c[0], c[1], c[2]))
	}
	frames = append(frames, Frame{Ord: 1, Rejs: rejsOf(blockedCells)})
	for ord := 2; ord < n; ord++ {
		frames = append(frames, Frame{Ord: ord, Stop: ord == n-1})
	}
	return frames
}

// rejsOf groups rejected grid cells into rejection words.
func rejsOf(cells [][3]int) []Rej {
	byWord := map[int]uint64{}
	for _, c := range cells {
		m := Morton(c[0], c[1], c[2])
		byWord[int(m)/64] |= 1 << (uint(m) % 64)
	}
	var out []Rej
	for w, m := range byWord {
		out = append(out, Rej{Word: w, Mask: m})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Word < out[j].Word })
	return out
}

// wallCells is a one-cell-thick sheet at x = plane, y in [yLo, yHi], over
// every height (full height in any z-envelope).
func wallCells(plane, yLo, yHi int) [][3]int {
	var out [][3]int
	for y := yLo; y <= yHi; y++ {
		for z := 0; z < Dim; z++ {
			out = append(out, [3]int{plane, y, z})
		}
	}
	return out
}

// floorSeed is a small cloud (four layers, z 10..13) just off the
// detonation's centre line, on the detonation's side of the wall.
func floorSeed() [][3]int {
	var out [][3]int
	for z := 10; z <= 13; z++ {
		out = append(out, [3]int{15, 15, z}, [3]int{16, 15, z}, [3]int{15, 16, z}, [3]int{16, 16, z})
	}
	return out
}

// behindWall reports how many of the centre-line cells just beyond a wall
// (x = behind..behind+1, y = 15..16, every z of the seed envelope) are
// filled at the journal's end.
func behindWall(filled map[Cell]bool, behind int) int {
	n := 0
	for x := behind; x <= behind+1; x++ {
		for y := 15; y <= 16; y++ {
			for z := 10; z <= 13; z++ {
				if filled[Morton(x, y, z)] {
					n++
				}
			}
		}
	}
	return n
}

// finalCells is the timeline's cell set after the whole journal (growth is
// static once it stops).
func finalCells(frames []Frame) map[Cell]bool {
	tl := Reconstruct(frames, 0)
	out := map[Cell]bool{}
	if tl == nil {
		return out
	}
	for _, c := range tl.CellsAt(FrameTicks * len(frames)) {
		out[c] = true
	}
	return out
}

// TestTravelOpenSmokeUnchanged: with no rejection the travel budget is the
// old horizontal disc, so the cell set at every frame is exactly the old
// flood's — including a seed outside the disc and a seed off-centre.
func TestTravelOpenSmokeUnchanged(t *testing.T) {
	seed := append(floorSeed(), [3]int{30, 2, 14}, [3]int{20, 25, 18})
	frames := travelFrames(seed, nil, 60)
	tl := Reconstruct(frames, 1000)
	if tl == nil {
		t.Fatal("Reconstruct nil")
	}
	want := cumulative(legacyFlood(frames))
	for ord := range frames {
		tick := 1000 + FrameTicks*ord
		got := tl.CellsAt(tick)
		exp := want[ord]
		// the reference keys births by ordinal; carry the last set forward
		for o := ord; o >= 0 && exp == nil; o-- {
			exp = want[o]
		}
		if len(got) != len(exp) {
			t.Fatalf("frame %d: %d cells, legacy %d", ord, len(got), len(exp))
		}
		for i := range got {
			if got[i] != exp[i] {
				t.Fatalf("frame %d: cell %d differs (%d vs legacy %d)", ord, i, got[i], exp[i])
			}
		}
	}
}

// TestTravelWallShadowNotWrapped: the owner's case. A razor-thin wall (one
// cell thick) at the detonation's standoff, short enough that the old flood
// wraps round its ends. The centre-line cells directly behind it stay
// empty under the travel budget, and the old rule fills them (the wall is
// a real wrap, not a no-op).
func TestTravelWallShadowNotWrapped(t *testing.T) {
	seed := floorSeed()
	wall := wallCells(18, 13, 18) // half-length 3 cells about y = 15.5
	frames := travelFrames(seed, wall, 120)

	oldFilled := map[Cell]bool{}
	for _, st := range legacyFlood(frames) {
		for _, c := range st.Cells {
			oldFilled[c] = true
		}
	}
	newFilled := finalCells(frames)
	if n := behindWall(oldFilled, 19); n == 0 {
		t.Fatalf("old rule fills no cell behind the wall — the wall does not exercise the wrap")
	}
	if n := behindWall(newFilled, 19); n != 0 {
		t.Errorf("%d centre-line cells behind the wall filled under the travel budget", n)
	}
}

// TestTravelFullChordWallShadow: the chord spanning the whole disc: no
// cell behind it may fill (there is no way round inside the disc).
func TestTravelFullChordWallShadow(t *testing.T) {
	frames := travelFrames(floorSeed(), wallCells(18, 0, Dim-1), 120)
	if n := behindWall(finalCells(frames), 19); n != 0 {
		t.Errorf("%d cells behind a full-chord wall filled", n)
	}
}

// TestTravelDoorwayStraightThrough: a doorway (a two-cell gap on the
// centre line) in a full-chord wall — smoke goes straight through it: the
// cells directly behind the gap fill.
func TestTravelDoorwayStraightThrough(t *testing.T) {
	var wall [][3]int
	for _, c := range wallCells(18, 0, Dim-1) {
		if c[1] == 15 || c[1] == 16 {
			continue // the doorway
		}
		wall = append(wall, c)
	}
	filled := finalCells(travelFrames(floorSeed(), wall, 120))
	for x := 19; x <= 20; x++ {
		for y := 15; y <= 16; y++ {
			if !filled[Morton(x, y, 11)] {
				t.Errorf("cell (%d,%d,11) behind the doorway did not fill", x, y)
			}
		}
	}
}

// TestTravelSpreadsRoundCorner: a short wall (half-length 3 cells) — the
// cell one step past its end, behind the wall's plane, is a corner cell
// with a small detour, so smoke bends round it.
func TestTravelSpreadsRoundCorner(t *testing.T) {
	wall := wallCells(18, 13, 18)
	filled := finalCells(travelFrames(floorSeed(), wall, 120))
	if !filled[Morton(19, 12, 11)] {
		t.Error("the corner cell (19,12,11) past the wall's end did not fill: smoke must bend a little round a corner")
	}
}
