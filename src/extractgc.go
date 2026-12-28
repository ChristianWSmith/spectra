package main

import "runtime/debug"

// extractGCPercent is the GC percent an extraction run uses. With the default (100) the heap grows to
// about twice what is alive. The arrays of a map are large and hold no pointers, so collecting often is
// cheap: a whole de_dust2 read peaked at 3.8 GB with 50, 3.1 GB with 20 and 2.9 GB with 10 in the same
// wall time, at 9 and 23 percent more CPU time than with 50. 20 keeps most of the gain and leaves the
// cores to the other maps.
const extractGCPercent = 20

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
