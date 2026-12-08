package main

import "slices"

// contentMapSupport is the map-support test a content notice uses: a map is
// supported when it is built-in, when it is already on disk, or when the CS2
// install's active-duty pool names it. The install is consulted last and at
// most once (pool is called lazily, then its answer is kept for the call), so a
// match's notices never reopen pak01 per map. A pool map not yet extracted is
// supported and not extracted, which reads as "read the CS2 data again".
func contentMapSupport(builtin func(string) bool, onDisk func(string) bool, pool func() []string) func(string) bool {
	var list []string
	loaded := false
	return func(name string) bool {
		if builtin(name) || onDisk(name) {
			return true
		}
		if !loaded {
			list = pool()
			loaded = true
		}
		return slices.Contains(list, name)
	}
}
