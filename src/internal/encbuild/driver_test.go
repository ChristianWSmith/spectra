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
	src := EncounterSource{MatchesDir: root, Geometry: geo, MapHash: constHash("geo-v1")}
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
	if _, err := EncounterBuildStep(st, id, EncounterSource{MatchesDir: root, Geometry: failing, MapHash: constHash("geo-v1")}); err == nil {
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
	src := EncounterSource{MatchesDir: t.TempDir(), Geometry: geo, MapHash: constHash("geo-v1")}
	if _, err := EncounterBuildStep(st, id, src); err == nil {
		t.Fatal("the first build of a match with no sidecar = nil error")
	}
	// Publish the live fingerprints, then stamp it current through the same
	// writer a successful build uses.
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if err := EncounterBuildRunStamp(st, id, "geo-v1"); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	called = false
	built, err := EncounterBuildStep(st, id, src)
	if err != nil || built || called {
		t.Fatalf("current match: built=%v err=%v leased=%v, want no build and no lease", built, err, called)
	}
}

// The stamp folds in the match's map's geometry hash: a re-exported map (a new
// hash under the same rule) makes the match stale, and the unchanged map does not.
func TestEncounterBuildStaleOnGeometryHash(t *testing.T) {
	st, id := openEncbuildStore(t)
	if err := analytics.PublishLiveFingerprints(st); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if err := EncounterBuildRunStamp(st, id, "geo-old"); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	cases := []struct {
		name  string
		hash  string
		stale bool
	}{
		{"same geometry", "geo-old", false},
		{"re-exported geometry", "geo-new", true},
	}
	for _, c := range cases {
		src := EncounterSource{MatchesDir: t.TempDir(), MapHash: constHash(c.hash)}
		stale, err := Stale(st, id, src)
		if err != nil || stale != c.stale {
			t.Errorf("%s: Stale = %v, %v; want %v", c.name, stale, err, c.stale)
		}
	}
	if _, err := Stale(st, id, EncounterSource{MatchesDir: t.TempDir()}); !errors.Is(err, ErrNoEncounterGeometry) {
		t.Errorf("Stale with no MapHash = %v, want ErrNoEncounterGeometry", err)
	}
}

// constHash is a MapHash hook that reports one hash for every map.
func constHash(h string) func(string) (string, error) {
	return func(string) (string, error) { return h, nil }
}

// EncounterBuildRunStamp writes the current EncounterBuild stamp (the live
// rule under the given geometry hash) with no rows, to make a match current
// without a demo.
func EncounterBuildRunStamp(st *store.Store, matchID int64, geometryHash string) error {
	_, text, err := LiveRule(st)
	if err != nil {
		return err
	}
	stamp, err := analytics.EncounterBuildStamp(text, geometryHash)
	if err != nil {
		return err
	}
	return st.WriteDerivation(matchID, store.EncounterBuildDerivation, stamp, func(*sql.Tx) error { return nil })
}
