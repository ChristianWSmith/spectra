package store

import (
	"errors"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// The row-exists refusals of the user-edit tenants (query history,
// saved queries, components, report templates): they answer from inside
// the admission now, because those ops no longer wait for their commit
// (admit.go) and a refusal left in the apply would never
// reach the caller. Two callers released together therefore race the
// CHECK, not the write: exactly one delete lands, the loser carries the
// ErrNotFound it has always seen, the row is gone, and the writer is
// still accepting afterwards (plan 4.5 item 1's two-caller shape —
// TestConcurrentCreatesRefuseTheSameName is the create-side twin).
func TestConcurrentDeletesRefuseTheMissingRow(t *testing.T) {
	cases := []struct {
		name string
		run  func(*testing.T, *Store)
	}{
		{
			name: "saved query",
			run: func(t *testing.T, s *Store) {
				q, err := s.SaveQuery("victim", "SELECT 1", "")
				if err != nil {
					t.Fatalf("seed: %v", err)
				}
				e1, e2 := admitRace(t,
					func() error { return s.DeleteQuery(q.ID) },
					func() error { return s.DeleteQuery(q.ID) },
				)
				assertOneDeleteWon(t, e1, e2)
				if page, err := s.ListSavedQueriesPage("", "", 0); err != nil || len(page.Rows) != 0 {
					t.Fatalf("saved queries after the race = %v (%v), want none", page, err)
				}
				assertWriterAlive(t, s)
			},
		},
		{
			name: "query history line",
			run: func(t *testing.T, s *Store) {
				if err := s.AppendQueryHistory(models.QueryHistoryRow{SQL: "SELECT 1", OK: true}); err != nil {
					t.Fatalf("seed: %v", err)
				}
				// The list fences, so the seeded line is visible before
				// the race and its id is the one both callers remove.
				seeded, err := s.ListQueryHistory(1)
				if err != nil || len(seeded) != 1 {
					t.Fatalf("seeded history = %v (%v), want one line", seeded, err)
				}
				id := seeded[0].ID
				e1, e2 := admitRace(t,
					func() error { return s.DeleteQueryHistory(id) },
					func() error { return s.DeleteQueryHistory(id) },
				)
				assertOneDeleteWon(t, e1, e2)
				if rows, err := s.ListQueryHistory(0); err != nil || len(rows) != 0 {
					t.Fatalf("history after the race = %v (%v), want none", rows, err)
				}
				assertWriterAlive(t, s)
			},
		},
		{
			name: "report template",
			run: func(t *testing.T, s *Store) {
				if _, err := s.CreateReportTemplate(ReportTemplateRow{
					ID: "victim", Title: "Victim", Scope: "match", Body: "{}",
				}); err != nil {
					t.Fatalf("seed: %v", err)
				}
				e1, e2 := admitRace(t,
					func() error { return s.DeleteReportTemplate("victim") },
					func() error { return s.DeleteReportTemplate("victim") },
				)
				assertOneDeleteWon(t, e1, e2)
				if rows, err := s.ListReportTemplates(); err != nil || len(rows) != 0 {
					t.Fatalf("report templates after the race = %v (%v), want none", rows, err)
				}
				assertWriterAlive(t, s)
			},
		},
		{
			name: "component",
			run: func(t *testing.T, s *Store) {
				if _, err := s.SaveComponent("", "victim", "<p>v</p>", ComponentRefs{}); err != nil {
					t.Fatalf("seed: %v", err)
				}
				e1, e2 := admitRace(t,
					func() error { return s.DeleteComponent("victim") },
					func() error { return s.DeleteComponent("victim") },
				)
				assertOneDeleteWon(t, e1, e2)
				if _, err := s.GetComponent("victim"); !errors.Is(err, ErrNotFound) {
					t.Fatalf("component after the race err = %v, want ErrNotFound", err)
				}
				assertWriterAlive(t, s)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.run(t, openMem(t))
		})
	}
}

// The two refusals that answer for a row the caller NAMES but the table
// does not hold — a component edit over a missing owner and a saved-query
// update over a missing id. Neither caller is admitted at all: both see
// ErrNotFound from the validate step, nothing is written, and the writer
// keeps accepting.
func TestConcurrentMissingRowEditsRefuseBothCallers(t *testing.T) {
	cases := []struct {
		name string
		run  func(*testing.T, *Store)
	}{
		{
			name: "component edit",
			run: func(t *testing.T, s *Store) {
				edit := func() error {
					_, err := s.SaveComponent("ghost", "renamed", "<p>g</p>", ComponentRefs{})
					return err
				}
				e1, e2 := admitRace(t, edit, edit)
				for i, err := range []error{e1, e2} {
					if !errors.Is(err, ErrNotFound) {
						t.Fatalf("caller %d error = %v, want ErrNotFound", i+1, err)
					}
				}
				if _, err := s.GetComponent("renamed"); !errors.Is(err, ErrNotFound) {
					t.Fatalf("refused edit wrote a component: err = %v", err)
				}
				assertWriterAlive(t, s)
			},
		},
		{
			name: "saved query update",
			run: func(t *testing.T, s *Store) {
				edit := func() error {
					_, err := s.UpdateQuery(models.SavedQueryRow{
						ID: 999999, Name: "ghost", Description: "d", SQL: "SELECT 1",
					})
					return err
				}
				e1, e2 := admitRace(t, edit, edit)
				for i, err := range []error{e1, e2} {
					if !errors.Is(err, ErrNotFound) {
						t.Fatalf("caller %d error = %v, want ErrNotFound", i+1, err)
					}
				}
				assertWriterAlive(t, s)
			},
		},
		// The import facts' row-exists refusal (matchExistsGate, lifecycle.go):
		// SaveExtracted and SetPositionMeta answer it from the admission
		// now, so a save over a match the library does not hold is refused
		// twice over with nothing queued — the same shape as the edits
		// above (plan 7 Phase 7(e), tenant 11).
		{
			name: "extract save",
			run: func(t *testing.T, s *Store) {
				save := func() error {
					return s.SaveExtracted(999999, &models.ExtractedMatch{
						Events: []models.Event{{Tick: 1, Kind: models.EventKill}},
					})
				}
				e1, e2 := admitRace(t, save, save)
				for i, err := range []error{e1, e2} {
					if !errors.Is(err, ErrNotFound) {
						t.Fatalf("caller %d error = %v, want ErrNotFound", i+1, err)
					}
				}
				var n int
				if err := s.queryRow(`SELECT COUNT(*) FROM events WHERE match_id = 999999`).Scan(&n); err != nil {
					t.Fatalf("count events: %v", err)
				}
				if n != 0 {
					t.Fatalf("refused save wrote %d event rows, want 0", n)
				}
				assertWriterAlive(t, s)
			},
		},
		{
			name: "position meta",
			run: func(t *testing.T, s *Store) {
				meta := func() error { return s.SetPositionMeta(999999, 64, 1, "q16") }
				e1, e2 := admitRace(t, meta, meta)
				for i, err := range []error{e1, e2} {
					if !errors.Is(err, ErrNotFound) {
						t.Fatalf("caller %d error = %v, want ErrNotFound", i+1, err)
					}
				}
				assertWriterAlive(t, s)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.run(t, openMem(t))
		})
	}
}

// assertOneDeleteWon pins the two-caller delete shape: exactly one
// caller is admitted, every other caller carries ErrNotFound.
func assertOneDeleteWon(t *testing.T, errs ...error) {
	t.Helper()
	var won int
	for i, err := range errs {
		if err == nil {
			won++
			continue
		}
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("caller %d error = %v, want ErrNotFound", i+1, err)
		}
	}
	if won != 1 {
		t.Fatalf("successful callers = %d (%v), want exactly one", won, errs)
	}
}

// assertWriterAlive proves the race left no apply failure behind: a
// Durable op that failed its apply halts the writer, so the next write
// would be refused and the next fenced read would report the halt.
func assertWriterAlive(t *testing.T, s *Store) {
	t.Helper()
	if err := s.AppendQueryHistory(models.QueryHistoryRow{SQL: "SELECT 1", OK: true}); err != nil {
		t.Fatalf("writer after the race: %v", err)
	}
	if _, err := s.ListQueryHistory(1); err != nil {
		t.Fatalf("fenced read after the race: %v", err)
	}
}
