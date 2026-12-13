package encbuild

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// openEncbuildStore opens a fresh store with one match row and returns its id.
func openEncbuildStore(t *testing.T) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "encbuild.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id, err := st.CreateMatchRow("encbuild-test", "sha-encbuild-test", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	return st, id
}

// A match with no analysis sidecar fails its build: the error wraps
// os.ErrNotExist, and the stamp is not written, so the match stays stale.
func TestEncounterBuildFailsWithoutAnalysisSidecar(t *testing.T) {
	st, id := openEncbuildStore(t)
	root := t.TempDir()
	geo := func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
		return func(int, [3]float64, [3]float64) bool { return false }, func() {}, nil
	}
	src := EncounterSource{MatchesDir: root, Geometry: geo}
	if _, err := EncounterBuildStep(st, id, src); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("EncounterBuildStep without a sidecar = %v, want an error wrapping os.ErrNotExist", err)
	}
	if stale, err := st.EncounterBuildStale(id); err != nil || !stale {
		t.Fatalf("stale after the failed build = %v, %v; want still stale", stale, err)
	}
}

// A map with no render geometry fails the build instead of skipping windows.
func TestEncounterBuildFailsWithoutGeometry(t *testing.T) {
	st, id := openEncbuildStore(t)
	root := t.TempDir()
	if _, err := asidecar.NewWriter(filepath.Join(root, strconv.FormatInt(id, 10))).Close(); err != nil {
		t.Fatalf("empty sidecar: %v", err)
	}
	if _, err := EncounterBuildStep(st, id, EncounterSource{MatchesDir: root}); !errors.Is(err, ErrNoEncounterGeometry) {
		t.Fatalf("EncounterBuildStep with no geometry = %v, want ErrNoEncounterGeometry", err)
	}
	failing := func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
		return nil, nil, errors.New("render cache absent")
	}
	if _, err := EncounterBuildStep(st, id, EncounterSource{MatchesDir: root, Geometry: failing}); err == nil {
		t.Fatal("EncounterBuildStep with a failing geometry lease = nil error, want the failure")
	}
	if stale, err := st.EncounterBuildStale(id); err != nil || !stale {
		t.Fatalf("stale after the failed builds = %v, %v; want still stale", stale, err)
	}
}

// A current stamp is left alone: no sidecar is read, no geometry is leased.
func TestEncounterBuildStepSkipsCurrentMatch(t *testing.T) {
	st, id := openEncbuildStore(t)
	called := false
	geo := func(string, []encounter.DoorTrack) (encounter.Occluder, func(), error) {
		called = true
		return nil, nil, errors.New("must not lease")
	}
	src := EncounterSource{MatchesDir: t.TempDir(), Geometry: geo}
	if _, err := EncounterBuildStep(st, id, src); err == nil {
		t.Fatal("the first build of a match with no sidecar = nil error")
	}
	// Publish the live fingerprints, then stamp it current through the same
	// writer a successful build uses.
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if err := EncounterBuildRunStamp(st, id); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	called = false
	built, err := EncounterBuildStep(st, id, src)
	if err != nil || built || called {
		t.Fatalf("current match: built=%v err=%v leased=%v, want no build and no lease", built, err, called)
	}
}

// EncounterBuildRunStamp writes the current EncounterBuild stamp with no rows,
// to make a match current without a demo.
func EncounterBuildRunStamp(st *store.Store, matchID int64) error {
	fp, err := analytics.EncounterBuildFingerprintFor(encounter.DefaultRuleCanonical())
	if err != nil {
		return err
	}
	return st.WriteDerivation(matchID, store.EncounterBuildDerivation, fp, func(*sql.Tx) error { return nil })
}
