package store

import (
	"errors"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// The ackOnly admissions (plan 7 Phase 7(e)): a converted Durable write
// returns after its journal record is fsynced, NOT after its commit.
// Manual mode is the proof — nothing applies until a fence asks — so
// each case below shows its write still queued when the call returns
// (the pending count moved, and the raw handle still shows the old
// state), then a fenced reader that both drives the commit and sees the
// result. A case that came back with the op already applied would mean
// the wait is still there.

// pendingAfter is the store's queue length (0 outside Manual mode's
// pending window).
func pendingAfter(t *testing.T, s *Store) int64 {
	t.Helper()
	return s.w.Stats().Pending
}

// rawCount runs one read on the WRITE handle with no fence: in Manual
// mode it sees the database exactly as the last commit left it, so a
// write still queued is invisible there.
func rawCount(t *testing.T, s *Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("raw read %q: %v", query, err)
	}
	return n
}

// seedMetric returns a saved metric id; the save reads its row back
// through the fence, so the queue is empty again when it returns.
func seedMetric(t *testing.T, s *Store, name string) int64 {
	t.Helper()
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: name, Title: name, Origin: "user",
		Expr: `SELECT '' AS subject_key, '' AS dim, 0 AS value FROM events WHERE match_id = :match_id`,
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps: %v", err)
	}
	return m.ID
}

func TestUserEditWritesReturnBeforeTheCommit(t *testing.T) {
	ManualWriteback(t)

	t.Run("metric delete", func(t *testing.T) {
		s := openMem(t)
		id := seedMetric(t, s, "ack_delete_me")
		before := pendingAfter(t, s)
		if err := s.DeleteMetric(id); err != nil {
			t.Fatalf("DeleteMetric: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after DeleteMetric, want %d (the op is still queued)", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM metrics WHERE id = ?`, id); n != 1 {
			t.Fatalf("raw row count = %d, want 1 (the commit has not run)", n)
		}
		all, err := s.ListMetrics() // fences on metrics: the reader drives the commit
		if err != nil {
			t.Fatalf("ListMetrics: %v", err)
		}
		for _, m := range all {
			if m.ID == id {
				t.Fatal("the deleted metric is still listed after the fenced read")
			}
		}
		if got := pendingAfter(t, s); got != before {
			t.Fatalf("pending = %d after the fenced read, want %d (the fence settled it)", got, before)
		}
	})

	t.Run("metric hold", func(t *testing.T) {
		s := openMem(t)
		id := seedMetric(t, s, "ack_hold_me")
		before := pendingAfter(t, s)
		if err := s.HoldMetric(id); err != nil {
			t.Fatalf("HoldMetric: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after HoldMetric, want %d", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM metrics WHERE id = ? AND held = 1`, id); n != 0 {
			t.Fatalf("raw held rows = %d, want 0 (the commit has not run)", n)
		}
		held, err := s.HeldMetricIDs() // fences on metrics
		if err != nil {
			t.Fatalf("HeldMetricIDs: %v", err)
		}
		if !held[id] {
			t.Fatal("the held metric is not held after the fenced read")
		}
		// The release answers from its own admission, so its flag is
		// correct even though the commit is still queued.
		before = pendingAfter(t, s)
		was, err := s.ReleaseMetricHold(id)
		if err != nil {
			t.Fatalf("ReleaseMetricHold: %v", err)
		}
		if !was {
			t.Fatal("ReleaseMetricHold reported not-held for a held metric")
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after ReleaseMetricHold, want %d", got, before+1)
		}
		if _, err := s.HeldMetricIDs(); err != nil { // fences: settles the release
			t.Fatalf("HeldMetricIDs: %v", err)
		}
		if held, err := s.HeldMetricIDs(); err != nil || held[id] {
			t.Fatalf("held after the fenced release = %v, %v", held, err)
		}
	})

	t.Run("zone set delete", func(t *testing.T) {
		s := openMem(t)
		set, err := s.SaveUserZoneSet(models.ZoneSet{Name: "ack_zone", Map: "de_mirage"})
		if err != nil {
			t.Fatalf("SaveUserZoneSet: %v", err)
		}
		before := pendingAfter(t, s)
		if err := s.DeleteZoneSet(set.ID); err != nil {
			t.Fatalf("DeleteZoneSet: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after DeleteZoneSet, want %d", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM zone_sets WHERE id = ?`, set.ID); n != 1 {
			t.Fatalf("raw zone set rows = %d, want 1 (the commit has not run)", n)
		}
		if _, err := s.GetZoneSet(set.ID); !errors.Is(err, ErrZoneSetNotFound) {
			t.Fatalf("GetZoneSet after delete: err = %v, want ErrZoneSetNotFound", err)
		}
		if got := pendingAfter(t, s); got != before {
			t.Fatalf("pending = %d after the fenced read, want %d", got, before)
		}
	})

	t.Run("plugin component delete", func(t *testing.T) {
		s := openMem(t)
		if err := s.ReplacePluginComponents("ack-plug", []PluginComponentDef{{Name: "ack_comp", Source: "<p/>"}}); err != nil {
			t.Fatalf("ReplacePluginComponents: %v", err)
		}
		// Settle the replace (its own admission has no read-back, so it
		// is still queued): the next admission's fence would drive it
		// anyway, and the baseline has to be the empty queue for the
		// +1 below to mean "the delete is queued".
		if err := s.CheckPluginComponentNames("ack-plug", []PluginComponentDef{{Name: "ack_comp", Source: "<p/>"}}); err != nil {
			t.Fatalf("settle read: %v", err)
		}
		before := pendingAfter(t, s)
		if err := s.DeletePluginComponents("ack-plug"); err != nil {
			t.Fatalf("DeletePluginComponents: %v", err)
		}
		if got := pendingAfter(t, s); got != before+1 {
			t.Fatalf("pending = %d after DeletePluginComponents, want %d", got, before+1)
		}
		if n := rawCount(t, s, `SELECT COUNT(*) FROM components WHERE plugin_id = 'ack-plug'`); n != 1 {
			t.Fatalf("raw component rows = %d, want 1 (the commit has not run)", n)
		}
		// The name gate reads components through the fence: it drives
		// the commit and then finds the name free again.
		if err := s.CheckPluginComponentNames("ack-other", []PluginComponentDef{{Name: "ack_comp", Source: "<p/>"}}); err != nil {
			t.Fatalf("CheckPluginComponentNames after the fenced delete: %v", err)
		}
		if got := pendingAfter(t, s); got != before {
			t.Fatalf("pending = %d after the fenced read, want %d", got, before)
		}
	})
}
