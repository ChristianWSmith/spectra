//go:build !production

package main

import (
	"fmt"
	"os"
	"time"
)

// cliProgress prints an extraction run's progress to stderr: one line when a family or stage starts and
// one when it finishes (with the seconds since start), so a headless run shows where its time goes. The
// map job's part stream is printed at every tick, so its weights can be set from the timings.
func cliProgress(start time.Time) func(family, stage string, done, total int) {
	var last string
	var began time.Time
	return func(family, stage string, done, total int) {
		key := family + "/" + stage
		if key != last {
			if last != "" {
				fmt.Fprintf(os.Stderr, "extract: %s finished at %.1fs (%.1fs in it)\n", last, time.Since(start).Seconds(), time.Since(began).Seconds())
			}
			last, began = key, time.Now()
			fmt.Fprintf(os.Stderr, "extract: %s started at %.1fs\n", key, time.Since(start).Seconds())
		}
		if total > 0 && (done >= total || stage == assetStagePart) {
			fmt.Fprintf(os.Stderr, "extract: %s %d/%d at %.1fs\n", key, done, total, time.Since(start).Seconds())
		}
	}
}
