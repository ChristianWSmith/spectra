package analytics

// Tick-rate freshness of the published analysis fingerprints: analysis
// stamps each match's derivations at THAT match's tick rate (compute fills
// cfg.TickRate from the match row), so the published "current" fingerprint a
// stamp is judged against must be the one computed for the match's own rate.
// A demo recorded at any rate other than the default otherwise reads
// out-of-date forever, while a default-rate match keeps its behavior.

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/encounter"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// seedTickRateMatch stores tradeFixture under a unique path/sha at tickRate,
// flips it ready and returns its id: one store holds matches at several
// rates, which is the library shape a publish has to cover.
func seedTickRateMatch(t *testing.T, st *store.Store, name string, tickRate float64) int64 {
	t.Helper()
	em := tradeFixture()
	em.Match.Path = "/d/" + name + ".dem"
	em.Match.SHA256 = "sha-" + name
	em.Match.TickRate = tickRate
	em.Voice = models.VoiceProvenance{Status: models.VoiceAbsent}
	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	// Import writes the encounter windows and their EncounterBuild stamp;
	// ComputeContextDeferCareer never does, so the fixture stands in for the import step.
	fp, err := EncounterBuildFingerprintFor(encounter.DefaultRuleCanonical())
	if err != nil {
		t.Fatalf("EncounterBuildFingerprint: %v", err)
	}
	if err := saveEncounterWindowsForTest(st, id, nil, fp); err != nil {
		t.Fatalf("SaveEncounterWindows: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	return id
}

// behindMatches counts the rows the library's behind facet lists.
func behindMatches(t *testing.T, st *store.Store) int {
	t.Helper()
	n, err := st.CountMatches("", store.MatchListFilter{Behind: true})
	if err != nil {
		t.Fatalf("CountMatches(behind): %v", err)
	}
	return n
}

// stampTalkSegments writes the CommSegments stamp an import's talk-segment step writes
// before the compute pass (no voice here, so no rows).
func stampTalkSegments(t *testing.T, st *store.Store, id int64) {
	t.Helper()
	cfp, err := CommSegmentsFingerprint()
	if err != nil {
		t.Fatalf("CommSegmentsFingerprint: %v", err)
	}
	if err := st.WriteDerivation(id, store.CommSegmentsDerivation, cfp, []models.CommSegment(nil), store.Stamped(store.ReplaceCommSegmentsTx)); err != nil {
		t.Fatalf("stamp the talk segments: %v", err)
	}
}

// publishedTickRates reads the distinct tick rates the last publish wrote
// rows for, straight from the published-fingerprint table.
func publishedTickRates(t *testing.T, st *store.Store) []float64 {
	t.Helper()
	res, err := st.RunReadOnly(`SELECT DISTINCT tick_rate FROM analysis_fingerprints ORDER BY tick_rate`, nil, 16, 0)
	if err != nil {
		t.Fatalf("read published tick rates: %v", err)
	}
	out := make([]float64, 0, len(res.Rows))
	for _, row := range res.Rows {
		switch v := row[0].(type) {
		case float64:
			out = append(out, v)
		case int64:
			out = append(out, float64(v))
		default:
			t.Fatalf("published tick_rate has type %T (%v)", row[0], row[0])
		}
	}
	return out
}

// TestPublishedFingerprintsMatchEachMatchTickRate pins the tick-rate
// dimension end to end: both matches are analyzed under the stored rules
// (ComputeContextDeferCareer stamps each at its own rate), the startup publish runs, and the
// behind facet lists NOTHING — the 128-tick match reads fresh at its own
// rate and the default-rate match keeps its behavior.
func TestPublishedFingerprintsMatchEachMatchTickRate(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "tickratefreshness.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	defaultID := seedTickRateMatch(t, st, "tickrate-default", 0)
	otherID := seedTickRateMatch(t, st, "tickrate-128", 128)

	in, err := st.GetAnalysisInput()
	if err != nil {
		t.Fatalf("GetAnalysisInput: %v", err)
	}
	cfg := ConfigFrom(in.Config, in.Buy, 0) // ComputeContextDeferCareer fills each match's rate from its row
	for _, id := range []int64{defaultID, otherID} {
		stampTalkSegments(t, st, id)
		if err := ComputeContextDeferCareer(context.Background(), st, id, cfg, nil); err != nil {
			t.Fatalf("ComputeContextDeferCareer(%d): %v", id, err)
		}
	}
	if err := PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	if n := behindMatches(t, st); n != 0 {
		t.Errorf("matches behind after analysis + publish = %d, want 0 (a 128-tick match must read fresh at its own rate)", n)
	}
}

// TestRuleChangeSendsNonDefaultRateMatchBehind pins the other direction of
// the tick-rate dimension: a rule save that moves a derivation input (the
// trade window) republishes the fingerprint at the match's OWN rate, so the
// 128-tick match — fresh a moment ago — reads behind again. The default row
// ships even though this library holds only a non-default-rate match.
func TestRuleChangeSendsNonDefaultRateMatchBehind(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "tickraterulesave.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id := seedTickRateMatch(t, st, "tickrate-rulesave", 128)

	in, err := st.GetAnalysisInput()
	if err != nil {
		t.Fatalf("GetAnalysisInput: %v", err)
	}
	stampTalkSegments(t, st, id)
	if err := ComputeContextDeferCareer(context.Background(), st, id, ConfigFrom(in.Config, in.Buy, 0), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}
	if err := PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	if n := behindMatches(t, st); n != 0 {
		t.Fatalf("matches behind after analysis + publish = %d, want 0", n)
	}
	// The publish covers the default rate even though no match sits there.
	if got := publishedTickRates(t, st); len(got) != 2 || got[0] != 64 || got[1] != 128 {
		t.Fatalf("published tick rates = %v, want [64 128] (the default row always ships)", got)
	}

	// A rule save moving a tick-rate-declared input.
	next := in.Config
	next.TradeWindowS += 1
	nextIn := store.AnalysisInput{Config: next, Loadouts: in.Loadouts, Buy: in.Buy}
	fps, err := LiveFingerprintsByRate(st, nextIn)
	if err != nil {
		t.Fatalf("LiveFingerprintsByRate: %v", err)
	}
	if _, _, err := st.SetConfig(next, in.Loadouts, fps); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if n := behindMatches(t, st); n != 1 {
		t.Errorf("matches behind after the rule save = %d, want 1 (the 128-tick match, at its own rate)", n)
	}
}

// TestPublishEmitsEveryTickRateInTheLibrary pins the publish side: with
// matches at the default rate and at 128 in the library, one publish writes
// fingerprint rows for BOTH rates (the default row always ships, so a
// default-rate match keeps reading the default-rate fingerprint).
func TestPublishEmitsEveryTickRateInTheLibrary(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "tickratepublishrates.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedTickRateMatch(t, st, "publishrates-default", 0)
	seedTickRateMatch(t, st, "publishrates-128", 128)
	if err := PublishLiveFingerprints(st); err != nil {
		t.Fatalf("PublishLiveFingerprints: %v", err)
	}
	got := publishedTickRates(t, st)
	want := []float64{64, 128}
	if len(got) != len(want) {
		t.Fatalf("published tick rates = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("published tick rates = %v, want %v", got, want)
			break
		}
	}
}
