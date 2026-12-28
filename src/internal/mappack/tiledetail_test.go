package mappack

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

// TestTileDetailKeysAndUnits pins the detail table: the export keys and their game units per px, and
// an unknown key reads as the default detail.
func TestTileDetailKeysAndUnits(t *testing.T) {
	want := map[string]float64{"fhd": 1.40, "qhd": 1.05, "uhd4k": 0.70, "uhd8k": 0.35}
	for key, upp := range want {
		if got := TileDetailUpp(key); got != upp {
			t.Errorf("TileDetailUpp(%q) = %v, want %v", key, got, upp)
		}
	}
	for _, key := range []string{"", "480p", "bogus"} {
		if got := NormalizeTileDetail(key); got != TileDetailDefault {
			t.Errorf("NormalizeTileDetail(%q) = %q, want %q", key, got, TileDetailDefault)
		}
	}
}

// TestWithTileDetailSetsTheOption pins that the option carries the detail to the extraction config,
// and that a zero detail weighs as the default.
func TestWithTileDetailSetsTheOption(t *testing.T) {
	var cfg extractConfig
	WithTileDetail("qhd")(&cfg)
	if cfg.tileUpp != 1.05 {
		t.Errorf("tileUpp = %v, want 1.05", cfg.tileUpp)
	}
	if got, want := TileWeight(0), TileWeight(TileDetailUpp(TileDetailDefault)); got != want {
		t.Errorf("TileWeight(0) = %d, want the default detail's weight %d", got, want)
	}
}

// TestTileWeightsFollowThePixels pins the progress shares: planning is the same at every detail,
// drawing grows with the pixels (the square of 1/upp), and the finest detail keeps the old total.
func TestTileWeightsFollowThePixels(t *testing.T) {
	planFine, drawFine := TileWeights(0.35)
	if planFine != tilePlanWeight || planFine+drawFine != mapPartTiles {
		t.Errorf("finest weights = %d+%d, want %d+%d", planFine, drawFine, tilePlanWeight, mapPartTiles-tilePlanWeight)
	}
	prev := 0
	for _, key := range []string{"fhd", "qhd", "uhd4k", "uhd8k"} {
		plan, draw := TileWeights(TileDetailUpp(key))
		if plan != tilePlanWeight {
			t.Errorf("%s planning = %d, want %d whatever the detail", key, plan, tilePlanWeight)
		}
		if draw < prev {
			t.Errorf("%s drawing %d is less than the coarser one %d", key, draw, prev)
		}
		prev = draw
	}
	// The fhd drawing is about a sixteenth of the finest (18 s against 270 s measured on dust2).
	if _, drawFHD := TileWeights(TileDetailUpp("fhd")); drawFHD < 15 || drawFHD > 19 {
		t.Errorf("fhd drawing = %d, want about 17", drawFHD)
	}
}

// detailLevel records the units per px its section is drawn at, then stops the step.
type detailLevel struct{ seen *[]float64 }

func (l detailLevel) WriteSet(ctx context.Context, dir string, upp float64, progress radartiles.Progress) (*radartiles.Index, error) {
	*l.seen = append(*l.seen, upp)
	return nil, errors.New("recorded")
}

// recordingTiles is a tile source of one section whose level is given.
type recordingTiles struct {
	secs  []string
	level tileLevel
}

func (r *recordingTiles) Sections() []string { return r.secs }
func (r *recordingTiles) Close()             {}
func (r *recordingTiles) Level(ctx context.Context, section string) (tileLevel, error) {
	return r.level, nil
}

// TestTileDetailReachesTheTileStep pins that the detail is the units per px the tile step opens its
// source with and draws every section at.
func TestTileDetailReachesTheTileStep(t *testing.T) {
	var opened, drawn []float64
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		opened = append(opened, upp)
		return &recordingTiles{secs: []string{"default"}, level: detailLevel{seen: &drawn}}, nil
	})
	note := extractMapTiles(context.Background(), "unused", "de_test", t.TempDir(), TileDetailUpp("uhd4k"), nil)
	if note == "" {
		t.Fatal("the recording level stops the step, so the note must name the failure")
	}
	if len(opened) != 1 || opened[0] != 0.70 || len(drawn) != 1 || drawn[0] != 0.70 {
		t.Errorf("opened at %v and drawn at %v, want both at 0.70", opened, drawn)
	}
}

// TestTileDetailNoteNamesOnlyAFinerExport pins the export note's rule: an export finer than the loaded
// detail names that detail; an equal or coarser export, or an SD or HD one, names nothing.
func TestTileDetailNoteNamesOnlyAFinerExport(t *testing.T) {
	loaded := TileDetailUpp("qhd")
	if TileDetailFiner("qhd", loaded) {
		t.Error("the same detail counts as finer")
	}
	if TileDetailFiner("fhd", loaded) {
		t.Error("a coarser export counts as finer")
	}
	if !TileDetailFiner("uhd8k", loaded) {
		t.Error("uhd8k is finer than the qhd tiles")
	}
	if TileDetailFiner("sd", loaded) || TileDetailFiner("hd", loaded) {
		t.Error("sd or hd counts as a finer detail")
	}
	if key, ok := TileDetailKeyOf(loaded); !ok || key != "qhd" {
		t.Errorf("TileDetailKeyOf(qhd) = %q %v", key, ok)
	}
}

// TestLaterSectionPlanningMovesTheDrawingBar pins the second level's planning inside the drawing step: its
// reports keep the drawing name and move the fraction through the start of the section's share, instead
// of being silenced (the bar sat still for up to a minute).
func TestLaterSectionPlanningMovesTheDrawingBar(t *testing.T) {
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		return &fakeTiles{secs: []string{"a", "b"}}, nil
	})
	type report struct {
		stage string
		frac  float64
	}
	var got []report
	ctx := withTileStages(context.Background(), func(stage string, frac float64, done, total int) {
		got = append(got, report{stage, frac})
	})
	if err := writeMapTiles(ctx, &fakeTiles{secs: []string{"a", "b"}}, t.TempDir(), testTileUpp, nil); err != nil {
		t.Fatal(err)
	}
	// Section b's share is [0.5, 1]; its planning (the fake reports 0.5) lands at 0.5 + 0.1 * 0.5 * 0.5.
	seen := false
	for _, r := range got {
		if r.stage == MapStepDrawing && r.frac > 0.5 && r.frac < 0.55 {
			seen = true
		}
	}
	if !seen {
		t.Errorf("no drawing report inside the later section's planning share: %+v", got)
	}
}

// TestOtherDetailIsNeverIncomplete pins that a map drawn at another detail is complete: the check that
// asks for a read (TilesComplete) does not count the detail, only the presence of the tiles.
func TestOtherDetailIsNeverIncomplete(t *testing.T) {
	mapDir := t.TempDir()
	sec := filepath.Join(mapDir, tilesDirName, "default")
	if err := os.MkdirAll(sec, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(radartiles.Index{Tile: radartiles.TileSize, Upp: TileDetailUpp("fhd"), Levels: 1})
	if err := os.WriteFile(filepath.Join(sec, "index.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if !TilesComplete(mapDir, []string{"default"}) {
		t.Error("tiles at another detail count as incomplete")
	}
	if !TileDetailDiffers(mapDir, TileDetailUpp("uhd8k")) {
		t.Error("the other detail is not seen as differing")
	}
}
