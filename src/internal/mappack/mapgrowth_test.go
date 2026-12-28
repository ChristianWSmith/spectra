package mappack

import (
	"context"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

// TestLastSectionGrowthReportsAtItsFirstBlock pins the growth report of a
// map job with two tile sections: the report comes once, at the FIRST drawn
// block of the LAST section (its buffers are allocated with that block), so
// the first section's blocks come before it and the rest of the last section after.
func TestLastSectionGrowthReportsAtItsFirstBlock(t *testing.T) {
	var events []string
	ctx := withLastGrown(withTileStages(context.Background(), func(stage string, frac float64, done, total int) {
		// A drawn block reports its total; the later section's planning, inside the drawing step, does not.
		if stage == MapStepDrawing && total > 0 {
			events = append(events, "draw")
		}
	}), func() { events = append(events, "planned-last") })
	src := &fakeTiles{secs: []string{"default", "lower"}}
	if err := writeMapTiles(ctx, src, t.TempDir(), testTileUpp, nil); err != nil {
		t.Fatal(err)
	}
	// fakeLevel reports three drawing blocks per section.
	want := []string{"draw", "draw", "draw", "planned-last", "draw", "draw", "draw"}
	if len(events) != len(want) {
		t.Fatalf("events = %v, want %v", events, want)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Fatalf("events = %v, want %v", events, want)
		}
	}
}

// TestTileFailureNeverReportsGrowth: a tile section that fails to plan
// never reaches the growth report, so the job's release is what clears it.
func TestTileFailureNeverReportsGrowth(t *testing.T) {
	reported := false
	ctx := withLastGrown(context.Background(), func() { reported = true })
	src := &fakeTiles{secs: []string{"default", "lower"}, failAt: "lower"}
	if err := writeMapTiles(ctx, src, t.TempDir(), testTileUpp, nil); err == nil {
		t.Fatal("a failed section must fail the tiles")
	}
	if reported {
		t.Fatal("the growth report fired for a section that failed to plan")
	}
}

// TestDoneGrowingUnblocksNextHeavyJob: the map job's single report opens the
// growing slot, so a waiting map job starts while the reporter still holds its token.
func TestDoneGrowingUnblocksNextHeavyJob(t *testing.T) {
	b := budget.New(4)
	first := heavyNamed(b, HeavyKindMapDrawing, "")
	next := make(chan *budget.Heavy, 1)
	go func() { next <- heavyNamed(b, HeavyKindMapDrawing, "") }()
	select {
	case <-next:
		t.Fatal("a second map job started before the first reported growth")
	case <-time.After(100 * time.Millisecond):
	}
	doneGrowing(first)
	select {
	case h := <-next:
		if h == nil {
			t.Fatal("the waiting map job got no token")
		}
		h.Release()
	case <-time.After(arriveTimeout):
		t.Fatal("the waiting map job did not start after the report")
	}
	first.Release()
	doneGrowing(nil) // an unbudgeted job reports nothing and must not panic
}

// noBlockLevel is a level that draws no block at all: its section reports
// its growth after WriteSet.
type noBlockLevel struct{}

func (noBlockLevel) WriteSet(ctx context.Context, dir string, upp float64, progress radartiles.Progress) (*radartiles.Index, error) {
	return &radartiles.Index{Tile: radartiles.TileSize, Levels: 1}, nil
}

type noBlockTiles struct{}

func (noBlockTiles) Sections() []string { return []string{"default"} }
func (noBlockTiles) Close()             {}
func (noBlockTiles) Level(ctx context.Context, section string) (tileLevel, error) {
	return noBlockLevel{}, nil
}

// TestSectionWithoutBlocksReportsAfterItsWriteSet: a last section with no
// drawn block still reports its growth, once, after its WriteSet.
func TestSectionWithoutBlocksReportsAfterItsWriteSet(t *testing.T) {
	reports := 0
	ctx := withLastGrown(context.Background(), func() { reports++ })
	if err := writeMapTiles(ctx, noBlockTiles{}, t.TempDir(), testTileUpp, nil); err != nil {
		t.Fatal(err)
	}
	if reports != 1 {
		t.Fatalf("growth reports = %d, want 1", reports)
	}
}

// heavyNamed is the named heavy acquire a test waits for without a cancel: a nil done never fires.
func heavyNamed(b *budget.Budget, kind, name string) *budget.Heavy {
	h, _ := b.AcquireHeavyNamedWait(nil, kind, name)
	return h
}
