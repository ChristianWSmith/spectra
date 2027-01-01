package main

import (
	"log"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/wailsapp/wails/v3/pkg/services/kvstore"
)

// budgetFreeMemory is the free-memory query of the app's budget: nil = the platform's. The root package's
// tests set a fake machine in TestMain, so no test gates a job on this machine's real free memory.
var budgetFreeMemory func() (int64, bool)

// newBudget is the machine's work-token budget as the saved settings size it:
// the parallel-work size, the memory headroom and the first-job reserve
// (parallelWorkPref, wireHeadroom). The command line builds its budget here;
// the app builds the same budget in main and adds its hold publication.
func newBudget(kvs *kvstore.KVStoreService) *budget.Budget {
	b := budget.NewSeeded(parallelWorkPref(kvs), budgetFreeMemory, nil)
	wireHeadroom(b, kvs, nil) // no frontend to tell
	return b
}

// headlessPrefs reads the saved prefs file for a command-line mode and returns
// its prefs and the budget newBudget sizes from them.
func headlessPrefs() (*kvstore.KVStoreService, *budget.Budget) {
	kvs := kvstore.NewWithConfig(&kvstore.Config{Filename: prefsFilename()})
	if err := kvs.Load(); err != nil {
		log.Printf("prefs: load: %v", err)
	}
	return kvs, newBudget(kvs)
}

// headlessBudget is headlessPrefs for the callers that need only the budget.
func headlessBudget() *budget.Budget {
	_, b := headlessPrefs()
	return b
}
