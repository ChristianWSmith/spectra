package store

import (
	"slices"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// owedCareerStore returns a manual-writeback store with the first two
// coalesce matches published, so their rosters are owed a rebuild. The owed
// players are 100, 200 and 300 (eq1 and eq2 together), and nothing is
// enqueued yet.
func owedCareerStore(t *testing.T) *Store {
	t.Helper()
	ManualWriteback(t)
	s := openMem(t)
	for i := 0; i < 2; i++ {
		id := saveCoalesceMatch(t, s, i, coalesceLibrary[i])
		if err := s.SetMatchStatusAnalyzed(id, models.StatusReady, ""); err != nil {
			t.Fatalf("publish %d: %v", i, err)
		}
	}
	if got := dirtySet(s); !slices.Equal(got, []string{"100", "200", "300"}) {
		t.Fatalf("owed set = %v, want [100 200 300]", got)
	}
	if n := playerCareerRows(t, s); n != 0 {
		t.Fatalf("player_career rows = %d before any flush, want 0", n)
	}
	return s
}

// TestCareerFlushForSubsetOnlyFlushesCareerTables: a read that touches none
// of careerWrites leaves the owed rebuild alone; a read that touches one of
// them (even among other tables) flushes it.
func TestCareerFlushForSubsetOnlyFlushesCareerTables(t *testing.T) {
	s := owedCareerStore(t)

	for _, tables := range [][]string{
		{"matches", "players", "player_stats"},
		{"rounds"},
		nil,
	} {
		if err := s.flushCareerFor(tables); err != nil {
			t.Fatalf("flushCareerFor(%v): %v", tables, err)
		}
		if got := dirtySet(s); len(got) != 3 {
			t.Fatalf("flushCareerFor(%v) flushed unrelated tables: owed = %v, want still 3", tables, got)
		}
		if len(s.careerQueue.ids) != 0 {
			t.Fatalf("flushCareerFor(%v) enqueued a rebuild, want none", tables)
		}
	}

	if err := s.flushCareerFor([]string{"matches", careerTable}); err != nil {
		t.Fatalf("flushCareerFor(matches, player_career): %v", err)
	}
	if got := dirtySet(s); len(got) != 0 {
		t.Errorf("owed after a career-table read = %v, want flushed", got)
	}
	if want := []string{"100", "200", "300"}; !slices.Equal(s.careerQueue.ids, want) {
		t.Errorf("enqueued scope = %v, want %v", s.careerQueue.ids, want)
	}
}

// TestCareerFlushForCareerMetricTableFlushes: the career-grain metric tables
// in careerWrites count as career reads too, and the AllTables sentinel
// flushes unconditionally.
func TestCareerFlushForCareerMetricTableFlushes(t *testing.T) {
	for _, tables := range [][]string{
		{"metric_values"},
		{"metric_runs"},
		{writeback.AllTables},
	} {
		s := owedCareerStore(t)
		if err := s.flushCareerFor(tables); err != nil {
			t.Fatalf("flushCareerFor(%v): %v", tables, err)
		}
		if got := dirtySet(s); len(got) != 0 {
			t.Errorf("flushCareerFor(%v): owed = %v, want flushed", tables, got)
		}
	}
}

// TestCareerFlushUnionsPendingScope: a second flush while the first rebuild
// is still pending carries the first scope forward, so the newer op covers
// both the earlier and the newly owed players.
func TestCareerFlushUnionsPendingScope(t *testing.T) {
	s := owedCareerStore(t)
	if err := s.flushCareer(); err != nil {
		t.Fatalf("first flush: %v", err)
	}
	// Mark player 400 owed directly: a real publish would fence the writer,
	// which applies the first rebuild and leaves nothing pending to union.
	if s.careerQueue.tk.State() != writeback.StatePending {
		t.Fatalf("first rebuild is not pending; the union path cannot be exercised")
	}
	s.careerDirty = map[string]bool{"400": true}
	if err := s.flushCareer(); err != nil {
		t.Fatalf("second flush: %v", err)
	}
	want := []string{"100", "200", "300", "400"}
	if !slices.Equal(s.careerQueue.ids, want) {
		t.Errorf("pending scope after second flush = %v, want %v (union of both)", s.careerQueue.ids, want)
	}
}

// TestCareerFlushAndWaitAppliesRebuild: flushCareerAndWait returns only once
// the rebuild has been applied. The rows are read straight from the database
// with no fenced read in between.
func TestCareerFlushAndWaitAppliesRebuild(t *testing.T) {
	s := owedCareerStore(t)
	if err := s.flushCareerAndWait(); err != nil {
		t.Fatalf("flushCareerAndWait: %v", err)
	}
	if got := dirtySet(s); len(got) != 0 {
		t.Errorf("owed after flushCareerAndWait = %v, want none", got)
	}
	if n := playerCareerRows(t, s); n != 3 {
		t.Errorf("player_career rows after flushCareerAndWait = %d, want 3 (applied, not just enqueued)", n)
	}
}

// TestCareerFlushAndWaitWithNothingOwed: no owed rebuild means no enqueue
// and no error.
func TestCareerFlushAndWaitWithNothingOwed(t *testing.T) {
	ManualWriteback(t)
	s := openMem(t)
	if err := s.flushCareerAndWait(); err != nil {
		t.Fatalf("flushCareerAndWait on an idle store: %v", err)
	}
	if len(s.careerQueue.ids) != 0 {
		t.Errorf("idle flush enqueued scope %v, want none", s.careerQueue.ids)
	}
	if n := playerCareerRows(t, s); n != 0 {
		t.Errorf("player_career rows = %d, want 0", n)
	}
}

// TestUnionSteamIDs: the union keeps first-seen order across a then b, drops
// duplicates within and across the inputs, and returns a fresh slice.
func TestCareerFlushUnionSteamIDs(t *testing.T) {
	cases := []struct {
		name string
		a, b []string
		want []string
	}{
		{"dedupe within and across", []string{"b", "a", "b"}, []string{"c", "a"}, []string{"b", "a", "c"}},
		{"first input only", []string{"x", "y"}, nil, []string{"x", "y"}},
		{"second input only", nil, []string{"x", "x"}, []string{"x"}},
		{"both empty", nil, nil, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := unionSteamIDs(tc.a, tc.b)
			if got == nil {
				t.Fatalf("unionSteamIDs returned nil, want a non-nil slice")
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("unionSteamIDs(%v, %v) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

// TestCareerFlushUnionSteamIDsDoesNotAlias: the result owns its backing array, so a
// caller writing into it cannot change either input.
func TestCareerFlushUnionSteamIDsDoesNotAlias(t *testing.T) {
	a := []string{"a1", "a2"}
	b := []string{"b1"}
	out := unionSteamIDs(a, b)
	out[0] = "changed"
	if a[0] != "a1" || b[0] != "b1" {
		t.Errorf("inputs changed through the result: a=%v b=%v", a, b)
	}
}
