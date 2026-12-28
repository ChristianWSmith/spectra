package main

import (
	"testing"

	"github.com/adrg/xdg"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/budget"
)

// TestLowMemoryWarningFollowsTheBudgetRule pins the start question: a read
// with maps among its work asks only when the budget's own rule says a map
// job would be held by free memory. The data dir is a temp dir, so the real
// data folder is never read. The default pool is never empty, so "maps are
// among the work" holds here; the memory half is the budget's: a headroom
// above any real free memory warns, a gate that is off never does, and a
// nil budget (unbudgeted) never does.
func TestLowMemoryWarningFollowsTheBudgetRule(t *testing.T) {
	prevDataHome := xdg.DataHome
	xdg.DataHome = t.TempDir()
	t.Cleanup(func() { xdg.DataHome = prevDataHome })

	kvs := kvstore.New()
	// a drawn detail draws the maps: the question is asked for it (the radar default copies them)
	if err := kvs.Set(prefsMapTileDetailKey, "fhd"); err != nil {
		t.Fatal(err)
	}

	if (&MapPackService{kvs: kvs}).LowMemoryWarning("") {
		t.Error("a nil budget must never warn")
	}

	off := budget.New(1)
	off.SetHeadroom(0) // the gate is off: nothing is ever held
	if (&MapPackService{kvs: kvs, budget: off}).LowMemoryWarning("") {
		t.Error("a budget with the gate off must not warn")
	}

	short := budget.New(1)
	short.SetHeadroom(1 << 62) // far above any real free memory
	if !(&MapPackService{kvs: kvs, budget: short}).LowMemoryWarning("") {
		t.Error("free memory at or below headroom + reserve must warn when maps are among the work")
	}
	// the default detail copies the game's radar images: no heavy work, so no question
	if err := kvs.Set(prefsMapTileDetailKey, "radar"); err != nil {
		t.Fatal(err)
	}
	if (&MapPackService{kvs: kvs, budget: short}).LowMemoryWarning("") {
		t.Error("the radar detail must not warn: its maps take no heavy growth")
	}
}
