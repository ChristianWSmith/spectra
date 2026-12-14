// Command loadoutgen writes the frontend's generated loadout sets
// (models.LoadoutJSModule → frontend/src/lib/replay/loadoutsets.generated.js),
// run by `go generate` in src/internal/models. The staleness pin is
// models.TestGeneratedLoadoutJSIsCurrent.
package main

import (
	"fmt"
	"os"

	"github.com/ChristianWSmith/spectra/internal/models"
)

func main() {
	if err := os.WriteFile(models.GeneratedLoadoutJSPath, models.LoadoutJSModule(), 0o644); err != nil { //nolint:gosec // generated source
		fmt.Fprintln(os.Stderr, "write loadout sets:", err)
		os.Exit(1)
	}
}
