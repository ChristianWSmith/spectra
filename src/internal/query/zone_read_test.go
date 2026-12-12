package query_test

// The zone-event linkage refresh on the two parameterless statement reads
// (the SQL console's Run and a component's query(sql)): a statement that
// reads event_zones names the matches it reads through its own filter, so
// each one is re-linked before the statement runs — a zone-set edit can never
// be answered with stale zone labels, exactly as on the metric read path
// (store.RefreshZoneLinksForRead; main installs analytics.EnsureZoneLinks).

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/query"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// zf is a float64 pointer for a stored position.
func zf(v float64) *float64 { return &v }

// zoneSquare is one axis-aligned zone (a label the linkages resolve into
// whichever set is active).
func zoneSquare(name, label string) models.Zone {
	return models.Zone{Name: name, Label: label, Polygon: [][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}}}
}

// zoneReadStore opens a store holding one ready match on de_mirage: a kill
// whose point sits inside zoneSquare, one utility row (the throw log's row),
// and both linkages stored against the map's current set — the pre-edit state
// a zone-set write invalidates.
func zoneReadStore(t *testing.T) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-read.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	em := &models.ExtractedMatch{
		Match: models.Match{
			Path: "/d/zone-read.dem", SHA256: "sha-zone-read", Size: 1,
			Map: "de_mirage", PatchVersion: 14000, TickRate: 64,
			DurationTicks: 1000, PlaybackTimeS: 15.625, Frames: 100,
			RealRounds: 1, ScoreCT: 1, ScoreT: 0, ExtractedAt: time.Now(),
		},
		Events: []models.Event{{
			Tick: 100, Round: 1, Kind: models.EventKill,
			Attacker: "100", Victim: "200", Weapon: "ak47",
			PosX: zf(5), PosY: zf(5), PosZ: zf(1),
			AttackerPosX: zf(5), AttackerPosY: zf(5), AttackerPosZ: zf(1),
		}},
	}
	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(id, models.StatusReady, ""); err != nil {
		t.Fatalf("ready: %v", err)
	}
	if err := st.ReplaceUtility(id, []models.UtilityEvent{{
		Round: 1, Tick: 150, ThrowTick: 140, Thrower: "100", Kind: "smoke",
		ThrowX: zf(5), ThrowY: zf(5), DetX: zf(5), DetY: zf(5),
	}}); err != nil {
		t.Fatalf("ReplaceUtility: %v", err)
	}
	if _, err := st.UpsertExtractedZoneSet("de_mirage", []models.Zone{zoneSquare("old", "Old")}); err != nil {
		t.Fatalf("UpsertExtractedZoneSet: %v", err)
	}
	if _, ok, err := st.ActiveZoneSet("de_mirage"); err != nil || !ok {
		t.Fatalf("ActiveZoneSet = %v, %v", ok, err)
	}
	linkage := []models.EventZone{
		{Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleAttacker, Zone: "Old", ZoneKey: 0},
		{Src: models.EventZoneSrcUtility, Seq: 0, Role: models.EventZoneRoleThrow, Zone: "Old", ZoneKey: 0},
	}
	if err := st.ReplaceEventZones(id, linkage, liveZoneLinksFP(t, st, id)); err != nil {
		t.Fatalf("ReplaceEventZones: %v", err)
	}
	return st, id
}

// liveZoneLinksFP is the ZoneLinks fingerprint a read of match id computes now
// (the match's tick rate over the map's effective zone set).
func liveZoneLinksFP(t *testing.T, st *store.Store, id int64) string {
	t.Helper()
	m, err := st.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	set, _, err := st.ActiveZoneSet(m.Map)
	if err != nil {
		t.Fatalf("ActiveZoneSet: %v", err)
	}
	zh, err := store.ZoneSetZonesHash(set.Zones)
	if err != nil {
		t.Fatalf("ZoneSetZonesHash: %v", err)
	}
	fp, err := analytics.ZoneLinksFingerprint(m.TickRate, zh)
	if err != nil {
		t.Fatalf("ZoneLinksFingerprint: %v", err)
	}
	return fp
}

