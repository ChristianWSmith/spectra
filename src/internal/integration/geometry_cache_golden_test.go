package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/extract"
)

// TestGoldenCacheWindowsMatchDirectLoad parses the golden de_cache demo
// through the shared geometry cache twice, and once with the artifacts loaded
// directly. The cache-backed windows must be identical to the direct ones,
// on both cached parses. Lease reuse (no reload) is pinned by the unit tests
// in internal/encounter.
// Skipped when the golden demo or the de_cache render artifact is absent.
func TestGoldenCacheWindowsMatchDirectLoad(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}
	dir := data.RenderGeometryDir()
	if _, err := os.Stat(filepath.Join(dir, "de_cache.render")); err != nil {
		t.Skipf("render cache absent (%v): extract the CS2 assets to run this", err)
	}

	cache := encounter.NewGeometryCache(func() string { return dir })
	direct := func(mapName string, tracks []encounter.DoorTrack) (encounter.Occluder, func(), error) {
		s, err := encounter.LoadRenderOccluder(filepath.Join(dir, mapName+".render"))
		if err != nil {
			return nil, nil, err
		}
		d, err := encounter.LoadDoorGeometry(filepath.Join(dir, mapName+".doors"))
		if err != nil {
			return nil, nil, err
		}
		return encounter.WithDoors(s, d.Occluder(tracks)), func() {}, nil
	}

	parse := func(hook func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error)) []byte {
		t.Helper()
		m, err := extract.Parse(context.Background(), openGoldenDemo(t), extract.ParseOptions{
			WindowOccluder: hook,
		})
		if err != nil {
			t.Fatalf("extract.Parse: %v", err)
		}
		for _, w := range m.Warnings {
			if bytes.Contains([]byte(w), []byte("sight-line checks skipped")) {
				t.Fatalf("windows skipped: %s", w)
			}
		}
		if len(m.Windows) == 0 {
			t.Fatal("no encounter windows on the golden demo")
		}
		b, err := json.Marshal(m.Windows)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	first := parse(cache.WindowOccluder)
	second := parse(cache.WindowOccluder)
	want := parse(direct)
	if !bytes.Equal(first, want) {
		t.Fatal("cache-backed windows differ from the direct-load windows (first parse)")
	}
	if !bytes.Equal(second, want) {
		t.Fatal("cache-backed windows differ from the direct-load windows (second parse)")
	}
}
