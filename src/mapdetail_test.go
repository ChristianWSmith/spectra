package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// TestMapTileDetailPrefReadsTheExportKeys pins the reader beside the other prefs: a stored key is the
// detail, and an unset, unknown or non-string value reads as the default (radar, the game's own image).
func TestMapTileDetailPrefReadsTheExportKeys(t *testing.T) {
	kvs := kvstore.New()
	if got := mapTileDetailPref(kvs); got != "radar" {
		t.Errorf("unset = %q, want radar", got)
	}
	for _, key := range []string{"radar", "fhd", "qhd", "uhd4k", "uhd8k"} {
		if err := kvs.Set(prefsMapTileDetailKey, key); err != nil {
			t.Fatal(err)
		}
		if got := mapTileDetailPref(kvs); got != key {
			t.Errorf("stored %q reads %q", key, got)
		}
	}
	for _, junk := range []any{"480p", "1080p", "", 3, true} {
		if err := kvs.Set(prefsMapTileDetailKey, junk); err != nil {
			t.Fatal(err)
		}
		if got := mapTileDetailPref(kvs); got != "radar" {
			t.Errorf("stored %v reads %q, want radar", junk, got)
		}
	}
}

// TestSetTileDetailStoresTheNormalizedKey pins that the setter writes a valid key (an unknown one is
// stored as the default) and that the getter reads it back.
func TestSetTileDetailStoresTheNormalizedKey(t *testing.T) {
	s := &MapPackService{kvs: kvstore.New()}
	if err := s.SetTileDetail("uhd8k"); err != nil {
		t.Fatal(err)
	}
	if got := s.TileDetail(); got != "uhd8k" {
		t.Errorf("TileDetail = %q, want uhd8k", got)
	}
	if err := s.SetTileDetail("bogus"); err != nil {
		t.Fatal(err)
	}
	if got := s.TileDetail(); got != mappack.TileDetailDefault {
		t.Errorf("unknown key stored as %q, want the default", got)
	}
}

// TestDetailFlagParsesForExtract pins the -detail flag: it takes an export key with -extract, and
// without it the flag is empty (the stored setting applies).
func TestDetailFlagParsesForExtract(t *testing.T) {
	opts, err := parseCLIArgs([]string{"-extract", "-detail", "uhd4k"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.doExtract || opts.detail != "uhd4k" {
		t.Errorf("parsed extract=%v detail=%q, want true uhd4k", opts.doExtract, opts.detail)
	}
	plain, err := parseCLIArgs([]string{"-extract"})
	if err != nil {
		t.Fatal(err)
	}
	if plain.detail != "" {
		t.Errorf("detail without the flag = %q, want empty", plain.detail)
	}
}

// TestMapPartFractionFollowsTheDetail pins the bar's split of the tiles part: the planning is its
// share at the detail (45 of 62 seconds at fhd, 45 of 315 at uhd8k), the drawing the rest, and both ends
// land on the part's edges whatever the detail.
func TestMapPartFractionFollowsTheDetail(t *testing.T) {
	fhd := mappack.TileDetailUpp("fhd")
	fine := mappack.TileDetailUpp("uhd8k")
	if got := mapPartFraction(mappack.MapStepPlanning, 1, fhd); got < 0.72 || got > 0.74 {
		t.Errorf("fhd planning end = %v, want about 45/62", got)
	}
	if got := mapPartFraction(mappack.MapStepPlanning, 1, fine); got < 0.14 || got > 0.15 {
		t.Errorf("uhd8k planning end = %v, want about 45/315", got)
	}
	for _, upp := range []float64{fhd, fine} {
		if got := mapPartFraction(mappack.MapStepDrawing, 1, upp); got != 1 {
			t.Errorf("drawing end at %v = %v, want 1", upp, got)
		}
	}
}
