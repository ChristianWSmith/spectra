package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/kvstore"

	"github.com/ChristianWSmith/spectra/internal/budget/budgettest"
)

// TestLowMemoryWarningFollowsTheBudgetRule pins the render's start question: it asks only when the budget's
// own rule says a render job would be held by free memory. A read never asks. The install is a fake
// folder (the warning only needs one), so the real install is never read. A headroom above any real free
// memory warns, a gate that is off never does, and a nil budget (unbudgeted) never does.
func TestLowMemoryWarningFollowsTheBudgetRule(t *testing.T) {
	kvs := kvstore.New()

	if (&MapPackService{kvs: kvs}).LowMemoryWarning("/fake/cs2") {
		t.Error("a nil budget must never warn")
	}

	off := budgettest.New(1)
	off.SetHeadroom(0) // the gate is off: nothing is ever held
	if (&MapPackService{kvs: kvs, budget: off}).LowMemoryWarning("/fake/cs2") {
		t.Error("a budget with the gate off must not warn")
	}

	short := budgettest.New(1)
	short.SetHeadroom(1 << 62) // far above any real free memory
	if !(&MapPackService{kvs: kvs, budget: short}).LowMemoryWarning("/fake/cs2") {
		t.Error("free memory at or below headroom + reserve must warn when maps are among the work")
	}
}
