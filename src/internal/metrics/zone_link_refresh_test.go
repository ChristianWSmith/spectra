package metrics

// The zone-event linkage refresh on the metric read path: a statement that
// reads event_zones is a request for the zone of those events, so the match's
// linkage is updated before the statement runs (store's RefreshZoneLinks —
// main installs analytics.EnsureZoneLinks there). Every other statement, and
// every unit without a match, leaves the linkages alone.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// saveRawMetric stores a user metric with expr and returns it.
func saveRawMetric(t *testing.T, st *store.Store, name, expr string) models.MetricRow {
	t.Helper()
	m, err := st.SaveMetricWithDeps(models.MetricRow{
		Name: name, Title: name, Origin: "user", Expr: expr,
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
	}
	return m
}

// TestRunRawRefreshesZoneLinkages pins the wiring: a match-bound statement
// over event_zones refreshes that match's linkages exactly once, while a
// statement over another table, and a statement with no match to name, do not.
func TestRunRawRefreshesZoneLinkages(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-refresh.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var refreshed []int64
	st.SetZoneLinkRefresh(func(matchID int64) error {
		refreshed = append(refreshed, matchID)
		return nil
	})
	ctx := context.Background()
	const rule = 1

	zones := saveRawMetric(t, st, "zone_link_count",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM event_zones WHERE match_id = :match_id")
	if err := RunRaw(ctx, st, zones.ID, zones.Version, rule, zones.RunExpr, store.RawScope{MatchID: 7}); err != nil {
		t.Fatalf("RunRaw(zones): %v", err)
	}
	if len(refreshed) != 1 || refreshed[0] != 7 {
		t.Fatalf("refreshed = %v, want [7]", refreshed)
	}

	// The same statement without a match to name (library grain) reads the
	// linkages as stored.
	library := saveRawMetric(t, st, "zone_link_total",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM event_zones")
	if err := RunRaw(ctx, st, library.ID, library.Version, rule, library.RunExpr, store.RawScope{}); err != nil {
		t.Fatalf("RunRaw(library): %v", err)
	}
	if len(refreshed) != 1 {
		t.Fatalf("a unit with no match refreshed the linkages: %v", refreshed)
	}

	// A statement over another table never asks for a linkage.
	plain := saveRawMetric(t, st, "plain_event_count",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM events WHERE match_id = :match_id")
	if err := RunRaw(ctx, st, plain.ID, plain.Version, rule, plain.RunExpr, store.RawScope{MatchID: 7}); err != nil {
		t.Fatalf("RunRaw(plain): %v", err)
	}
	if len(refreshed) != 1 {
		t.Fatalf("a statement over events refreshed the linkages: %v", refreshed)
	}
}

// TestRunRawRefreshFailureIsNotSwallowed: a linkage that cannot be updated
// fails the run instead of serving a value computed from stale rows — and a
// match that is gone is not a failure (its statement yields no rows anyway).
func TestRunRawRefreshFailureIsNotSwallowed(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-refresh.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	m := saveRawMetric(t, st, "zone_link_count",
		"SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM event_zones WHERE match_id = :match_id")
	ctx := context.Background()

	st.SetZoneLinkRefresh(func(int64) error { return errors.New("relink failed") })
	if err := RunRaw(ctx, st, m.ID, m.Version, 1, m.RunExpr, store.RawScope{MatchID: 7}); err == nil {
		t.Fatal("RunRaw succeeded although the linkage update failed")
	}
	st.SetZoneLinkRefresh(func(int64) error { return store.ErrNotFound })
	if err := RunRaw(ctx, st, m.ID, m.Version, 1, m.RunExpr, store.RawScope{MatchID: 7}); err != nil {
		t.Fatalf("RunRaw with a vanished match: %v", err)
	}
}
