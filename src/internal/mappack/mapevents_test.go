package mappack

import (
	"context"
	"testing"
)

// TestTileStagesReportDrawingBlocksAndNeverMoveBack pins the drawing stage a
// map job reports: the blocks of the section in progress, a whole-map
// fraction that never falls across the sections (the planning fraction is its own stage's), and planning never reported
// after drawing has started.
func TestTileStagesReportDrawingBlocksAndNeverMoveBack(t *testing.T) {
	type call struct {
		stage       string
		frac        float64
		done, total int
	}
	var calls []call
	ctx := withTileStages(context.Background(), func(stage string, frac float64, done, total int) {
		calls = append(calls, call{stage, frac, done, total})
	})
	src := &fakeTiles{secs: []string{"default", "lower", "upper2"}}
	if err := writeMapTiles(ctx, src, t.TempDir(), testTileUpp, nil); err != nil {
		t.Fatal(err)
	}
	drawing := false
	lastFrac := -1.0
	sawBlocks := false
	for _, c := range calls {
		switch c.stage {
		case MapStepPlanning:
			if drawing {
				t.Fatalf("planning reported after drawing started: %+v", calls)
			}
		case MapStepDrawing:
			drawing = true
			if c.total > 0 {
				sawBlocks = true
			}
		default:
			t.Fatalf("unexpected stage %q", c.stage)
		}
		// The planning fraction and the drawing fraction are different scales
		// (planning is its own stage); only the drawing fraction must not fall.
		if c.stage == MapStepDrawing {
			if c.frac < lastFrac {
				t.Fatalf("drawing fraction fell: %v after %v", c.frac, lastFrac)
			}
			lastFrac = c.frac
		}
	}
	if !drawing || !sawBlocks {
		t.Fatalf("no drawing blocks reported: %+v", calls)
	}
}

// TestMapPartWeightsCoverEveryPart pins that every step belongs to a part and
// every part has a weight.
func TestMapPartWeightsCoverEveryPart(t *testing.T) {
	for _, step := range []string{MapStepPack, MapStepGeometry, MapStepFloors, MapStepPlanning, MapStepDrawing} {
		if MapPartOf(step) == "" {
			t.Errorf("step %q has no part", step)
		}
	}
	for _, part := range []string{MapPartPack, MapPartGeometry, MapPartFloors, MapPartTiles} {
		if MapPartWeightAt(part, TileDetailUpp(TileDetailDefault)) <= 0 {
			t.Errorf("part %q has no weight", part)
		}
	}
}
