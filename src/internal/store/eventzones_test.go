package store

// The zone-set write hook (store's zoneSetChanged): a write that changes a
// map's effective zone set drops that map's stale zone-scans records (the
// staleness mark the next read of a linkage updates from) and marks the
// metrics that read zones behind — those metrics only, but every unit they
// hold (see TestZoneSetWriteMarksEveryMapAndPlayerBehind) — and not at all
// when the write left the content unchanged.

import (
	"errors"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/models"
)

// saveZoneMapMatch stores a ready match played on mapName: a zone set can
// exist for an official defuse map, which testExtracted's own map name is not.
func saveZoneMapMatch(t *testing.T, s *Store, mapName, sha string) int64 {
	t.Helper()
	em := testExtracted(sha, time.Now())
	em.Match.Map = mapName
	id, err := s.CreateMatchRow(em.Match.Path, sha, 1234)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := s.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := s.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	return id
}

// saveZoneReadMetric stores a metric whose touched set holds table, so the zone
// hook's bump (or its absence) is observable on its version.
func saveZoneReadMetric(t *testing.T, s *Store, name, table string) models.MetricRow {
	t.Helper()
	m, err := s.SaveMetricWithDeps(models.MetricRow{
		Name: name, Title: name, Origin: "user",
		Expr:    "SELECT '' AS subject_key, '' AS dim, COUNT(*) AS value FROM " + table + " WHERE match_id = :match_id",
		Touched: []string{table},
	}, nil, false)
	if err != nil {
		t.Fatalf("SaveMetricWithDeps(%s): %v", name, err)
	}
	return m
}

func metricVersion(t *testing.T, s *Store, id int64) int {
	t.Helper()
	var v int
	if err := s.db.QueryRow(`SELECT version FROM metrics WHERE id = ?`, id).Scan(&v); err != nil {
		t.Fatalf("metric version: %v", err)
	}
	return v
}

// TestRefreshZoneLinksSeam: the store hands the match to the installed updater,
// a store with no updater takes its linkages as stored, an update failure
// surfaces, and a match that is gone never fails the read.
func TestRefreshZoneLinksSeam(t *testing.T) {
	s := openMem(t)
	id := saveZoneMapMatch(t, s, "de_mirage", "sha-zone-refresh")

	if err := s.RefreshZoneLinks(id); err != nil {
		t.Fatalf("RefreshZoneLinks with no updater: %v", err)
	}
	var got []int64
	s.SetZoneLinkRefresh(func(matchID int64) error {
		got = append(got, matchID)
		return nil
	})
	if err := s.RefreshZoneLinks(id); err != nil {
		t.Fatalf("RefreshZoneLinks: %v", err)
	}
	if len(got) != 1 || got[0] != id {
		t.Fatalf("updater saw %v, want [%d]", got, id)
	}
	s.SetZoneLinkRefresh(func(int64) error { return errors.New("relink failed") })
	if err := s.RefreshZoneLinks(id); err == nil {
		t.Fatal("an updater failure was swallowed")
	}
	s.SetZoneLinkRefresh(func(int64) error { return ErrNotFound })
	if err := s.RefreshZoneLinks(id); err != nil {
		t.Fatalf("RefreshZoneLinks over a vanished match: %v", err)
	}
}

