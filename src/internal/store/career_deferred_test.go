package store

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// TestCareerDeferredFlushEqualsSequential is the deferred variant of the
// coalescing equality proof: the same library, but every import goes through
// its real publish point (SetMatchStatusAnalyzed) and nothing reads the
// rollup between imports, so the whole library's rebuild is owed until the
// first read. It must leave the same player_career rows and the same
// invalidated career metric rows as the sequential reference.
func TestCareerDeferredFlushEqualsSequential(t *testing.T) {
	ref := openMem(t)
	ManualWriteback(t)
	def := openMem(t)

	players := []string{"100", "200", "300", "400"}
	seed := func(s *Store) int64 {
		career := touchedMetric(t, s, "career_deferred", "profile",
			"SELECT :steam_id AS subject_key, '' AS dim, (SELECT pc.longest_win_streak FROM player_career pc WHERE pc.steam_id = :steam_id) AS value",
			[]string{"player_career"})
		for _, p := range players {
			own := []RawMetricRow{{SubjectKey: p, Dim: "", Value: ptrFloat(1)}}
			if err := s.ReplaceRawMetricValues(career.ID, career.Version, RawScope{SteamID: p}, own); err != nil {
				t.Fatalf("seed: %v", err)
			}
		}
		return career.ID
	}
	refMetric := seed(ref)
	defMetric := seed(def)

	for i, m := range coalesceLibrary {
		id := saveCoalesceMatch(t, ref, i, m)
		roster := rosterOf(m)
		if err := ref.RebuildCareerFor(roster); err != nil {
			t.Fatalf("reference analysis rebuild: %v", err)
		}
		if _, err := ref.GetCareer(roster[0]); err != nil {
			t.Fatalf("fence: %v", err)
		}
		if err := ref.SetMatchStatus(id, models.StatusReady, ""); err != nil {
			t.Fatalf("reference ready flip: %v", err)
		}
	}
	want := coalesceSnapshot(t, ref, refMetric, players)

	// DEFERRED: each import publishes through SetMatchStatusAnalyzed, which
	// only marks its roster owed. No rebuild is enqueued until the snapshot's
	// first fenced read.
	for i, m := range coalesceLibrary {
		id := saveCoalesceMatch(t, def, i, m)
		if err := def.SetMatchStatusAnalyzed(id, models.StatusReady, ""); err != nil {
			t.Fatalf("analyzed ready flip: %v", err)
		}
	}
	if n := playerCareerRows(t, def); n != 0 {
		t.Fatalf("player_career rows = %d before any read, want 0 (the rebuild is owed)", n)
	}
	if n := len(def.careerDirty); n != 4 {
		t.Fatalf("dirty players = %d, want the library's 4", n)
	}
	got := coalesceSnapshot(t, def, defMetric, players)

	if got != want {
		t.Errorf("deferred flush differs from sequential reference\nwant:\n%s\ngot:\n%s", want, got)
	}
	if len(def.careerDirty) != 0 {
		t.Errorf("dirty set = %d after the read, want flushed", len(def.careerDirty))
	}
}

// TestDeferredCareerReadSeesFlushedRollup: a profile read after two imports
// returns the rollup over both, with no stale read, even though nothing
// flushed between the imports.
func TestDeferredCareerReadSeesFlushedRollup(t *testing.T) {
	ManualWriteback(t)
	s := openMem(t)
	for i := 0; i < 2; i++ {
		id := saveCoalesceMatch(t, s, i, coalesceLibrary[i])
		if err := s.SetMatchStatusAnalyzed(id, models.StatusReady, ""); err != nil {
			t.Fatalf("publish %d: %v", i, err)
		}
	}
	if len(s.careerDirty) == 0 {
		t.Fatalf("the imports marked nothing owed")
	}
	c, err := s.GetCareer("100")
	if err != nil {
		t.Fatalf("GetCareer(100): %v", err)
	}
	// Player 100 is on both rosters and won both: eq1 (ct, score 2-1) and eq2
	// (t side, score 0-1).
	if c.Matches != 2 || c.Wins != 2 {
		t.Errorf("career 100 = matches %d wins %d, want 2/2", c.Matches, c.Wins)
	}
	if len(s.careerDirty) != 0 {
		t.Errorf("the read did not flush the owed rebuild")
	}
}

// TestDeferredCareerFlushedAtSeal: the quit path's seal applies the owed
// rebuild before admission closes. TrySeal (the fast path) must refuse while
// it is owed, and after Seal the rollup is in the database, not lost in the
// writer's discard of pending Derived ops.
func TestDeferredCareerFlushedAtSeal(t *testing.T) {
	ManualWriteback(t)
	s := openMem(t)
	id := saveCoalesceMatch(t, s, 0, coalesceLibrary[0])
	if err := s.SetMatchStatusAnalyzed(id, models.StatusReady, ""); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if s.TrySeal() {
		t.Fatalf("TrySeal succeeded with a rollup owed; the fast path must refuse")
	}
	s.Seal()
	if n := playerCareerRows(t, s); n == 0 {
		t.Fatalf("Seal dropped the owed rebuild: player_career has no rows")
	}
	if len(s.careerDirty) != 0 {
		t.Errorf("dirty set = %d after Seal, want flushed", len(s.careerDirty))
	}
}

// TestDeferredCareerFlushedAtClose: a file-backed store closed with a rollup
// owed applies it before the writer drains, so a reopen reads the rollup.
func TestDeferredCareerFlushedAtClose(t *testing.T) {
	ManualWriteback(t)
	path := t.TempDir() + "/spectra.db"
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	id := saveCoalesceMatch(t, s, 0, coalesceLibrary[0])
	if err := s.SetMatchStatusAnalyzed(id, models.StatusReady, ""); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	r, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	c, err := r.GetCareer("100")
	if err != nil {
		t.Fatalf("GetCareer after reopen: %v", err)
	}
	if c.Matches != 1 {
		t.Errorf("career 100 after reopen = matches %d, want 1 (the owed rebuild lost at Close)", c.Matches)
	}
}
