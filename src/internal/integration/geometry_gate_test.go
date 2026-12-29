package integration_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/data"
)

// geometryGateEnv names a file that the geometry-gated golden tests append to
// when the CS2 render geometry is absent. src/Makefile's test target prints
// the file after the run, so the list shows on every `make test`, not only in
// -v output.
const geometryGateEnv = "SPECTRA_GEOMETRY_SKIPS"

// requireRenderGeometry skips the calling test when the extracted render
// geometry of the golden map (de_cache.render) is absent. The skip is recorded
// first, and the check comes before any -short check, so the full suite lists
// every test that could not check its golden values on this machine.
func requireRenderGeometry(t *testing.T) {
	t.Helper()
	dir := data.RenderGeometryDir()
	_, err := os.Stat(filepath.Join(dir, "de_cache.render"))
	if err == nil {
		return
	}
	if path := os.Getenv(geometryGateEnv); path != "" {
		if f, ferr := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); ferr == nil {
			_, _ = fmt.Fprintf(f, "%s\t%s\n", t.Name(), dir)
			_ = f.Close()
		}
	}
	t.Skipf("render geometry absent (%v): the golden checks need the extracted CS2 geometry", err)
}
