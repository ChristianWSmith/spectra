package extract

import (
	"errors"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
)

// A build that panics must still release the geometry lease.
func TestBuildWindowsLeasedReleasesOnPanic(t *testing.T) {
	releases := 0
	hook := func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
		return func(int, [3]float64, [3]float64) bool { return false }, func() { releases++ }, nil
	}
	func() {
		defer func() { _ = recover() }()
		_ = buildWindowsLeased(hook, "de_x", nil, func(encounter.Occluder) { panic("build failed") })
	}()
	if releases != 1 {
		t.Fatalf("releases = %d after panicking build, want 1", releases)
	}
}

var errTestNoGeometry = errors.New("no geometry")

// A lease error skips build and releases nothing.
func TestBuildWindowsLeasedSkipsBuildOnError(t *testing.T) {
	built := false
	hook := func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
		return nil, nil, errTestNoGeometry
	}
	err := buildWindowsLeased(hook, "de_x", nil, func(encounter.Occluder) { built = true })
	if err == nil || built {
		t.Fatalf("err = %v built = %v, want error and no build", err, built)
	}
}
