// Package diskspace reports the free bytes on the volume holding a directory. The CS2 data import uses it
// to refuse an archive that will not fit before anything is written.
package diskspace

// Enough reports whether dir has at least need free bytes plus a 5% margin. An unknown free space (an
// error from Free) is not refused here: the write fails on its own if the disk is really full.
func Enough(dir string, need uint64) bool {
	free, err := Free(dir)
	if err != nil {
		return true
	}
	return free >= need+need/20
}
