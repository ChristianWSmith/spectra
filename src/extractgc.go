package main

import "runtime/debug"

// extractGCPercent is the GC percent an extraction run uses. With the default (100) the heap grows to
// about twice what is alive: on de_dust2 at the same speed the run peaked at 6.8 GB against 4.6 GB at 50,
// so the run trades some collector time for a much lower peak.
const extractGCPercent = 50

// tuneExtractionGC sets extractGCPercent for one extraction run and returns the function that puts the
// previous value back; the caller defers it (defer tuneExtractionGC()()), so an error, a cancel and a
// panic all restore it. A GC percent already below extractGCPercent is the user's own (GOGC), and is
// kept. A run that changed the value also frees the memory it released to the OS, once, after the restore.
func tuneExtractionGC() (restore func()) {
	prev := debug.SetGCPercent(extractGCPercent)
	if prev < extractGCPercent {
		debug.SetGCPercent(prev)
		return func() {}
	}
	return func() {
		debug.SetGCPercent(prev)
		debug.FreeOSMemory()
	}
}
