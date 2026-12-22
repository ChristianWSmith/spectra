package store

import (
	"context"
	"errors"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// encounterWin is one window with one encounter, enough for the writer's rows.
func encounterWin() []models.EncounterWindow {
	return []models.EncounterWindow{{
		Round: 1, P1: "100", P2: "200", StartTick: 1, EndTick: 60,
		Encounters: []models.Encounter{{Shooter: "100", Enemy: "200", StartTick: 1, EndTick: 60, SeedTick: 1}},
	}}
}

// dropBuildStamp removes the match's EncounterBuild stamp, so the test starts
// from a match that was never built under the encounter rule.
func dropBuildStamp(t *testing.T, s *Store, matchID int64) {
	t.Helper()
	if _, err := s.db.Exec(`DELETE FROM match_derivation_stamps WHERE match_id = ? AND derivation = ?`,
		matchID, EncounterBuildDerivation); err != nil {
		t.Fatalf("drop the build stamp: %v", err)
	}
}

// The EncounterBuild stamp is written in the same transaction as the rows: a
// save stamps the build it was given, and the stamp reads current only under
// that same live fingerprint.
func TestEncounterWindowsWriteStampsBuildWithRows(t *testing.T) {
	s := mustOpenMemory(t)
	m := seedReadyMatch(t, s, "enc-stamp-rows")
	dropBuildStamp(t, s, m) // the fixture's analyze-stage stamps include it
	if stale, err := s.EncounterBuildStale(m); err != nil || !stale {
		t.Fatalf("EncounterBuildStale before any save = %v, %v; want stale (never built)", stale, err)
	}
	if err := saveEncounterWindowsForTest(s, m, encounterWin(), "eb-v1"); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	got, ok, err := s.DerivationStamp(m, EncounterBuildDerivation)
	if err != nil || !ok || got != "eb-v1:geo" {
		t.Fatalf("EncounterBuild stamp = %q (%v, %v), want eb-v1:geo", got, ok, err)
	}
	if err := s.PublishFingerprints(map[string]string{EncounterBuildDerivation: "eb-v1"}); err != nil {
		t.Fatalf("PublishFingerprints: %v", err)
	}
	if stale, err := s.EncounterBuildStale(m); err != nil || stale {
		t.Errorf("EncounterBuildStale under the matching fingerprint = %v, %v; want current", stale, err)
	}
	if err := s.PublishFingerprints(map[string]string{EncounterBuildDerivation: "eb-v2"}); err != nil {
		t.Fatalf("PublishFingerprints(v2): %v", err)
	}
	if stale, err := s.EncounterBuildStale(m); err != nil || !stale {
		t.Errorf("EncounterBuildStale after the build bump = %v, %v; want stale", stale, err)
	}
}

// A failing stamp write rolls the rows back with it: no encounter rows and no
// stamp for the match, so a stamp exists exactly when the rows committed.
func TestEncounterWindowsWriteFailedStampLeavesNoRows(t *testing.T) {
	s := mustOpenMemory(t)
	m := seedReadyMatch(t, s, "enc-stamp-fail")
	dropBuildStamp(t, s, m)
	if _, err := s.db.Exec(`CREATE TRIGGER fail_build_stamp BEFORE INSERT ON match_derivation_stamps
		BEGIN SELECT RAISE(ABORT, 'stamp refused'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	if err := saveEncounterWindowsForTest(s, m, encounterWin(), "eb-v1"); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	// The refused apply drops the write (write-back plan §4.4): the error no
	// longer reaches the caller, so the chain fence reports it — ErrDropped,
	// exactly as the write's own failure did.
	if err := s.FenceDerivations(context.Background(), m, EncounterBuildDerivation); !errors.Is(err, writeback.ErrDropped) {
		t.Fatalf("fence after a refused stamp = %v, want ErrDropped", err)
	}
	for _, tbl := range []string{"encounter_windows", "encounters", "encounter_window_samples"} {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM `+tbl+` WHERE match_id = ?`, m).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", tbl, err)
		}
		if n != 0 {
			t.Errorf("%s has %d rows after a failed save, want 0 (rolled back)", tbl, n)
		}
	}
	if _, ok, err := s.DerivationStamp(m, EncounterBuildDerivation); err != nil || ok {
		t.Errorf("EncounterBuild stamp after a failed save = %v (%v), want none", ok, err)
	}
}

