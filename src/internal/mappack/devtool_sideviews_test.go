package mappack

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/elevzone"
	"github.com/ChristianWSmith/spectra/internal/source2"
)

// plate is a flat up-facing rectangle at z — the side-view dump's fixture
// (mirrors elevzone's test plate: two triangles, zero thickness).
func plate(x0, y0, x1, y1, z float32) source2.Mesh {
	v := []source2.Vec3{{x0, y0, z}, {x1, y0, z}, {x1, y1, z}, {x0, y1, z}}
	return source2.Mesh{
		Min:       source2.Vec3{x0, y0, z},
		Max:       source2.Vec3{x1, y1, z},
		Vertices:  v,
		Triangles: []source2.Triangle{{0, 1, 2}, {0, 2, 3}},
	}
}

// buildSideViewDump's contract: one dump cell per flagged cell, the raw
// surface stack and hull flags aligned with each other, the cluster levels
// and pairs verbatim from Ambiguity, a standability verdict per level, and
// the hand reference boxes passed through for the plots' z-extents.
func TestBuildSideViewDumpContract(t *testing.T) {
	// Stacked floors over cells gx,gy ∈ [0,3] + a floor under a ceiling
	// plate over cells gx,gy ∈ [8,11] (the no-clearance level).
	in := elevzone.Input{Meshes: []source2.Mesh{
		plate(0, 0, 64, 64, 0),
		plate(0, 0, 64, 64, 300),
		plate(128, 128, 192, 192, 0),
		plate(128, 128, 192, 192, 40), // low ceiling: the no-clearance level
		plate(128, 128, 192, 192, 300),
	}}
	a, _, err := elevzone.March(in, nil)
	if err != nil {
		t.Fatalf("March: %v", err)
	}
	cells, _ := a.Ambiguity(elevzone.DefaultGap, nil)
	if len(cells) == 0 {
		t.Fatal("fixture drift: no flagged cells")
	}
	hand := []packRegion{{X: 0, Y: 0, W: 64, H: 64, ReferenceZ: 150, Above: 142, Below: 142}}
	d := buildSideViewDump("de_fixture", elevzone.DefaultGap, 100, 100, hand, a, cells)

	if d.Map != "de_fixture" || d.Gap != elevzone.DefaultGap || d.CellSize != elevzone.CellSize {
		t.Errorf("header = %+v", d)
	}
	if len(d.Hand) != 1 || d.Hand[0].ReferenceZ != 150 {
		t.Errorf("hand = %+v, want the passed-through box", d.Hand)
	}
	if len(d.Cells) != len(cells) {
		t.Fatalf("dump cells = %d, want %d (one per flagged cell)", len(d.Cells), len(cells))
	}
	var sawOpen, sawBlocked bool
	for i, c := range d.Cells {
		if c.GX != cells[i].GX || c.GY != cells[i].GY || len(c.Levels) != len(cells[i].Z) {
			t.Fatalf("cell %d: %+v, want cluster levels verbatim", i, cells[i])
		}
		if len(c.Z) != len(c.Hull) {
			t.Errorf("cell %d: %d surfaces but %d hull flags", i, len(c.Z), len(c.Hull))
		}
		if len(c.Stand) != len(c.Levels) {
			t.Errorf("cell %d: %d standability verdicts, want %d (one per level)",
				i, len(c.Stand), len(c.Levels))
		}
		if c.X != (float64(c.GX)+0.5)*elevzone.CellSize ||
			c.Y != (float64(c.GY)+0.5)*elevzone.CellSize {
			t.Errorf("cell %d: centre (%g,%g) not on the cell lattice", i, c.X, c.Y)
		}
		// The stacked plates are open (both standable); the second area's
		// 0/40 plates chain into one cluster (Δ40 ≤ gap) whose mean z=20
		// sits inside the ceiling plate — no crouch clearance there.
		for j, z := range c.Levels {
			switch {
			case c.X < 96:
				if z != 0 && z != 300 {
					t.Errorf("cell %d: unexpected level %d", i, z)
					continue
				}
				if !c.Stand[j] {
					t.Errorf("cell %d level %d (z=%d): not standable, want open floor", i, j, z)
				}
				sawOpen = true
			case z == 300:
				if !c.Stand[j] {
					t.Errorf("cell %d level %d (z=300): not standable, want open upper plate", i, j)
				}
			case z == 20:
				if c.Stand[j] {
					t.Errorf("cell %d level %d (z=20 under ceiling): standable, want no clearance", i, j)
				}
				sawBlocked = true
			}
		}
	}
	if !sawOpen || !sawBlocked {
		t.Errorf("fixture drift: sawOpen=%v sawBlocked=%v (both levels must appear)", sawOpen, sawBlocked)
	}
}
