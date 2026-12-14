package floorlearn

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/floors"
)

// deckFile is a floor file of one flat deck: a row of columns along x, all on
// floor 0 at height z (hundredths), with lattice offsets at the engine's 8.
func deckFile(cols int, z int32) *floors.File {
	f := &floors.File{Cell: 16, OffX: 8, OffY: 8, Floors: 1}
	for gx := 0; gx < cols; gx++ {
		f.Columns = append(f.Columns, floors.Column{GX: int32(gx), GY: 0, Heights: []int32{z}, Floors: []uint32{0}})
	}
	return f
}

// standing is one frame with one player standing at (x, y, z).
func standing(x, y, z float64) Frame {
	return Frame{Players: []Player{{X: x, Y: y, Z: z}}}
}

// One footstep confirms the whole floor: a later footstep on another column of
// the same floor adds no spot.
func TestOneFootstepConfirmsWholeFloor(t *testing.T) {
	f := deckFile(10, 0)
	known := map[uint32]bool{}
	spots := Confirm(f, known, "de_test", 1, []Frame{standing(40, 8, 0)}, 0, 1)
	if len(spots) != 1 {
		t.Fatalf("first footstep spots = %d, want 1", len(spots))
	}
	if !known[0] {
		t.Fatal("floor 0 not confirmed after a footstep on it")
	}
	again := Confirm(f, known, "de_test", 1, []Frame{standing(120, 8, 0)}, 0, 1)
	if len(again) != 0 {
		t.Fatalf("footstep on an already confirmed floor added %d spots", len(again))
	}
}

// A height the feet are too far from (more than Step) confirms nothing, and an
// airborne player confirms nothing.
func TestOnlyStandingNearAHeightConfirms(t *testing.T) {
	f := deckFile(4, 0)
	known := map[uint32]bool{}
	airborne := Frame{Players: []Player{{X: 8, Y: 8, Z: 0, Air: true}}}
	if got := Confirm(f, known, "m", 1, []Frame{airborne}, 0, 1); len(got) != 0 {
		t.Fatalf("airborne sample confirmed %d spots", len(got))
	}
	tooHigh := standing(8, 8, 40) // 40 units above the deck: no standable height within 18
	if got := Confirm(f, known, "m", 1, []Frame{tooHigh}, 0, 1); len(got) != 0 {
		t.Fatalf("sample 40 units off the deck confirmed %d spots", len(got))
	}
}

// Columns count only when strictly within 24 units in both x and y.
func TestReachIsStrict(t *testing.T) {
	f := deckFile(3, 0) // centres at x = 8, 24, 40
	known := map[uint32]bool{}
	// x = 32: the column centred 8 is exactly 24 away, so it is out of reach
	// (it would otherwise win, being first in order and at the same height).
	got := Confirm(f, known, "m", 1, []Frame{standing(32, 8, 0)}, 0, 1)
	if len(got) != 1 || got[0].X != 24 {
		t.Fatalf("spots = %+v, want one at the column centred 24", got)
	}
}

// Only sample frames (every stride-th absolute frame) are judged.
func TestOnlySampleFramesCount(t *testing.T) {
	f := deckFile(2, 0)
	known := map[uint32]bool{}
	frames := []Frame{standing(8, 8, 0), standing(8, 8, 0)} // absolute frames 1 and 2
	if got := Confirm(f, known, "m", 1, frames, 1, 8); len(got) != 0 {
		t.Fatalf("off-stride frames confirmed %d spots", len(got))
	}
	frames = []Frame{standing(8, 8, 0)} // absolute frame 8
	if got := Confirm(f, known, "m", 1, frames, 8, 8); len(got) != 1 {
		t.Fatalf("on-stride frame confirmed %d spots, want 1", len(got))
	}
}

// Stored spots resolve against the current file by their column and height.
func TestResolveFollowsRenumberedFloors(t *testing.T) {
	f := deckFile(3, 0)
	if id, ok := newIndex(f).resolve(24, 8, 0); !ok || id != 0 {
		t.Fatalf("resolve = %d,%v, want 0,true", id, ok)
	}
	// Re-extraction numbered the same deck as floor 5 of 6.
	g := deckFile(3, 0)
	for i := range g.Columns {
		g.Columns[i].Floors[0] = 5
	}
	g.Floors = 6
	if id, ok := newIndex(g).resolve(24, 8, 0); !ok || id != 5 {
		t.Fatalf("resolve after renumbering = %d,%v, want 5,true", id, ok)
	}
	// A spot whose column is gone, or whose height is no longer standable, is
	// not on a floor: it resolves to nothing (and is ignored, not an error).
	if _, ok := newIndex(f).resolve(24, 8, 40); ok {
		t.Fatal("a spot 40 units off every height still resolved")
	}
	if _, ok := newIndex(f).resolve(200, 8, 0); ok {
		t.Fatal("a spot with no column still resolved")
	}
	if _, ok := newIndex(f).resolve(25, 8, 0); ok {
		t.Fatal("a spot off the lattice centre still resolved")
	}
}

// TestScanKeyMovesWithEachInput: the floor_scans key moves when the floor file or any
// learning parameter moves, so a change rescans the matches it stamped. (The version
// is a const; the replay stream test pins that the key reaches its fingerprint.)
func TestScanKeyMovesWithEachInput(t *testing.T) {
	base := defaultScanParams()
	want := scanKey("file", base)
	if got := ScanKey("file"); got != want {
		t.Fatalf("ScanKey = %s, want the default-parameter key %s", got, want)
	}
	moves := map[string]func(p *scanParams){
		"frame rate":         func(p *scanParams) { p.FrameRate++ },
		"samples per second": func(p *scanParams) { p.SamplesPerSecond++ },
		"reach":              func(p *scanParams) { p.Reach++ },
		"step":               func(p *scanParams) { p.Step++ },
	}
	for name, mv := range moves {
		p := base
		mv(&p)
		if scanKey("file", p) == want {
			t.Errorf("%s does not move the scan key", name)
		}
	}
	if scanKey("file2", base) == want {
		t.Error("the floor file hash does not move the scan key")
	}
}
