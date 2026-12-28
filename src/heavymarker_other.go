//go:build !linux && !windows

package main

import "syscall"

// spectraProcessAlive has no name check on this platform (the app ships for
// Linux and Windows): a live pid is taken as a running instance.
func spectraProcessAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}
