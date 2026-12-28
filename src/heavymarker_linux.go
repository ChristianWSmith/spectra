package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// spectraProcessAlive reports whether pid is a running process of this same
// program: its executable (the /proc link) has this executable's file name.
func spectraProcessAlive(pid int) bool {
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return false
	}
	self, err := os.Executable()
	if err != nil {
		return false
	}
	return filepath.Base(exe) == filepath.Base(self)
}
