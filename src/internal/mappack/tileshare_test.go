package mappack

// Pins for the sharing of a map's radar base across its sections (radarTiles in tileinput.go): the base is read
// once per map, it is held until the last section is decided, and every way out of a run releases it.

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/radartiles"
)

// sharedRadarTiles is a radarTiles whose base and planning are fakes that count the base reads and record the
// sections planned. The base is an empty one: the fakes read nothing of it.
func sharedRadarTiles(secs []string, loads *int, planned *[]string) *radarTiles {
	return &radarTiles{
		upp:      testTileUpp,
		sections: secs,
		load: func(cs2Dir, mapName string) (*radarBase, error) {
			*loads++
			return &radarBase{}, nil
		},
		plan: func(ctx context.Context, base *radarBase, section string, upp float64) (*radartiles.Map, error) {
			if base == nil {
				return nil, errors.New("fake: planned without the base")
			}
			*planned = append(*planned, section)
			return nil, nil
		},
	}
}

// The sections of a map read the base once, and it is held until the last section is decided.
func TestRadarTilesReadsBaseOncePerMap(t *testing.T) {
	var loads int
	var planned []string
	secs := []string{"upper", "lower", "tail"}
	tiles := sharedRadarTiles(secs, &loads, &planned)
	for i, sec := range secs {
		if _, err := tiles.Level(context.Background(), sec); err != nil {
			t.Fatalf("section %s: %v", sec, err)
		}
		if loads != 1 {
			t.Fatalf("after section %s the base was read %d times, want 1", sec, loads)
		}
		wantHeld := i < len(secs)-1
		if held := tiles.base != nil; held != wantHeld {
			t.Errorf("after section %s the base held = %v, want %v (released with the last section)", sec, held, wantHeld)
		}
	}
	if !reflect.DeepEqual(planned, secs) {
		t.Errorf("sections planned = %v, want %v", planned, secs)
	}
	tiles.Close()
	if tiles.base != nil {
		t.Error("Close left the base held")
	}
}

// A one-section map holds its base only during its own decision, as before the sharing.
func TestRadarTilesOneSectionReleasesAtItsLevel(t *testing.T) {
	var loads int
	var planned []string
	tiles := sharedRadarTiles([]string{"default"}, &loads, &planned)
	if _, err := tiles.Level(context.Background(), "default"); err != nil {
		t.Fatal(err)
	}
	if tiles.base != nil {
		t.Error("a one-section map still holds its base after its level")
	}
}

// A section decided again after its map was released reads the base again.
func TestRadarTilesReadsBaseAgainAfterRelease(t *testing.T) {
	var loads int
	var planned []string
	tiles := sharedRadarTiles([]string{"upper", "lower"}, &loads, &planned)
	for _, sec := range []string{"upper", "lower", "upper"} {
		if _, err := tiles.Level(context.Background(), sec); err != nil {
			t.Fatal(err)
		}
	}
	if loads != 2 {
		t.Errorf("base reads = %d, want 2 (once for the first pass, once after its release)", loads)
	}
}

// A failed last section releases the base; a base that cannot be read is an error of the section and holds nothing.
func TestRadarTilesReleasesBaseOnError(t *testing.T) {
	var loads int
	var planned []string
	tiles := sharedRadarTiles([]string{"upper", "lower"}, &loads, &planned)
	planOK := tiles.plan
	tiles.plan = func(ctx context.Context, base *radarBase, section string, upp float64) (*radartiles.Map, error) {
		if section == "lower" {
			return nil, errors.New("fake: no nav mesh")
		}
		return planOK(ctx, base, section, upp)
	}
	if _, err := tiles.Level(context.Background(), "upper"); err != nil {
		t.Fatal(err)
	}
	if _, err := tiles.Level(context.Background(), "lower"); err == nil {
		t.Fatal("a failed section gave no error")
	}
	if tiles.base != nil {
		t.Error("a failed last section still holds the base")
	}

	tiles = sharedRadarTiles([]string{"upper", "lower"}, &loads, &planned)
	tiles.load = func(cs2Dir, mapName string) (*radarBase, error) { return nil, errors.New("fake: no collision") }
	if _, err := tiles.Level(context.Background(), "upper"); err == nil || tiles.base != nil {
		t.Errorf("a base that cannot be read: err = %v, held = %v", err, tiles.base != nil)
	}
}

// A panic in a section (renderMapTiles recovers it) still releases the base: the run's Close does it.
func TestRenderMapTilesReleasesBaseOnPanic(t *testing.T) {
	var loads int
	var planned []string
	var tiles *radarTiles
	withTileSource(t, func(ctx context.Context, cs2Dir, mapName string, upp float64) (tileSource, error) {
		tiles = sharedRadarTiles([]string{"upper", "lower"}, &loads, &planned)
		tiles.plan = func(ctx context.Context, base *radarBase, section string, upp float64) (*radartiles.Map, error) {
			if section == "upper" {
				panic("fake: planning broke") // before any WriteSet of a nil map
			}
			return nil, nil
		}
		return tiles, nil
	})
	if err := renderMapTiles(context.Background(), "unused", "de_test", t.TempDir(), 0, nil); err == nil {
		t.Fatal("a panicking section gave no error")
	}
	if tiles.base != nil {
		t.Error("a panicking run still holds the base")
	}
}
