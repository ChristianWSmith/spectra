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
	"strconv"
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

// TestNonMatchBoundZoneMetricReadsStoredLinkages pins the accepted behaviour
// (owner, 2026-12-10) of a non-match-bound unit over event_zones: it computes
// from the linkages AS STORED and its result reads fresh afterwards — nothing
// is refreshed for a statement that names no match (the common career case;
// self-healing is some match-bound read's job, and refreshing the library
// there would be the eager behaviour the owner ruled against). The cheap win
// rides along: a statement that DOES name matches refreshes exactly those
// before it computes — the console's own rule. Builtins never sit in this
// state: their match seeds bind :match_id, and career/map pools reach
// event_zones only through metric('…'), whose read gate makes the upstream
// match units fresh first.
func TestNonMatchBoundZoneMetricReadsStoredLinkages(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-nonmatch.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// One stored linkage to compute from.
	matchID, err := st.CreateMatchRow("/d/nonmatch.dem", "sha-zone-nonmatch", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.ReplaceEventZones(matchID, []models.EventZone{{
		Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleAttacker,
		Zone: "seed", ZoneKey: 0,
	}}, "seed-hash"); err != nil {
		t.Fatalf("ReplaceEventZones: %v", err)
	}
	var refreshed []int64
	st.SetZoneLinkRefresh(func(id int64) error {
		refreshed = append(refreshed, id)
		return nil
	})
	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	rule := cfg.RuleVersion
	ctx := context.Background()

	// The accepted baseline: a career unit whose statement names no match.
	// It refreshes nothing, computes from the stored linkage, and stores a
	// result that reads fresh.
	career := saveRawMetric(t, st, "zone_link_career_total",
		"SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM event_zones")
	if err := RunRaw(ctx, st, career.ID, career.Version, rule, career.RunExpr, store.RawScope{SteamID: "100"}); err != nil {
		t.Fatalf("RunRaw(career): %v", err)
	}
	if len(refreshed) != 0 {
		t.Fatalf("a non-match unit with no named match refreshed %v — the accepted behaviour takes the linkages as stored", refreshed)
	}
	values, err := st.GetMetricValuesForPlayer("100", []int64{career.ID})
	if err != nil {
		t.Fatalf("GetMetricValuesForPlayer: %v", err)
	}
	if len(values) != 1 || values[0].Value == nil || *values[0].Value != 1 {
		t.Fatalf("stored career value = %+v, want the fresh count 1 from the stored linkage", values)
	}

	// The cheap win: the same unit, a statement that names its match — that
	// match is re-linked first, so the value cannot come from stale rows.
	named := saveRawMetric(t, st, "zone_link_named_match",
		"SELECT :steam_id AS subject_key, '' AS dim, COUNT(*) AS value FROM event_zones WHERE match_id = "+strconv.FormatInt(matchID, 10))
	if err := RunRaw(ctx, st, named.ID, named.Version, rule, named.RunExpr, store.RawScope{SteamID: "100"}); err != nil {
		t.Fatalf("RunRaw(named): %v", err)
	}
	if len(refreshed) != 1 || refreshed[0] != matchID {
		t.Fatalf("refreshed = %v, want [%d] (a non-match unit that names its match refreshes it)", refreshed, matchID)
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
