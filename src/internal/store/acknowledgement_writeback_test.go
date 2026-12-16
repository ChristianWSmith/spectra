package store

import (
	"fmt"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// The no-wait tenants (admit.go's noWaitKinds) are acknowledged, not
// completed: a user edit returns as soon as its journal record has
// fsynced, with the op still queued on the writer, and the commit
// follows behind it — settled by the next fence on the table, which is
// also what gives every later read its read-your-writes.
//
// This is the proof that the wait is gone (write-back plan §7): while
// admit waited on the op's ticket, Pending could never be 1 when the
// call returned. Each case below writes through one of the tenants that
// reads NOTHING back itself, so nothing but the writer could have
// settled the op before the assertion.
func TestUserEditReturnsBeforeItsCommit(t *testing.T) {
	ManualWriteback(t)

	// seedHistoryLine records one console run and settles it with a
	// fenced read, so the store starts each case with an empty queue.
	seedHistoryLine := func(s *Store) error {
		if err := s.AppendQueryHistory(models.QueryHistoryRow{SQL: "SELECT 1", OK: true}); err != nil {
			return err
		}
		_, err := s.ListQueryHistory(1)
		return err
	}
	// firstHistoryLine is the id of the newest recorded run (the seed's
	// own read settles nothing new: it is a fenced read, so the queue is
	// still empty when the case's write runs).
	firstHistoryLine := func(s *Store) (int64, error) {
		rows, err := s.ListQueryHistory(1)
		if err != nil {
			return 0, err
		}
		if len(rows) != 1 {
			return 0, fmt.Errorf("history holds %d rows, want the seeded one", len(rows))
		}
		return rows[0].ID, nil
	}

	cases := []struct {
		name  string
		seed  func(*Store) error
		write func(*Store) error
		read  func(*Store) error
	}{
		{
			name: "append a history line",
			write: func(s *Store) error {
				return s.AppendQueryHistory(models.QueryHistoryRow{SQL: "SELECT 2", OK: false})
			},
			read: func(s *Store) error { _, err := s.ListQueryHistory(0); return err },
		},
		{
			name:  "clear the history",
			seed:  seedHistoryLine,
			write: func(s *Store) error { return s.ClearHistory() },
			read:  func(s *Store) error { _, err := s.ListQueryHistory(0); return err },
		},
		{
			name: "delete a history line",
			seed: seedHistoryLine,
			write: func(s *Store) error {
				id, err := firstHistoryLine(s)
				if err != nil {
					return err
				}
				return s.DeleteQueryHistory(id)
			},
			read: func(s *Store) error { _, err := s.ListQueryHistory(0); return err },
		},
		{
			name: "replace a surface's layout",
			write: func(s *Store) error {
				return s.SetPlacements("match-view", []PlacementRow{
					{Component: "builtin-panel", Props: "{}"},
				})
			},
			read: func(s *Store) error {
				_, err := s.ListPlacements("match-view", func(string) bool { return true })
				return err
			},
		},
		{
			name: "reset a surface's layout",
			seed: func(s *Store) error {
				if err := s.SetPlacements("profile-view", []PlacementRow{
					{Component: "builtin-panel", Props: "{}"},
				}); err != nil {
					return err
				}
				_, err := s.ListPlacements("profile-view", func(string) bool { return true })
				return err
			},
			write: func(s *Store) error { return s.ResetPlacements("profile-view") },
			read: func(s *Store) error {
				_, err := s.ListPlacements("profile-view", func(string) bool { return true })
				return err
			},
		},
		{
			name: "delete a component",
			seed: func(s *Store) error {
				if _, err := s.SaveComponent("", "to-delete", "<p>x</p>", ComponentRefs{}); err != nil {
					return err
				}
				_, err := s.GetComponent("to-delete")
				return err
			},
			write: func(s *Store) error { return s.DeleteComponent("to-delete") },
			read:  func(s *Store) error { _, err := s.ListComponents(); return err },
		},
		{
			name: "restore a builtin override",
			seed: func(s *Store) error {
				if _, err := s.SaveBuiltinOverride("builtin-panel", "<p>edited</p>"); err != nil {
					return err
				}
				_, err := s.GetBuiltinOverride("builtin-panel")
				return err
			},
			write: func(s *Store) error { return s.DeleteBuiltinOverride("builtin-panel") },
			read:  func(s *Store) error { _, err := s.ListBuiltinOverrides(); return err },
		},
		{
			name: "delete a saved query",
			seed: func(s *Store) error {
				_, err := s.SaveQuery("to-delete", "SELECT 1", "")
				return err
			},
			write: func(s *Store) error {
				page, err := s.ListSavedQueriesPage("", "", 0)
				if err != nil || len(page.Rows) != 1 {
					return fmt.Errorf("saved queries = %v (%v), want the seeded one", page, err)
				}
				return s.DeleteQuery(page.Rows[0].ID)
			},
			read: func(s *Store) error { _, err := s.ListSavedQueriesPage("", "", 0); return err },
		},
		{
			name: "delete a report template",
			seed: func(s *Store) error {
				_, err := s.CreateReportTemplate(ReportTemplateRow{
					ID: "to-delete", Title: "Seed", Scope: "match", Body: "{}",
				})
				return err
			},
			write: func(s *Store) error { return s.DeleteReportTemplate("to-delete") },
			read:  func(s *Store) error { _, err := s.ListReportTemplates(); return err },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := openMem(t)
			if tc.seed != nil {
				if err := tc.seed(s); err != nil {
					t.Fatalf("seed: %v", err)
				}
				if n := s.w.Stats().Pending; n != 0 {
					t.Fatalf("pending = %d after the seed, want 0 (a seed must settle before the case runs)", n)
				}
			}
			if err := tc.write(s); err != nil {
				t.Fatalf("write: %v", err)
			}
			if n := s.w.Stats().Pending; n != 1 {
				t.Fatalf("pending = %d after the write returned, want 1: the call waited for its commit", n)
			}
			// The reader's fence settles the op — read-your-writes.
			if err := tc.read(s); err != nil {
				t.Fatalf("read after the write: %v", err)
			}
			if n := s.w.Stats().Pending; n != 0 {
				t.Fatalf("pending = %d after the fenced read, want 0", n)
			}
		})
	}
}
