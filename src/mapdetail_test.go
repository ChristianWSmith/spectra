package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// TestMapTileDetailPrefReadsTheExportKeys pins the reader beside the other prefs: a stored export key
// is the detail, and an unset, unknown or non-string value reads as the default (fhd).
func TestMapTileDetailPrefReadsTheExportKeys(t *testing.T) {
	kvs := kvstore.New()
	if got := mapTileDetailPref(kvs); got != "fhd" {
		t.Errorf("unset = %q, want fhd", got)
	}
	for _, key := range []string{"fhd", "qhd", "uhd4k", "uhd8k"} {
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
		if got := mapTileDetailPref(kvs); got != "fhd" {
			t.Errorf("stored %v reads %q, want fhd", junk, got)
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
