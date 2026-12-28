package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// TestMapTileDetailPrefReadsTheExportKeys pins the reader beside the other prefs: a stored key is the
// resolution, and an unset, unknown, non-string or old "radar" value reads as the default (fhd).
func TestMapTileDetailPrefReadsTheExportKeys(t *testing.T) {
	kvs := kvstore.New()
	if got := mapTileDetailPref(kvs); got != "fhd" {
		t.Errorf("unset = %q, want fhd", got)
	}
	for _, key := range []string{"fhd", "qhd", "uhd4k"} {
		if err := kvs.Set(prefsMapTileDetailKey, key); err != nil {
			t.Fatal(err)
		}
		if got := mapTileDetailPref(kvs); got != key {
			t.Errorf("stored %q reads %q", key, got)
		}
	}
	for _, junk := range []any{"480p", "1080p", "", "radar", 3, true} {
		if err := kvs.Set(prefsMapTileDetailKey, junk); err != nil {
			t.Fatal(err)
		}
		if got := mapTileDetailPref(kvs); got != "fhd" {
			t.Errorf("stored %v reads %q, want fhd", junk, got)
		}
	}
}

// TestSetTileDetailStoresTheNormalizedKey pins that the setter writes a valid key (an unknown one is
// stored as the default) and that the getter reads it back.
func TestSetTileDetailStoresTheNormalizedKey(t *testing.T) {
	s := &MapPackService{kvs: kvstore.New()}
	if err := s.SetTileDetail("uhd4k"); err != nil {
		t.Fatal(err)
	}
	if got := s.TileDetail(); got != "uhd4k" {
		t.Errorf("TileDetail = %q, want uhd4k", got)
	}
	if err := s.SetTileDetail("bogus"); err != nil {
		t.Fatal(err)
	}
	if got := s.TileDetail(); got != mappack.TileDetailDefault {
		t.Errorf("unknown key stored as %q, want the default", got)
	}
}

// TestRenderFlagsParse pins the developer command: -render takes the maps and -detail the resolution, and
// -detail is no longer a flag of the read.
func TestRenderFlagsParse(t *testing.T) {
	opts, err := parseCLIArgs([]string{"-render", "de_dust2,de_nuke", "-detail", "uhd4k"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.render != "de_dust2,de_nuke" || opts.detail != "uhd4k" {
		t.Errorf("parsed render=%q detail=%q", opts.render, opts.detail)
	}
	if _, err := parseCLIArgs([]string{"-extract", "-detail", "uhd4k"}); err == nil {
		t.Error("-detail was accepted with -extract")
	}
}

// TestMapPartFractionFollowsTheDetail pins the bar's split of the tiles part: the planning is its
// share at the detail (45 of 62 seconds at fhd, 45 of 113 at uhd4k), the drawing the rest, and both ends
// land on the part's edges whatever the detail.
func TestMapPartFractionFollowsTheDetail(t *testing.T) {
	fhd := mappack.TileDetailUpp("fhd")
	fine := mappack.TileDetailUpp("uhd4k")
	if got := mapPartFraction(mappack.MapStepPlanning, 1, fhd); got < 0.72 || got > 0.74 {
		t.Errorf("fhd planning end = %v, want about 45/62", got)
	}
	if got := mapPartFraction(mappack.MapStepPlanning, 1, fine); got < 0.39 || got > 0.41 {
		t.Errorf("uhd4k planning end = %v, want about 45/113", got)
	}
	for _, upp := range []float64{fhd, fine} {
		if got := mapPartFraction(mappack.MapStepDrawing, 1, upp); got != 1 {
			t.Errorf("drawing end at %v = %v, want 1", upp, got)
		}
	}
}

// TestStoredUhd8kReadsAsUhd4k pins the one rule for the cut resolution: a stored uhd8k reads as uhd4k, the
// nearest one still there, and the CLI refuses it like any unknown key.
func TestStoredUhd8kReadsAsUhd4k(t *testing.T) {
	kvs := kvstore.New()
	if err := kvs.Set(prefsMapTileDetailKey, "uhd8k"); err != nil {
		t.Fatal(err)
	}
	if got := mapTileDetailPref(kvs); got != "uhd4k" {
		t.Errorf("stored uhd8k reads %q, want uhd4k", got)
	}
	if mappack.ValidTileDetail("uhd8k") {
		t.Error("uhd8k is still a valid resolution")
	}
}
