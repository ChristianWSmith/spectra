package main

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encbuild"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// testMapGeometryHash is the map geometry hash the root fixtures publish for
// every map. The EncounterBuild stamp folds it in (encbuild.EncounterBuildRun),
// so a match is current only when its stamp names this hash.
const testMapGeometryHash = "test-geometry"

// testEncounterSource is the EncounterBuild source a production service gets
// (main.go wires the window-occluder cache and the content hash). The fixture
// keeps both hooks and blocks no sight line, so an encounter build fails only
// for what a test seeds, such as a missing analysis sidecar.
func testEncounterSource(t *testing.T) encbuild.EncounterSource {
	t.Helper()
	return encbuild.EncounterSource{
		MatchesDir: t.TempDir(),
		Geometry: encbuild.EncounterGeometry(func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
			return func(int, [3]float64, [3]float64) bool { return false }, func() {}, nil
		}),
		MapHash: func(string) (string, error) { return testMapGeometryHash, nil },
	}
}

// newTestAnalytics is the AnalyticsService every root test fixture uses: the
// store plus the test encounter source (see testEncounterSource).
func newTestAnalytics(t *testing.T, st *store.Store) *AnalyticsService {
	t.Helper()
	return &AnalyticsService{st: st, encounters: testEncounterSource(t)}
}
