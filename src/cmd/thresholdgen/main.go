// Command thresholdgen writes the frontend copy of the threshold registry
// (src/frontend/src/lib/thresholds.generated.js). Run from src/internal/thresholds
// through `go generate`; the Go test TestGeneratedJSIsCurrent fails when the file is stale.
package main

import (
	"fmt"
	"os"

	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

func main() {
	if err := os.WriteFile(thresholds.GeneratedJSPath, thresholds.JSModule(), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "thresholdgen:", err)
		os.Exit(1)
	}
}
