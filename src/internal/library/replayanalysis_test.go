package library

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/doorrule"
	"github.com/ChristianWSmith/spectra/internal/floorlearn"
	"github.com/ChristianWSmith/spectra/internal/floors"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/sidecar"
	"github.com/ChristianWSmith/spectra/internal/smokerule"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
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
	// Every imported match has an analysis sidecar (the import writes it); an
	// empty one stands in for it so analysis reads the door and smoke facts
	// as none, the same as an encounter-free match.
	if _, err := asidecar.NewWriter(dir).Close(); err != nil {
		t.Fatalf("asidecar Close: %v", err)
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
	if err := ReconcileAnalysisStreams(st, nil); err != nil {
		t.Fatalf("ReconcileAnalysisStreams: %v", err)
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisCurrent {
		t.Fatalf("a live fingerprint was re-marked: %+v", s)
	}
	if err := sidecar.SetAnalysisState(dir, sidecar.AnalysisState{State: sidecar.AnalysisCurrent, Fingerprint: "old-rules"}); err != nil {
		t.Fatalf("SetAnalysisState: %v", err)
	}
	if err := ReconcileAnalysisStreams(st, nil); err != nil {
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
	if err := ReconcileAnalysisStreams(st, nil); err != nil {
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
	if err := ReconcileAnalysisStreams(st, nil); err != nil {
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

// stampDerivations publishes the match's live fingerprints for its tick rate and
// stamps every stream derivation with its live value: the match is current for
// the stream's inputs. stale names one derivation to stamp with a value that is
// not the live one (nothing else changes).
func stampDerivations(t *testing.T, st *store.Store, id int64, stale string) {
	t.Helper()
	mt, err := st.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	fps, err := analysisFingerprintsByRate{}.of(st, mt.TickRate)
	if err != nil {
		t.Fatalf("live fingerprints: %v", err)
	}
	// The fixture's match records no tick rate, so the freshness check reads the
	// default rate's published fingerprints.
	if err := st.PublishFingerprintsByRate(map[float64]map[string]string{analytics.DefaultTickRate: fps}); err != nil {
		t.Fatalf("PublishFingerprintsByRate: %v", err)
	}
	// EncounterBuild's stamp is its rule fingerprint joined with the map's
	// geometry hash, so the fixture publishes a hash for the match's map.
	const geo = "test-geometry"
	if err := st.PublishMapGeometryHash(mt.Map, geo); err != nil {
		t.Fatalf("PublishMapGeometryHash: %v", err)
	}
	for _, d := range analysisFingerprintDerivations {
		hash := fps[d]
		if d == store.EncounterBuildDerivation {
			hash += ":" + geo
		}
		if d == stale {
			hash = "stale-" + d
		}
		if err := st.WriteDerivation(id, d, hash, struct{}{}, store.Stamped[struct{}](nil)); err != nil {
			t.Fatalf("WriteDerivation(%s): %v", d, err)
		}
	}
}

// writeTestFloors writes the match's map floor file (a changed floor hash is the
// input only Replay copies).
func writeTestFloors(t *testing.T, st *store.Store, id int64) {
	t.Helper()
	mt, err := st.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	p := floorlearn.FloorsPath(renderDirFunc(), mt.Map)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	f := &floors.File{Cell: 16, OffX: 8, OffY: 8, Floors: 1,
		Columns: []floors.Column{{GX: 0, GY: 0, Heights: []int32{0}, Floors: []uint32{0}}}}
	if err := floors.WriteFile(p, f); err != nil {
		t.Fatalf("write floors: %v", err)
	}
}

// TestReconcileRepublishesOnFloorChangeWhenDerivationsCurrent: a floor-file
// rewrite with no new derivation changes leaves the stream stale in its floor
// hash only. Reconcile rebuilds it from the store and publishes it current with
// the new fingerprint and the new floors.
func TestReconcileRepublishesOnFloorChangeWhenDerivationsCurrent(t *testing.T) {
	st, id, dir := streamFixture(t)
	stampDerivations(t, st, id, "")
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("PublishAnalysis: %v", err)
	}
	before := metaState(t, dir)
	writeTestFloors(t, st, id)
	if err := ReconcileAnalysisStreams(st, nil); err != nil {
		t.Fatalf("ReconcileAnalysisStreams: %v", err)
	}
	fp, err := AnalysisFingerprint(st, id)
	if err != nil {
		t.Fatalf("AnalysisFingerprint: %v", err)
	}
	s := metaState(t, dir)
	if s == nil || s.State != sidecar.AnalysisCurrent || s.Fingerprint != fp || fp == before.Fingerprint {
		t.Fatalf("after reconcile: state %+v, want current with the new fingerprint %q (was %q)", s, fp, before.Fingerprint)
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
	if doc.Fingerprint != fp || string(doc.Floors) == "null" {
		t.Errorf("stream: fingerprint %q floors %s, want %q and the floor document", doc.Fingerprint, doc.Floors, fp)
	}
}

// TestReconcileStaleDerivationStaysPending: a derivation the stream copies that
// is not current (stamped under another value) is never published from; the
// match stays pending for its recompute.
func TestReconcileStaleDerivationStaysPending(t *testing.T) {
	st, id, dir := streamFixture(t)
	stampDerivations(t, st, id, "KillCredit")
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("PublishAnalysis: %v", err)
	}
	writeTestFloors(t, st, id)
	raw, err := sidecar.ReadAnalysis(dir)
	if err != nil {
		t.Fatalf("ReadAnalysis: %v", err)
	}
	if err := ReconcileAnalysisStreams(st, nil); err != nil {
		t.Fatalf("ReconcileAnalysisStreams: %v", err)
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisPending {
		t.Fatalf("stale derivation: state %+v, want pending", s)
	}
	after, err := sidecar.ReadAnalysis(dir)
	if err != nil {
		t.Fatalf("ReadAnalysis after: %v", err)
	}
	if string(after) != string(raw) {
		t.Errorf("a stream was rewritten under a stale derivation")
	}
}

// TestReconcileUnchangedFingerprintNotRewritten: a stream current under the live
// fingerprint is left untouched (no rewrite, same mtime).
func TestReconcileUnchangedFingerprintNotRewritten(t *testing.T) {
	st, id, dir := streamFixture(t)
	stampDerivations(t, st, id, "")
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("PublishAnalysis: %v", err)
	}
	path := filepath.Join(dir, "analysis.json")
	old := time.Date(2000, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := ReconcileAnalysisStreams(st, nil); err != nil {
		t.Fatalf("ReconcileAnalysisStreams: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	now, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(old) || string(now) != string(raw) {
		t.Errorf("an unchanged stream was rewritten (mtime %v, want %v)", info.ModTime(), old)
	}
}

// TestReconcileDefersToInFlightRecompute: a recompute holds the compute lock and
// has marked the match pending. Reconcile waits for the lock and does not
// publish over the run; once the run publishes, reconcile judges the match
// again and leaves its stream alone.
func TestReconcileDefersToInFlightRecompute(t *testing.T) {
	st, id, dir := streamFixture(t)
	stampDerivations(t, st, id, "")
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("PublishAnalysis: %v", err)
	}
	writeTestFloors(t, st, id)
	lock := &sync.Mutex{}
	lock.Lock()
	if err := MarkAnalysisPending(id); err != nil {
		t.Fatalf("MarkAnalysisPending: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- ReconcileAnalysisStreams(st, lock) }()
	time.Sleep(100 * time.Millisecond)
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisPending {
		t.Fatalf("reconcile published while the recompute held the lock: %+v", s)
	}
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("the recompute's publish: %v", err)
	}
	want, err := os.ReadFile(filepath.Join(dir, "analysis.json"))
	if err != nil {
		t.Fatal(err)
	}
	lock.Unlock()
	if err := <-done; err != nil {
		t.Fatalf("ReconcileAnalysisStreams: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "analysis.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("reconcile rewrote the stream over the recompute's publish")
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisCurrent {
		t.Fatalf("after the recompute and reconcile: state %+v, want current", s)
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
	if bad.sub != 4 || bad.cat != "" {
		t.Errorf("unparseable detail: %+v", bad)
	}
	// An unknown category sorts as unknown (4), never as a kit (3).
	unknown := dropPayloadOf(`{"cat":"knife"}`)
	if unknown.sub != 4 || unknown.cat != "knife" {
		t.Errorf("unknown category: %+v, want sub 4", unknown)
	}
}

// TestStreamFingerprintMovesWithEachInput: every input the stream's content
// depends on moves its fingerprint: the stream and floor builder versions, the
// tick rate, each kit threshold, each stream derivation (DamageCredit included)
// and the floor file. A stored stream under the old fingerprint is then stale.
func TestStreamFingerprintMovesWithEachInput(t *testing.T) {
	base := streamInputs{
		Derivations: map[string]string{
			"KillCredit": "kc", "DamageCredit": "dc", "DeathDrops": "dd", store.EncounterBuildDerivation: "eb", "TeamSides": "ts",
		},
		TickRate:            64,
		Thresholds:          map[string]float64{"KIT_LAMBDA": 5, "KIT_MATCH_MAX": 4096},
		FloorHash:           "floor",
		FloorScan:           "scan",
		SmokeRule:           smokerule.RuleVersion,
		DoorRule:            doorrule.RuleVersion,
		StreamVersion:       sidecar.AnalysisStreamVersion,
		FloorBuilderVersion: floorlearn.ElevationBuildVersion,
	}
	fp := base.fingerprint()
	cases := map[string]func(in *streamInputs){
		"stream version":        func(in *streamInputs) { in.StreamVersion++ },
		"floor builder version": func(in *streamInputs) { in.FloorBuilderVersion++ },
		"floor scan":            func(in *streamInputs) { in.FloorScan = "scan2" },
		"tick rate":             func(in *streamInputs) { in.TickRate = 128 },
		"KIT_LAMBDA":            func(in *streamInputs) { in.Thresholds["KIT_LAMBDA"]++ },
		"KIT_MATCH_MAX":         func(in *streamInputs) { in.Thresholds["KIT_MATCH_MAX"]++ },
		"DamageCredit":          func(in *streamInputs) { in.Derivations["DamageCredit"] = "dc2" },
		"KillCredit":            func(in *streamInputs) { in.Derivations["KillCredit"] = "kc2" },
		"DeathDrops":            func(in *streamInputs) { in.Derivations["DeathDrops"] = "dd2" },
		"EncounterBuild":        func(in *streamInputs) { in.Derivations[store.EncounterBuildDerivation] = "eb2" },
		"floor file":            func(in *streamInputs) { in.FloorHash = "floor2" },
		"smoke rule":            func(in *streamInputs) { in.SmokeRule++ },
		"door rule":             func(in *streamInputs) { in.DoorRule++ },
		"TeamSides":             func(in *streamInputs) { in.Derivations["TeamSides"] = "ts2" },
	}
	for name, mut := range cases {
		in := base
		in.Derivations = maps.Clone(base.Derivations)
		in.Thresholds = maps.Clone(base.Thresholds)
		mut(&in)
		if in.fingerprint() == fp {
			t.Errorf("changing %s moved no stream fingerprint", name)
		}
	}
	if !slices.Contains(analysisFingerprintDerivations, "TeamSides") {
		t.Errorf("TeamSides is read by the teams block but not fingerprinted: %v", analysisFingerprintDerivations)
	}
	if !slices.Contains(analysisFingerprintDerivations, "DamageCredit") {
		t.Errorf("DamageCredit is read by the stats block but not fingerprinted: %v", analysisFingerprintDerivations)
	}
}

// TestLiveStreamInputsReadTheRegistry: the live inputs carry the kit thresholds
// from the registry and DamageCredit's live fingerprint, and AnalysisFingerprint
// is their fingerprint.
func TestLiveStreamInputsReadTheRegistry(t *testing.T) {
	st, id, _ := streamFixture(t)
	in, err := liveStreamInputs(st, analysisFingerprintsByRate{}, map[string]string{}, id)
	if err != nil {
		t.Fatalf("liveStreamInputs: %v", err)
	}
	if in.Thresholds["KIT_LAMBDA"] != thresholds.KitLambda || in.Thresholds["KIT_MATCH_MAX"] != thresholds.KitMatchMax {
		t.Errorf("kit thresholds %v, want the registry's %v and %v", in.Thresholds, thresholds.KitLambda, thresholds.KitMatchMax)
	}
	if in.Derivations["DamageCredit"] == "" {
		t.Errorf("no live DamageCredit fingerprint")
	}
	mt, err := st.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	if in.TickRate != mt.TickRate || in.StreamVersion != sidecar.AnalysisStreamVersion || in.FloorBuilderVersion != floorlearn.ElevationBuildVersion {
		t.Errorf("inputs %+v do not carry the match's tick rate and the versions", in)
	}
	fp, err := AnalysisFingerprint(st, id)
	if err != nil {
		t.Fatalf("AnalysisFingerprint: %v", err)
	}
	if fp != in.fingerprint() {
		t.Errorf("AnalysisFingerprint %q is not the live inputs' fingerprint %q", fp, in.fingerprint())
	}
}

// TestStreamVersionBumpRepublishes: a stream built under the previous stream
// version is not current under the live fingerprint. With every derivation it
// copies current, the reconcile republishes it under the new fingerprint.
func TestStreamVersionBumpRepublishes(t *testing.T) {
	st, id, dir := streamFixture(t)
	stampDerivations(t, st, id, "")
	in, err := liveStreamInputs(st, analysisFingerprintsByRate{}, map[string]string{}, id)
	if err != nil {
		t.Fatalf("liveStreamInputs: %v", err)
	}
	in.StreamVersion--
	old := in.fingerprint()
	if err := sidecar.SetAnalysisState(dir, sidecar.AnalysisState{State: sidecar.AnalysisCurrent, Fingerprint: old}); err != nil {
		t.Fatalf("SetAnalysisState: %v", err)
	}
	if err := ReconcileAnalysisStreams(st, nil); err != nil {
		t.Fatalf("ReconcileAnalysisStreams: %v", err)
	}
	live, err := AnalysisFingerprint(st, id)
	if err != nil {
		t.Fatalf("AnalysisFingerprint: %v", err)
	}
	if s := metaState(t, dir); s == nil || s.State != sidecar.AnalysisCurrent || s.Fingerprint != live || live == old {
		t.Fatalf("after the version bump: state %+v, want current under %q (was %q)", s, live, old)
	}
}

// TestAnalysisCurrentOnlyAfterPublish: the import's ready gate reads AnalysisCurrent.
// Only a publish that wrote the stream reads current: a fresh match (no analysis
// block), a pending mark, and a publish that wrote nothing (no meta.json) all read
// not current, and the publish that lands flips it.
func TestAnalysisCurrentOnlyAfterPublish(t *testing.T) {
	st, id, dir := streamFixture(t)
	if ok, err := AnalysisCurrent(id); err != nil || ok {
		t.Fatalf("before any publish: AnalysisCurrent = %v, %v; want false", ok, err)
	}
	if err := MarkAnalysisPending(id); err != nil {
		t.Fatalf("MarkAnalysisPending: %v", err)
	}
	if ok, err := AnalysisCurrent(id); err != nil || ok {
		t.Fatalf("pending: AnalysisCurrent = %v, %v; want false", ok, err)
	}
	// A publish with no meta.json writes nothing and returns nil: it must not read current.
	if err := os.Remove(filepath.Join(dir, sidecar.MetaName)); err != nil {
		t.Fatal(err)
	}
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("PublishAnalysis without meta: %v", err)
	}
	if ok, err := AnalysisCurrent(id); err != nil || ok {
		t.Fatalf("publish with no sidecar: AnalysisCurrent = %v, %v; want false", ok, err)
	}
	if err := os.WriteFile(filepath.Join(dir, sidecar.MetaName), []byte(`{"tickRate":64,"map":"de_test"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MarkAnalysisPending(id); err != nil {
		t.Fatalf("MarkAnalysisPending: %v", err)
	}
	if err := PublishAnalysis(st, id); err != nil {
		t.Fatalf("PublishAnalysis: %v", err)
	}
	if ok, err := AnalysisCurrent(id); err != nil || !ok {
		t.Fatalf("after publish: AnalysisCurrent = %v, %v; want true", ok, err)
	}
}
