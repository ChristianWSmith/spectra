// Package budgettest gives the tests of the callers that run jobs under a budget (the render's tests in
// internal/mappack) a budget on a fixed machine: a free memory they choose and the peaks they record. Only
// tests import it.
package budgettest

import "github.com/ChristianWSmith/spectra/internal/budget"

// Machine is a budget of n tokens on a machine with free bytes of free memory, with the peaks recorded
// (kind -> bytes) as measured before the first job. The gate and its headroom are the budget's own.
func Machine(n int, free int64, peaks map[string]int64) *budget.Budget {
	return budget.NewSeeded(n, func() (int64, bool) { return free, true }, peaks)
}
