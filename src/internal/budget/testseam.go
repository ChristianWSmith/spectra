package budget

// Test seams for the callers of the budget in other packages (their tests cannot reach the unexported
// free-memory query). Production never calls them.

// FakeFreeMemoryForTest sets the machine's free memory to free bytes for the gate, until the returned func
// restores the platform query.
func FakeFreeMemoryForTest(free int64) (restore func()) {
	prev := availableRAM
	availableRAM = func() (int64, bool) { return free, true }
	return func() { availableRAM = prev }
}

// RecordPeakForTest records a measured peak of kind, as a clean lone run would, so admission uses it.
func (b *Budget) RecordPeakForTest(kind string, bytes int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.peaks[kind] = bytes
}
