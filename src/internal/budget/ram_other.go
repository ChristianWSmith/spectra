//go:build !linux && !windows

// SALVAGED VERBATIM from the axed evidence branch work/budgetmem
// (commit d840ea7b, 2026-12-06), re-adopted 2026-12-07 for the
// free-memory admission gate. The (0, false) answer here IS the
// fail-off contract: no query on this build target = no gate = work
// starts (never a stall).

package budget

// platformAvailableRAM answers (0, false) on any other build target:
// Spectra ships Linux and Windows only, and ok=false is the documented
// "query unavailable" answer that fails the free-memory gate OFF (see
// fitsLocked) instead of guessing.
func platformAvailableRAM() (int64, bool) { return 0, false }