// TestZoneSetWriteInvalidatesLinkagesAndZoneMetrics is the hook's two
// consumers on the paths that change a map's effective zone set: selecting
// another set drops that map's fingerprint (its linkages are stale) and bumps
// the metrics that read zones, while a metric that reads no zone table is
// untouched and another map's fingerprint survives. "Narrow" is about the
// METRIC set, not the units: the fingerprint delete is map-scoped, but the
// bump is per metric, so those metrics' rows read behind library-wide — every
// map and every player, lazily recomputed on their next read
// (TestZoneSetWriteMarksEveryMapAndPlayerBehind pins that breadth). The
// linkage rows themselves stay: the fingerprint is what says they are stale,
// and the next read re-links them.
func TestZoneSetWriteInvalidatesLinkagesAndZoneMetrics(t *testing.T) {
	s := openMem(t)
	id := saveZoneMapMatch(t, s, "de_mirage", "sha-zone-hook")
	otherID := saveZoneMapMatch(t, s, "de_dust2", "sha-zone-hook-other")

	if _, err := s.UpsertExtractedZoneSet("de_mirage", []models.Zone{squareZone("A")}); err != nil {
		t.Fatalf("UpsertExtractedZoneSet: %v", err)
	}
	if _, err := s.UpsertExtractedZoneSet("de_dust2", []models.Zone{squareZone("D")}); err != nil {
		t.Fatalf("UpsertExtractedZoneSet: %v", err)
	}
	zoneMetric := saveZoneReadMetric(t, s, "zone_link_metric", "event_zones")
	plainMetric := saveZoneReadMetric(t, s, "plain_event_metric", "events")

	hash, err := effectiveZoneSetHash(s.db, "de_mirage")
	if err != nil {
		t.Fatalf("effectiveZoneSetHash: %v", err)
	}
	otherHash, err := effectiveZoneSetHash(s.db, "de_dust2")
	if err != nil {
		t.Fatalf("effectiveZoneSetHash(dust2): %v", err)
	}
	linkage := []models.EventZone{{Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleAttacker, Zone: "A", ZoneKey: 0}}
	if err := s.ReplaceEventZones(id, linkage, hash); err != nil {
		t.Fatalf("ReplaceEventZones: %v", err)
	}
	if err := s.ReplaceEventZones(otherID, linkage, otherHash); err != nil {
		t.Fatalf("ReplaceEventZones(other): %v", err)
	}
	zoneBefore, plainBefore := metricVersion(t, s, zoneMetric.ID), metricVersion(t, s, plainMetric.ID)

	// A write that leaves the effective content equal changes nothing at all.
	if _, err := s.UpsertExtractedZoneSet("de_mirage", []models.Zone{squareZone("A")}); err != nil {
		t.Fatalf("re-upsert: %v", err)
	}
	if got, ok, err := s.DerivationStamp(id, "ZoneLinks"); err != nil || !ok || got != hash {
		t.Fatalf("fingerprint after an unchanged write = (%q, %v, %v), want the same record", got, ok, err)
	}
	if v := metricVersion(t, s, zoneMetric.ID); v != zoneBefore {
		t.Fatalf("zone metric version after an unchanged write = %d, want %d", v, zoneBefore)
	}

	// A write that changes it: de_mirage's stamp goes stale, de_dust2's stays,
	// the zone metrics go behind and a metric that reads no zone table does not.
	mine, err := s.SaveUserZoneSet(models.ZoneSet{
		Name: "hook-mine", Map: "de_mirage",
		Zones: []models.Zone{squareZone("Z")},
	})
	if err != nil {
		t.Fatalf("SaveUserZoneSet: %v", err)
	}
	if err := s.SetActiveZoneSet("de_mirage", mine.ID); err != nil {
		t.Fatalf("SetActiveZoneSet: %v", err)
	}
	// No delete: the stored stamp stands but no longer matches the map's
	// effective set (the store's stand-in for the live ZoneLinks fingerprint,
	// which folds that set in; analytics' runner compares the real one).
	if got, ok, err := s.DerivationStamp(id, "ZoneLinks"); err != nil || !ok || got != hash {
		t.Fatalf("de_mirage stamp after the change = (%q, ok %v, err %v); want kept and stale", got, ok, err)
	}
	if now, err := effectiveZoneSetHash(s.db, "de_mirage"); err != nil || now == hash {
		t.Fatalf("de_mirage effective hash after the change = (%q, %v); want it moved off the stamp", now, err)
	}
	if got, ok, err := s.DerivationStamp(otherID, "ZoneLinks"); err != nil || !ok || got != otherHash {
		t.Fatalf("de_dust2 fingerprint = (%q, %v, %v); want untouched", got, ok, err)
	}
	if v := metricVersion(t, s, zoneMetric.ID); v <= zoneBefore {
		t.Fatalf("zone metric version = %d, want a bump past %d", v, zoneBefore)
	}
	if v := metricVersion(t, s, plainMetric.ID); v != plainBefore {
		t.Fatalf("metric reading events went behind on a zone write: %d, want %d", v, plainBefore)
	}
	// The rows are still there — stale, marked by the missing fingerprint.
	rows, err := s.EventZoneRows(id)
	if err != nil {
		t.Fatalf("EventZoneRows: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("linkage rows = %d, want 1 (staleness is the fingerprint, not a delete)", len(rows))
	}
}
