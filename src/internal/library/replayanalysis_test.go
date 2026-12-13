package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// streamFixture is an in-memory store with one ready match whose sidecar
// directory holds a meta.json (no analysis block yet), and the matches and
// render directories pointed at temporary directories.
func streamFixture(t *testing.T) (*store.Store, int64, string) {
	t.Helper()
	root := t.TempDir()
	matches := filepath.Join(root, "matches")
	render := filepath.Join(root, "render")
	if err := os.MkdirAll(matches, 0o755); err != nil {
		t.Fatal(err)
	}
	prevM, prevR := matchesDirFunc, renderDirFunc
	matchesDirFunc = func() string { return matches }
	renderDirFunc = func() string { return render }
	t.Cleanup(func() { matchesDirFunc, renderDirFunc = prevM, prevR })

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id, err := st.CreateMatchRow("/d/stream.dem", "sha-stream", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	dir := filepath.Join(matches, strconv.FormatInt(id, 10))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, sidecar.MetaName), []byte(`{"tickRate":64,"map":"de_test"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return st, id, dir
}

// metaState reads meta.json's analysis block (nil when absent).
func metaState(t *testing.T, dir string) *sidecar.AnalysisState {
	t.Helper()
	m, err := sidecar.ReadMeta(dir)
	if err != nil {
		t.Fatalf("ReadMeta: %v", err)
	}
	return m.Analysis
}

// TestAnalysisPendingThenCurrent: a run marks the match pending, and the
// publish after it writes the stream and marks it current with the live
// fingerprint.
func TestAnalysisPendingThenCurrent(t *testing.T) {
	st, id, dir := streamFixture(t)
	if err := MarkAnalysisPending(id); err != nil {
		t.Fatalf("MarkAnalysisPending: %v", err)
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisPending {
		t.Fatalf("after mark: state %+v, want pending", s)
	}
	if _, err := sidecar.ReadAnalysis(dir); err == nil {
		t.Fatal("a pending match with no publish has a stream")
	}
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("PublishAnalysis: %v", err)
	}
	fp, err := AnalysisFingerprint(st, id)
	if err != nil {
		t.Fatalf("AnalysisFingerprint: %v", err)
	}
	s := metaState(t, dir)
	if s == nil || s.State != sidecar.AnalysisCurrent || s.Fingerprint != fp {
		t.Fatalf("after publish: state %+v, want current with %q", s, fp)
	}
	raw, err := sidecar.ReadAnalysis(dir)
	if err != nil {
		t.Fatalf("ReadAnalysis: %v", err)
	}
	var doc struct {
		Fingerprint string          `json:"fingerprint"`
		Floors      json.RawMessage `json:"floors"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("stream is not JSON: %v", err)
	}
	if doc.Fingerprint != fp {
		t.Errorf("stream fingerprint %q, want %q", doc.Fingerprint, fp)
	}
	if string(doc.Floors) != "null" {
		t.Errorf("a map with no floor file: floors %s, want null", doc.Floors)
	}
	if _, err := os.Stat(filepath.Join(dir, sidecar.MetaName)); err != nil {
		t.Errorf("meta.json lost: %v", err)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(leftovers) != 0 {
		t.Errorf("temp files left behind: %v", leftovers)
	}
}

// TestStaleFingerprintReconciledToPending: a stream current under a fingerprint
// the live rules no longer have is re-marked pending at reconcile (startup or a
// rules save), and a current stream under the live fingerprint is left alone.
func TestStaleFingerprintReconciledToPending(t *testing.T) {
	st, id, dir := streamFixture(t)
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("PublishAnalysis: %v", err)
	}
	if err := ReconcileAnalysisStreams(st); err != nil {
		t.Fatalf("ReconcileAnalysisStreams: %v", err)
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisCurrent {
		t.Fatalf("a live fingerprint was re-marked: %+v", s)
	}
	if err := sidecar.SetAnalysisState(dir, sidecar.AnalysisState{State: sidecar.AnalysisCurrent, Fingerprint: "old-rules"}); err != nil {
		t.Fatalf("SetAnalysisState: %v", err)
	}
	if err := ReconcileAnalysisStreams(st); err != nil {
		t.Fatalf("ReconcileAnalysisStreams: %v", err)
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisPending {
		t.Fatalf("stale fingerprint: state %+v, want pending", s)
	}
}

// TestMissingAnalysisBlockReconciledToPending: a sidecar with no analysis block
// (written at import, before any analysis) is pending once reconciled.
func TestMissingAnalysisBlockReconciledToPending(t *testing.T) {
	st, _, dir := streamFixture(t)
	if err := ReconcileAnalysisStreams(st); err != nil {
		t.Fatalf("ReconcileAnalysisStreams: %v", err)
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisPending {
		t.Fatalf("no block: state %+v, want pending", s)
	}
}

// TestCrashBetweenCommitAndStreamRecovered: a crash after the pending mark and
// before the stream write leaves the match pending with no current stream, and
// the next publish recovers it to current.
func TestCrashBetweenCommitAndStreamRecovered(t *testing.T) {
	st, id, dir := streamFixture(t)
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("PublishAnalysis: %v", err)
	}
	// The crash: the run marked pending, then died before publishing.
	if err := MarkAnalysisPending(id); err != nil {
		t.Fatalf("MarkAnalysisPending: %v", err)
	}
	if err := ReconcileAnalysisStreams(st); err != nil {
		t.Fatalf("ReconcileAnalysisStreams: %v", err)
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisPending {
		t.Fatalf("after the crash: state %+v, want pending", s)
	}
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("PublishAnalysis (recovery): %v", err)
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisCurrent {
		t.Fatalf("after recovery: state %+v, want current", s)
	}
}

// TestRepublishMapFloorsMarksAndPublishes: a floor change on a map republishes
// the streams of that map's ready matches only.
func TestRepublishMapFloorsMarksAndPublishes(t *testing.T) {
	st, id, dir := streamFixture(t)
	if err := RepublishMapFloors(st, "de_other"); err != nil {
		t.Fatalf("RepublishMapFloors other map: %v", err)
	}
	if s := metaState(t, dir); s != nil {
		t.Fatalf("another map's floor change touched this match: %+v", s)
	}
	if err := RepublishMapFloors(st, ""); err != nil {
		t.Fatalf("RepublishMapFloors: %v", err)
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisCurrent {
		t.Fatalf("after the republish: state %+v, want current (match %d)", s, id)
	}
}

// TestDropPayloadOf pins the drop detail parse: the sub order (gun 1, util 2,
// kit 3) and the gun's integer magazine and reserve.
func TestDropPayloadOf(t *testing.T) {
	gun := dropPayloadOf(`{"cat":"gun","mag":30,"reserve":90,"player":"x","source":"victim"}`)
	if gun.sub != 1 || gun.cat != "gun" || gun.mag == nil || *gun.mag != 30 || gun.reserve == nil || *gun.reserve != 90 {
		t.Errorf("gun payload: %+v", gun)
	}
	util := dropPayloadOf(`{"cat":"util"}`)
	if util.sub != 2 || util.mag != nil || util.reserve != nil {
		t.Errorf("util payload: %+v", util)
	}
	kit := dropPayloadOf(`{"cat":"kit"}`)
	if kit.sub != 3 {
		t.Errorf("kit sub = %d, want 3", kit.sub)
	}
	bad := dropPayloadOf(`not json`)
	if bad.sub != 3 || bad.cat != "" {
		t.Errorf("unparseable detail: %+v", bad)
	}
}
