//go:build windows

package writeback

import "time"

// stopForCrash parks the process after the marker line: Windows has no
// SIGKILL to aim at oneself, so the crash shape there is the other half
// of plan 7 step 3.7 — the harness's parent reads the marker and calls
// Process.Kill. The loop (rather than a bare block) keeps the runtime
// from ever declaring a total deadlock while we wait to be killed.
func stopForCrash() {
	for {
		time.Sleep(time.Hour)
	}
}
