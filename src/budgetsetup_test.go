package main

import (
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"
)

// TestCommandBudgetTakesTheSavedSettings pins the command line's budget
// (newBudget, the constructor headlessPrefs uses for -extract, -render and
// -import): the saved parallel-work size, memory headroom and first-job
// reserve reach it, so a command runs with the app's settings, not the
// defaults.
func TestCommandBudgetTakesTheSavedSettings(t *testing.T) {
	kvs := kvstore.NewWithConfig(&kvstore.Config{Filename: filepath.Join(t.TempDir(), "prefs.json")})
	if err := kvs.Set(prefsParallelWorkKey, 1); err != nil {
		t.Fatal(err)
	}
	if err := kvs.Set(prefsMemoryHeadroomKey, int64(3<<30)); err != nil {
		t.Fatal(err)
	}
	if err := kvs.Set(prefsFirstReserveKey, int64(5<<30)); err != nil {
		t.Fatal(err)
	}
	b := newBudget(kvs)
	if got := b.Size(); got != 1 {
		t.Errorf("Size = %d, want the saved 1", got)
	}
	if got := b.Headroom(); got != 3<<30 {
		t.Errorf("Headroom = %d, want the saved 3 GiB", got)
	}
	if got := b.FirstReserve(); got != 5<<30 {
		t.Errorf("FirstReserve = %d, want the saved 5 GiB", got)
	}
}

// TestCommandBudgetDefaultsWithoutPrefs confirms an empty prefs store gives
// the app's defaults, not zero.
func TestCommandBudgetDefaultsWithoutPrefs(t *testing.T) {
	kvs := kvstore.NewWithConfig(&kvstore.Config{Filename: filepath.Join(t.TempDir(), "prefs.json")})
	b := newBudget(kvs)
	if b.Size() != budget.MachineTokens() {
		t.Errorf("Size = %d, want MachineTokens %d", b.Size(), budget.MachineTokens())
	}
	if b.FirstReserve() != budget.FirstJobReserve {
		t.Errorf("FirstReserve = %d, want the default %d", b.FirstReserve(), budget.FirstJobReserve)
	}
}
