//go:build !windows

package writeback

import (
	"os"
	"syscall"
	"time"
)

// stopForCrash kills THIS process with SIGKILL — no defers, no flush,
// no graceful shutdown, no writer drain: the exact crash shape the
// harness replays from (write-back plan 7, step 3.7, "the child sends
// itself SIGKILL"). The marker line is already out when this runs.
func stopForCrash() {
	if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err == nil {
		return // unreachable in practice: SIGKILL to self always lands
	}
	// A failed kill must not let the caller continue as if nothing
	// happened; park instead and let the parent's deadline reap us.
	for {
		time.Sleep(time.Hour)
	}
}
