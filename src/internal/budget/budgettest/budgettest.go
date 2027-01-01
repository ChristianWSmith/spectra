// Package budgettest is the one way a test builds a budget. Every test package calls New (or Machine) instead
// of budget.New, so the free memory a test sees is a fake it chose: a budget on the real machine would gate
// its jobs on whatever this machine has free, and a test could wait forever for memory. Only tests import
// it; guard_test.go fails the build of a test that calls budget.New directly.
package budgettest

import "github.com/ChristianWSmith/spectra/internal/budget"

// Generous is the free memory of a test machine that never gates a job: far above any reserve or headroom.
const Generous int64 = 64 << 30

// New is a budget of n tokens (n <= 0 = the machine's tokens) on a test machine with Generous free memory.
func New(n int) *budget.Budget {
	return Machine(n, Generous, nil)
}

// Machine is a budget of n tokens on a machine with free bytes of free memory, with the peaks recorded
// (kind -> bytes) as measured before the first job. The gate and its headroom are the budget's own.
func Machine(n int, free int64, peaks map[string]int64) *budget.Budget {
	return budget.NewSeeded(n, func() (int64, bool) { return free, true }, peaks)
}