// selectNewZoneSet replaces the map's effective zone set with a set whose
// zone covers the same point under a new label — the write that retires the
// stored labels — and asserts the staleness mark went with it.
func selectNewZoneSet(t *testing.T, st *store.Store, id int64, name, label string) {
	t.Helper()
	mine, err := st.SaveUserZoneSet(models.ZoneSet{
		Name: name, Map: "de_mirage", Zones: []models.Zone{zoneSquare(name, label)},
	})
	if err != nil {
		t.Fatalf("SaveUserZoneSet: %v", err)
	}
	if err := st.SetActiveZoneSet("de_mirage", mine.ID); err != nil {
		t.Fatalf("SetActiveZoneSet: %v", err)
	}
	if rec, ok, err := st.DerivationStamp(id, "ZoneLinks"); err != nil || !ok || rec == liveZoneLinksFP(t, st, id) {
		t.Fatalf("ZoneLinks stamp after the zone-set change = (%q, ok %v, err %v); want present and stale", rec, ok, err)
	}
}

// throwLogSQL is the Utility view's own statement, with the match inlined the
// way the component read API inlines its reserved binds (readapi.js
// bindQuery — these paths take no parameters).
func throwLogSQL(id int64) string {
	return fmt.Sprintf(
		`SELECT tz.zone FROM utility_events u LEFT JOIN event_zones tz
		 ON tz.match_id = u.match_id AND tz.src = 'utility' AND tz.seq = u.seq AND tz.role = 'throw'
		 WHERE u.match_id = %d`, id)
}

// componentZone runs stmt through the session's component read and returns
// the first row's first column as the zone it served.
func componentZone(t *testing.T, s *query.Session, stmt string) string {
	t.Helper()
	res := s.ComponentRead(stmt)
	if res.Err != "" {
		t.Fatalf("component read %q: %s", stmt, res.Err)
	}
	if len(res.Rows) != 1 || len(res.Rows[0]) != 1 {
		t.Fatalf("component read %q returned %d rows, want 1", stmt, len(res.Rows))
	}
	zone, _ := res.Rows[0][0].(string)
	return zone
}

// TestComponentReadRefreshesZoneLinkages is the regression for the component
// and console read path: after a zone-set edit drops the match's fingerprint,
// the throw log's own SQL serves the NEW set's zone — the read consults the
// staleness mark instead of rendering retired labels with no behind marker.
// A statement over another table, and a library-wide linkage read with no
// match to name, leave the linkages alone.
func TestComponentReadRefreshesZoneLinkages(t *testing.T) {
	st, id := zoneReadStore(t)
	var refreshed []int64
	st.SetZoneLinkRefresh(func(matchID int64) error {
		refreshed = append(refreshed, matchID)
		_, err := analytics.EnsureZoneLinks(st, matchID)
		return err
	})
	s := query.New(st)
	wantRefresh := func(want int) {
		t.Helper()
		if len(refreshed) != want {
			t.Fatalf("refreshed %d times = %v, want %d", len(refreshed), refreshed, want)
		}
	}

	// A matching fingerprint asks for the refresh (cheap short-circuit) and
	// serves the stored labels unchanged.
	if got := componentZone(t, s, throwLogSQL(id)); got != "Old" {
		t.Fatalf("zone before the edit = %q, want %q", got, "Old")
	}
	wantRefresh(1)

	// The zone-set edit retires the labels: the same read re-links first and
	// serves the new set's zone.
	selectNewZoneSet(t, st, id, "new", "New")
	if got := componentZone(t, s, throwLogSQL(id)); got != "New" {
		t.Fatalf("zone after the edit = %q, want %q (the read must re-link first)", got, "New")
	}
	wantRefresh(2)

	// The console's Run shares the check.
	selectNewZoneSet(t, st, id, "newer", "Newer")
	res := s.Run(context.Background(), fmt.Sprintf(
		`SELECT zone FROM event_zones WHERE match_id = %d AND src = 'utility' AND role = 'throw'`, id))
	if res.Err != "" {
		t.Fatalf("console run: %s", res.Err)
	}
	if len(res.Rows) != 1 || res.Rows[0][0] != "Newer" {
		t.Fatalf("console rows = %v, want the new set's zone", res.Rows)
	}
	wantRefresh(3)

	// A statement over another table, and a library-wide linkage read with no
	// match to name, take the linkages as stored (refreshing every match would
	// be the eager behaviour the lazy design avoids).
	if res := s.ComponentRead(fmt.Sprintf(`SELECT kind FROM events WHERE match_id = %d`, id)); res.Err != "" {
		t.Fatalf("component read over events: %s", res.Err)
	}
	if res := s.ComponentRead(`SELECT zone FROM event_zones`); res.Err != "" {
		t.Fatalf("library-wide component read: %s", res.Err)
	}
	wantRefresh(3)
}
