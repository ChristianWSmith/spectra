package commseg

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/asidecar"
	"github.com/ChristianWSmith/spectra/internal/extract"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// stepFixture is one match with the given voice status. A present match gets an analysis
// sidecar under matchesDir holding the voice facts, the playing participant and one round.
func stepFixture(t *testing.T, status string, facts []extract.VoiceFact) (*store.Store, int64, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "commseg.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	matchesDir := t.TempDir()
	id, err := st.CreateMatchRow("/d/commseg.dem", "sha-commseg", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	em := &models.ExtractedMatch{
		Match:  models.Match{ID: id, Path: "/d/commseg.dem", SHA256: "sha-commseg", TickRate: 64, DurationTicks: 5000, Map: "de_cache"},
		Rounds: []models.Round{{MatchID: id, Number: 1, StartTick: 0}},
		Voice:  models.VoiceProvenance{Status: status, Chunks: len(facts)},
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if status == models.VoicePresent {
		dir := filepath.Join(matchesDir, strconv.FormatInt(id, 10))
		w := asidecar.NewWriter(dir)
		for _, f := range facts {
			if err := w.AddVoice(f); err != nil {
				t.Fatalf("AddVoice: %v", err)
			}
		}
		// One counted tick with the speaker as a playing participant.
		if err := w.AddTicks(10, 1, []models.TickSample{{SteamID: "7", Alive: true, HasPosition: true}}); err != nil {
			t.Fatalf("AddTicks: %v", err)
		}
		if _, err := w.Close(); err != nil {
			t.Fatalf("analysis close: %v", err)
		}
	}
	return st, id, matchesDir
}

// TestStepFreshStaleAndRestamped covers one present match: the first step builds the rows
// and the stamp, a second step leaves it alone, and a stamp that no longer matches the
// fingerprint makes the step rebuild it.
func TestStepFreshStaleAndRestamped(t *testing.T) {
	st, id, dir := stepFixture(t, models.VoicePresent, []extract.VoiceFact{
		{Tick: 10, Speaker: 7}, {Tick: 12, Speaker: 7}, {Tick: 200, Speaker: 7},
	})
	src := Source{MatchesDir: dir}

	built, err := Step(st, id, src)
	if err != nil || !built {
		t.Fatalf("first step: built=%v err=%v, want built", built, err)
	}
	got, err := st.CommSegments(id)
	if err != nil {
		t.Fatalf("CommSegments: %v", err)
	}
	// The only counted tick is 10, so neither segment's grid point (tick 0, tick 192) has a sample.
	want := []models.CommSegment{
		{Round: 1, SteamID: "7", StartTick: 10, EndTick: 12, ChunkCount: 2, PosStatus: models.PosNoSample},
		{Round: 1, SteamID: "7", StartTick: 200, EndTick: 200, ChunkCount: 1, PosStatus: models.PosNoSample},
	}
	if len(got) != len(want) || !sameSegment(got[0], want[0]) || !sameSegment(got[1], want[1]) {
		t.Fatalf("rows = %+v, want %+v", got, want)
	}
	if built, err := Step(st, id, src); err != nil || built {
		t.Fatalf("second step on a fresh match: built=%v err=%v, want no build", built, err)
	}

	// Restamp with a value that is not the fingerprint: the match is stale and rebuilt.
	if err := st.WriteDerivation(id, store.CommSegmentsDerivation, "old", []models.CommSegment(nil),
		store.Stamped(store.ReplaceCommSegmentsTx)); err != nil {
		t.Fatalf("WriteDerivation: %v", err)
	}
	if stale, err := Stale(st, id); err != nil || !stale {
		t.Fatalf("stale stamp: stale=%v err=%v, want stale", stale, err)
	}
	if built, err := Step(st, id, src); err != nil || !built {
		t.Fatalf("step on a stale match: built=%v err=%v, want built", built, err)
	}
	if got, _ := st.CommSegments(id); len(got) != 2 {
		t.Fatalf("reprocess rows = %d, want 2 (replaced, not appended)", len(got))
	}
	fp, err := analytics.CommSegmentsFingerprint()
	if err != nil {
		t.Fatalf("CommSegmentsFingerprint: %v", err)
	}
	if stamp, ok, _ := st.DerivationStamp(id, store.CommSegmentsDerivation); !ok || stamp != fp {
		t.Fatalf("stamp = %q (ok %v), want the fingerprint", stamp, ok)
	}
}

// TestStepAbsentAndUnknownStampWithoutRows: a match with no voice writes zero rows and a
// current stamp, so it is not stale for ever, and the step never opens its analysis file.
func TestStepAbsentAndUnknownStampWithoutRows(t *testing.T) {
	for _, status := range []string{models.VoiceAbsent, models.VoiceUnknown} {
		st, id, _ := stepFixture(t, status, nil)
		src := Source{MatchesDir: t.TempDir()} // no analysis file exists here
		built, err := Step(st, id, src)
		if err != nil || !built {
			t.Fatalf("%s: first step built=%v err=%v", status, built, err)
		}
		if got, _ := st.CommSegments(id); len(got) != 0 {
			t.Fatalf("%s: rows = %d, want 0", status, len(got))
		}
		if built, err := Step(st, id, src); err != nil || built {
			t.Fatalf("%s: second step built=%v err=%v, want current", status, built, err)
		}
	}
}

// TestStepPresentWithoutAnalysisFileFails: a present match whose analysis file is gone fails
// with the re-import error (asidecar.Unreadable), as the encounter build does.
func TestStepPresentWithoutAnalysisFileFails(t *testing.T) {
	st, id, dir := stepFixture(t, models.VoicePresent, []extract.VoiceFact{{Tick: 10, Speaker: 7}})
	if err := os.RemoveAll(filepath.Join(dir, strconv.FormatInt(id, 10))); err != nil {
		t.Fatalf("remove analysis dir: %v", err)
	}
	_, err := Step(st, id, Source{MatchesDir: dir})
	if err == nil {
		t.Fatal("step with no analysis file succeeded, want an error")
	}
	if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, asidecar.ErrCorrupt) {
		t.Fatalf("error = %v, want the unreadable analysis error", err)
	}
	if stamp, ok, _ := st.DerivationStamp(id, store.CommSegmentsDerivation); ok {
		t.Fatalf("a failed run left a stamp %q", stamp)
	}
}

// TestStepDeleteRemovesRows: deleting the match's data leaves no comm_segments rows behind.
func TestStepDeleteRemovesRows(t *testing.T) {
	st, id, dir := stepFixture(t, models.VoicePresent, []extract.VoiceFact{{Tick: 10, Speaker: 7}})
	if _, err := Step(st, id, Source{MatchesDir: dir}); err != nil {
		t.Fatalf("step: %v", err)
	}
	if got, _ := st.CommSegments(id); len(got) != 1 {
		t.Fatalf("rows before delete = %d, want 1", len(got))
	}
	if err := st.DeleteMatchData(id); err != nil {
		t.Fatalf("DeleteMatchData: %v", err)
	}
	if got, _ := st.CommSegments(id); len(got) != 0 {
		t.Fatalf("rows after delete = %d, want 0", len(got))
	}
}

// sameSegment compares two segments including their anchors (pointers by value).
func sameSegment(a, b models.CommSegment) bool {
	if a.Round != b.Round || a.SteamID != b.SteamID || a.StartTick != b.StartTick || a.EndTick != b.EndTick ||
		a.ChunkCount != b.ChunkCount || a.PosStatus != b.PosStatus {
		return false
	}
	return sameFloat(a.AnchorX, b.AnchorX) && sameFloat(a.AnchorY, b.AnchorY) && sameFloat(a.AnchorZ, b.AnchorZ) &&
		sameString(a.AnchorZone, b.AnchorZone)
}

func sameFloat(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func sameString(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