// Only the encounter readers go behind on a build bump: the metric reading the
// encounter tables is judged stale through its EncounterBuild stamp; a metric
// over kill_credit keeps its fresh rows. The match itself is behind (the
// behind facet reads every stamped derivation), and a re-parse's save under
// the new build clears it: Reprocess is the fix, not ComputeContextDeferCareer.
func TestEncounterBuildBumpMarksOnlyEncounterReadersBehind(t *testing.T) {
	s := mustOpenMemory(t)
	m := seedReadyMatch(t, s, "enc-bump")
	fps := testFingerprints(models.AnalysisConfig{}, models.BuyLoadouts{})
	if err := s.PublishFingerprints(fps); err != nil {
		t.Fatalf("PublishFingerprints: %v", err)
	}
	stampMatchAt(t, s, m, fps)
	if err := saveEncounterWindowsForTest(s, m, encounterWin(), testEncounterBuild); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	enc := createRaw(t, s, "encounter_bump_reader",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM encounters WHERE match_id = :match_id",
		[]string{"encounters"})
	kc := createRaw(t, s, "kill_credit_bump_reader",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM kill_credit WHERE match_id = :match_id",
		[]string{"kill_credit"})
	for _, mr := range []models.MetricRow{enc, kc} {
		if err := s.ReplaceRawMetricValues(mr.ID, mr.Version, RawScope{MatchID: m}, nil); err != nil {
			t.Fatalf("ReplaceRawMetricValues(%s): %v", mr.Name, err)
		}
	}
	if c := coverageOf(t, s, enc.ID); c.Behind {
		t.Fatalf("encounter reader before the bump = %+v, want fresh", c)
	}

	bumped := map[string]string{}
	for k, v := range fps {
		bumped[k] = v
	}
	bumped[EncounterBuildDerivation] = "eb-v2"
	if err := s.PublishFingerprints(bumped); err != nil {
		t.Fatalf("PublishFingerprints(bumped): %v", err)
	}
	if c := coverageOf(t, s, enc.ID); !c.Behind {
		t.Errorf("encounter reader after the build bump = %+v, want behind", c)
	}
	if c := coverageOf(t, s, kc.ID); c.Behind {
		t.Errorf("kill_credit reader after the build bump = %+v, want fresh", c)
	}
	if n, err := s.CountMatches("", MatchListFilter{Behind: true}); err != nil || n != 1 {
		t.Errorf("behind matches after the build bump = %d (%v), want 1", n, err)
	}
	if stale, err := s.EncounterBuildStale(m); err != nil || !stale {
		t.Fatalf("EncounterBuildStale after the bump = %v, %v; want stale", stale, err)
	}

	// The re-parse: the import writes the rows and the stamp under the new build.
	if err := saveEncounterWindowsForTest(s, m, encounterWin(), "eb-v2"); err != nil {
		t.Fatalf("re-parse SaveEncounterWindows: %v", err)
	}
	if stale, err := s.EncounterBuildStale(m); err != nil || stale {
		t.Errorf("EncounterBuildStale after the re-parse = %v, %v; want current", stale, err)
	}
	if n, err := s.CountMatches("", MatchListFilter{Behind: true}); err != nil || n != 0 {
		t.Errorf("behind matches after the re-parse = %d (%v), want 0", n, err)
	}
}

// The EncounterBuild stamp folds in the map's geometry hash: a re-exported map
// (a new hash under the same rule fingerprint) makes its matches' stamps stale
// for the metric freshness check too, and the original hash makes them current.
func TestEncounterBuildStampFollowsMapGeometry(t *testing.T) {
	s := mustOpenMemory(t)
	m := seedReadyMatch(t, s, "enc-stamp-geo")
	if err := saveEncounterWindowsForTest(s, m, encounterWin(), "eb-geo"); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	if err := s.PublishFingerprints(map[string]string{EncounterBuildDerivation: "eb-geo"}); err != nil {
		t.Fatalf("PublishFingerprints: %v", err)
	}
	current := func() bool {
		ok, err := s.DerivationsCurrent(m, []string{EncounterBuildDerivation})
		if err != nil {
			t.Fatalf("DerivationsCurrent: %v", err)
		}
		return ok
	}
	if !current() {
		t.Fatal("the stamp under its own map hash reads stale")
	}
	mm, err := s.GetMatch(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PublishMapGeometryHash(mm.Map, "geo-reexported"); err != nil {
		t.Fatalf("PublishMapGeometryHash: %v", err)
	}
	if current() {
		t.Error("a re-exported map's stamp reads current for metrics; want stale")
	}
	if stale, err := s.EncounterBuildStale(m); err != nil || !stale {
		t.Errorf("EncounterBuildStale after the re-export = %v, %v; want stale", stale, err)
	}
	if err := s.PublishMapGeometryHash(mm.Map, testGeometryHash); err != nil {
		t.Fatalf("PublishMapGeometryHash(back): %v", err)
	}
	if !current() {
		t.Error("restoring the map's hash did not make the stamp current again")
	}
}
