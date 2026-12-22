package analytics

// The zone-event linkages (schema.sql event_zones): ComputeContextDeferCareer writes them beside
// grenade_links, resolved against the map's active zone set. A zone-set write
// deletes the match's ZoneLinks stamp (store zoneSetChanged), and the recompute
// batch re-links it; reads only read the stored rows. A map with no zone set
// still gets its rows, every zone the honest unknown.

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

// zoneLinkFixture is a one-round match on de_cache whose events cover every
// linkage shape: a kill (both parties), a throw and its detonation (the
// utility row's input, entity-linked through detail_json), and a hit (both
// parties again). Every point sits in a known square, and every z is set.
func zoneLinkFixture() *models.ExtractedMatch {
	em := tradeFixture()
	em.Match.Path = "/d/zone-links.dem"
	em.Match.SHA256 = "sha-zone-links"
	em.Events = []models.Event{
		{Tick: 100, Round: 1, Kind: models.EventKill, Attacker: "X", Victim: "A", Weapon: "ak47",
			PosX: tradeF(10), PosY: tradeF(10), PosZ: tradeF(5),
			AttackerPosX: tradeF(200), AttackerPosY: tradeF(200), AttackerPosZ: tradeF(5)},
		{Tick: 200, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "B", Weapon: "Smoke Grenade",
			PosX: tradeF(300), PosY: tradeF(300), PosZ: tradeF(7),
			DetailJSON: `{"entity":7}`},
		{Tick: 210, Round: 1, Kind: models.EventGrenade, Attacker: "B", Weapon: "Smoke Grenade",
			PosX: tradeF(400), PosY: tradeF(400), PosZ: tradeF(9),
			DetailJSON: `{"entity":7}`},
		{Tick: 300, Round: 1, Kind: models.EventDamage, Attacker: "B", Victim: "X", Weapon: "ak47", Dmg: 30,
			PosX: tradeF(60), PosY: tradeF(60), PosZ: tradeF(5),
			AttackerPosX: tradeF(250), AttackerPosY: tradeF(250), AttackerPosZ: tradeF(5)},
	}
	return em
}

// zoneLinkSquares is two disjoint squares: Alpha covers the small-coordinate
// points, Beta the large ones.
func zoneLinkSquares() []models.Zone {
	return []models.Zone{
		{Name: "alpha", Label: "Alpha", Polygon: [][2]float64{{0, 0}, {100, 0}, {100, 100}, {0, 100}}},
		{Name: "beta", Label: "Beta", Polygon: [][2]float64{{150, 150}, {500, 150}, {500, 500}, {150, 500}}},
	}
}

// seedZoneLinkMatch stores zoneLinkFixture under its own path/sha and returns
// the store and match id (the match is analyzed by the test itself).
func seedZoneLinkMatch(t *testing.T) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "seedzonelink.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	em := zoneLinkFixture()
	id, err := st.CreateMatchRow(em.Match.Path, em.Match.SHA256, 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(id, em); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	return st, id
}

// seedExtractedZoneSet stores a map's extracted zones through
// ApplyExtraction, the production write (the map-pack extraction carries
// each map's pack record and its zones in one payload) — this file's
// cycle-forced twin of storetest.UpsertExtractedZoneSet, the same way
// manualWriteback / playerRoundMoney above are twins of storetest's:
// storetest imports this package, so an in-package test here cannot
// import it back. The deleted Store.UpsertExtractedZoneSet had no
// production caller, so the entry point is this path everywhere.
//
// TWIN: storetest.UpsertExtractedZoneSet (and internal/store's
// seedExtractedZoneSet for its own tests) carry this same logic —
// same ApplyExtraction payload, the map's pack record passed
// through unchanged when the fixture already seeded one (the write
// replaces the row in place) or the minimal record when it did not (an
// extracted zone set never exists without its map's pack), and the set
// id read back from the ONE extracted set the map keeps. Keep the twins
// identical.
func seedExtractedZoneSet(t *testing.T, st *store.Store, mapName string, zones []models.Zone) (int64, error) {
	t.Helper()
	pack, ok, err := st.MapPack(mapName)
	if err != nil {
		return 0, err
	}
	if !ok {
		pack = models.MapPack{Map: mapName}
	}
	if _, err := st.ApplyExtraction(store.ExtractionWrite{
		Packs: []store.MapPackWrite{{Pack: pack, Zones: zones}},
	}); err != nil {
		return 0, err
	}
	sets, err := st.ListZoneSets(mapName, []string{"extracted"})
	if err != nil {
		return 0, err
	}
	if len(sets) != 1 {
		return 0, fmt.Errorf("extracted zone set of %s = %d rows, want 1", mapName, len(sets))
	}
	return sets[0].ID, nil
}

// zoneLinkKey is one linkage's identity as it is keyed in the table.
func zoneLinkKey(r models.EventZone) string {
	return fmt.Sprintf("%s/%d/%s", r.Src, r.Seq, r.Role)
}

func mustEventZones(t *testing.T, st *store.Store, id int64) []models.EventZone {
	t.Helper()
	res, err := st.QueryMetric(context.Background(),
		`SELECT src, seq, role, zone, zone_key FROM event_zones WHERE match_id = ? ORDER BY src, seq, role`,
		[]any{id})
	if err != nil {
		t.Fatalf("event_zones read: %v", err)
	}
	out := make([]models.EventZone, 0, len(res.Rows))
	for _, row := range res.Rows {
		r := models.EventZone{MatchID: id, Src: row[0].(string), Seq: int(row[1].(int64)), Role: row[2].(string), ZoneKey: -1}
		if row[4] != nil {
			r.ZoneKey = int(row[4].(int64))
			r.Zone = row[3].(string)
		}
		out = append(out, r)
	}
	return out
}

// TestComputeWritesZoneLinkages pins the analyze-time write: every linkable
// party of every plotted event kind gets one row (a kill needs BOTH of its
// parties — the kd view shows it as a kill and as a death), the utility row
// gets its throw and its detonation, and a map with no zone set records every
// zone as the honest unknown instead of skipping the row.
func TestComputeWritesZoneLinkages(t *testing.T) {
	st, id := seedZoneLinkMatch(t)

	if err := ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}
	rows := mustEventZones(t, st, id)
	wantKeys := []string{
		"event/0/attacker", "event/0/victim",
		"event/1/attacker", // the throw origin
		"event/2/attacker", // the blast
		"event/3/attacker", "event/3/victim",
		"utility/0/throw", "utility/0/det",
	}
	got := map[string]models.EventZone{}
	for _, r := range rows {
		got[zoneLinkKey(r)] = r
	}
	if len(got) != len(wantKeys) {
		t.Fatalf("linkages = %d rows (%v), want %d", len(rows), keysOf(got), len(wantKeys))
	}
	for _, k := range wantKeys {
		if _, ok := got[k]; !ok {
			t.Errorf("missing linkage %s", k)
		}
	}
	// No zone set for the map yet: every zone is NULL (ZoneKey < 0), never a guess.
	for _, r := range rows {
		if r.Zone != "" || r.ZoneKey >= 0 {
			t.Errorf("%s = (%q, %d), want the unknown spelling with no zone set", zoneLinkKey(r), r.Zone, r.ZoneKey)
		}
	}
	// The fingerprint was written with the rows, so a later zone-set write can
	// tell the linkage is stale.
	if _, ok, err := st.DerivationStamp(id, "ZoneLinks"); err != nil || !ok {
		t.Fatalf("zone scan record after analyze = ok %v, err %v; want present", ok, err)
	}
}

// TestZoneLinksResolveAgainstTheActiveSet: the zones arrive after analysis, the
// zone-set write drops the stale fingerprint, and the next read re-links every
// point against them — then serves the stored rows while the fingerprint still
// matches (the lazy twin does not re-link a fresh match).
func TestZoneLinksResolveAgainstTheActiveSet(t *testing.T) {
	st, id := seedZoneLinkMatch(t)
	if err := ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer: %v", err)
	}
	if _, err := seedExtractedZoneSet(t, st, "de_cache", zoneLinkSquares()); err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	// A zone-set write deletes the ZoneLinks stamp (the match reads behind); it
	// never re-links on its own, and the stored rows stay until the recompute.
	if _, ok, err := st.DerivationStamp(id, "ZoneLinks"); err != nil || ok {
		t.Fatalf("ZoneLinks stamp after a zone-set change = (ok %v, err %v); want deleted", ok, err)
	}
	if err := ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer (recompute): %v", err)
	}
	rows := mustEventZones(t, st, id)
	want := map[string]string{
		"event/0/attacker": "Beta",  // the killer stood at 200,200
		"event/0/victim":   "Alpha", // the victim fell at 10,10
		"event/1/attacker": "Beta",  // throw origin 300,300
		"event/2/attacker": "Beta",  // blast 400,400
		"event/3/attacker": "Beta",  // the shooter at 250,250
		"event/3/victim":   "Alpha", // the hit landed at 60,60
		"utility/0/throw":  "Beta",
		"utility/0/det":    "Beta",
	}
	if len(rows) != len(want) {
		t.Fatalf("linkages = %d, want %d", len(rows), len(want))
	}
	for _, r := range rows {
		if r.Zone != want[zoneLinkKey(r)] {
			t.Errorf("%s = %q, want %q", zoneLinkKey(r), r.Zone, want[zoneLinkKey(r)])
		}
		if r.ZoneKey < 0 {
			t.Errorf("%s has no zone key after re-linking", zoneLinkKey(r))
		}
	}
	// A different active set: the recompute resolves against it.
	mine, err := st.SaveUserZoneSet(models.ZoneSet{
		Name: "mine", Map: "de_cache",
		Zones: []models.Zone{{Name: "big", Label: "Big", Polygon: [][2]float64{{0, 0}, {1000, 0}, {1000, 1000}, {0, 1000}}}},
	})
	if err != nil {
		t.Fatalf("SaveUserZoneSet: %v", err)
	}
	if err := st.SetActiveZoneSet("de_cache", mine.ID); err != nil {
		t.Fatalf("SetActiveZoneSet: %v", err)
	}
	if err := ComputeContextDeferCareer(context.Background(), st, id, stampCfg(), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer (selected set): %v", err)
	}
	rows = mustEventZones(t, st, id)
	if len(rows) != len(want) {
		t.Fatalf("re-linked rows = %d, want %d", len(rows), len(want))
	}
	for _, r := range rows {
		if r.Zone != "Big" {
			t.Errorf("%s = %q, want %q (the selected set)", zoneLinkKey(r), r.Zone, "Big")
		}
	}
}

func keysOf(rows map[string]models.EventZone) []string {
	out := make([]string, 0, len(rows))
	for k := range rows {
		out = append(out, k)
	}
	return out
}

// TestZoneLinksCarryTheEventZ pins the z half of the resolution: a utility
// row's throw and detonation take their z from the events they were built from
// (the throw log's det_z subquery, resolved once here), and a zone band that
// only one of the two heights falls into therefore names two different zones.
// Losing the z would flatten both to the first containing zone.
func TestZoneLinksCarryTheEventZ(t *testing.T) {
	band := func(label string, lo, hi float64) models.Zone {
		return models.Zone{
			Name: label, Label: label,
			Polygon: [][2]float64{{0, 0}, {500, 0}, {500, 500}, {0, 500}},
			ZMin:    tradeF(lo), ZMax: tradeF(hi),
		}
	}
	zoneList := []models.Zone{band("low", -1000, 8), band("high", 9, 1000)}
	// Two floors: the pack's layer bands pick which zone a point's z can fall into.
	layers := []zones.LayerBand{{ZMin: tradeF(-1000), ZMax: tradeF(8)}, {ZMin: tradeF(9), ZMax: tradeF(1000)}}

	events := []models.Event{
		{Seq: 1, Tick: 200, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "B", Weapon: "Smoke Grenade",
			PosX: tradeF(300), PosY: tradeF(300), PosZ: tradeF(7), DetailJSON: `{"entity":7}`},
		{Seq: 2, Tick: 210, Round: 1, Kind: models.EventGrenade, Attacker: "B", Weapon: "Smoke Grenade",
			PosX: tradeF(400), PosY: tradeF(400), PosZ: tradeF(9), DetailJSON: `{"entity":7}`},
	}
	utils := []models.UtilityEvent{
		{Seq: 0, Tick: 210, ThrowTick: 200, Round: 1, Thrower: "B", Kind: "smoke",
			ThrowX: tradeF(300), ThrowY: tradeF(300), DetX: tradeF(400), DetY: tradeF(400)},
	}
	rows := ZoneLinks(events, utils, zoneList, layers)
	got := map[string]string{}
	for _, r := range rows {
		got[zoneLinkKey(r)] = r.Zone
	}
	if got["event/1/attacker"] != "low" {
		t.Errorf("throw origin z = 7 → %q, want %q", got["event/1/attacker"], "low")
	}
	if got["event/2/attacker"] != "high" {
		t.Errorf("blast z = 9 → %q, want %q", got["event/2/attacker"], "high")
	}
	if got["utility/0/throw"] != "low" {
		t.Errorf("utility throw zone = %q, want %q (its z comes from the paired throw event)", got["utility/0/throw"], "low")
	}
	if got["utility/0/det"] != "high" {
		t.Errorf("utility det zone = %q, want %q (its z comes from the detonation event)", got["utility/0/det"], "high")
	}
}

// TestResolveZoneLinkNearestCentroidFallback: a point outside every carved region is not
// NULL when the map has a zone set. It takes the nearest centroid (zones.Membership's
// fallback), so the stored linkage names the zone the point is closest to.
func TestResolveZoneLinkNearestCentroidFallback(t *testing.T) {
	zoneList := zoneLinkSquares() // Alpha 0..100, Beta 150..500; both carved, gap between them
	rz := zones.NewResolver(zoneList, nil)
	cases := []struct {
		name string
		x, y float64
		want string
		idx  int
	}{
		// (300,10) sits in the gap, nearer Alpha's centroid (50,50) than Beta's (325,325).
		{"gap nearer alpha", 300, 10, "Alpha", 0},
		// (400,400) is outside both regions, nearer Beta's centroid.
		{"outside nearer beta", 400, 400, "Beta", 1},
		// Far off the map: still the nearest centroid, never the unknown spelling.
		{"far outside", -500, -500, "Alpha", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x, y := c.x, c.y
			label, idx := resolveZoneLink(rz, zoneList, &x, &y, nil)
			if idx != c.idx || label != c.want {
				t.Errorf("resolveZoneLink(%v,%v) = (%q, %d), want (%q, %d)", x, y, label, idx, c.want, c.idx)
			}
		})
	}
}

// TestResolveZoneLinkUnknownSpellings: a missing x or y, and a map with no zone set, are the
// honest unknown ("", -1); a zone with no label is named by its name.
func TestResolveZoneLinkUnknownSpellings(t *testing.T) {
	zoneList := zoneLinkSquares()
	rz := zones.NewResolver(zoneList, nil)
	x, y := 50.0, 50.0
	if label, idx := resolveZoneLink(rz, zoneList, nil, &y, nil); label != "" || idx != -1 {
		t.Errorf("nil x = (%q, %d), want unknown", label, idx)
	}
	if label, idx := resolveZoneLink(rz, zoneList, &x, nil, nil); label != "" || idx != -1 {
		t.Errorf("nil y = (%q, %d), want unknown", label, idx)
	}
	empty := zones.NewResolver(nil, nil)
	if label, idx := resolveZoneLink(empty, nil, &x, &y, nil); label != "" || idx != -1 {
		t.Errorf("no zone set = (%q, %d), want unknown", label, idx)
	}
	named := []models.Zone{{Name: "named-only", Polygon: [][2]float64{{0, 0}, {100, 0}, {100, 100}, {0, 100}}}}
	if label, idx := resolveZoneLink(zones.NewResolver(named, nil), named, &x, &y, nil); label != "named-only" || idx != 0 {
		t.Errorf("unlabelled zone = (%q, %d), want (%q, 0)", label, idx, "named-only")
	}
}

// TestZoneLinksFallbackIsStored: the analyze-time write takes the same fallback. A kill whose
// attacker stood in the gap between carved regions is stored against the nearest zone, not NULL.
func TestZoneLinksFallbackIsStored(t *testing.T) {
	zoneList := zoneLinkSquares()
	events := []models.Event{
		{Tick: 100, Round: 1, Kind: models.EventKill, Attacker: "X", Victim: "A", Weapon: "ak47",
			PosX: tradeF(10), PosY: tradeF(10), PosZ: tradeF(5),
			AttackerPosX: tradeF(300), AttackerPosY: tradeF(10), AttackerPosZ: tradeF(5)},
	}
	rows := ZoneLinks(events, nil, zoneList, nil)
	got := map[string]models.EventZone{}
	for _, r := range rows {
		got[zoneLinkKey(r)] = r
	}
	att, ok := got["event/0/attacker"]
	if !ok {
		t.Fatalf("no attacker linkage; rows = %v", keysOf(got))
	}
	if att.Zone != "Alpha" || att.ZoneKey != 0 {
		t.Errorf("attacker in the gap = (%q, %d), want the nearest zone (%q, 0)", att.Zone, att.ZoneKey, "Alpha")
	}
	if vic := got["event/0/victim"]; vic.Zone != "Alpha" || vic.ZoneKey != 0 {
		t.Errorf("victim at 10,10 = (%q, %d), want (%q, 0)", vic.Zone, vic.ZoneKey, "Alpha")
	}
}

// TestZoneLinkThrowReachesPins: the real writer's utility-side throw linkage (zonelinks, src
// 'utility') is what a pin reads. A pin made before the zone set exists snapshots the unknown and
// shows it as a dash; once the link is written the live read names the zone, and a pin made after
// the link snapshots it too.
func TestZoneLinkThrowReachesPins(t *testing.T) {
	st, id := seedZoneLinkMatch(t)
	ctx := context.Background()
	if err := ComputeContextDeferCareer(ctx, st, id, stampCfg(), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer (no zone set): %v", err)
	}
	if err := st.PinUtility(id, 200, "B", "smoke"); err != nil {
		t.Fatalf("PinUtility before the link: %v", err)
	}
	rows, err := st.ListUtilityPins("smoke")
	if err != nil || len(rows) != 1 || rows[0].Zone != "" {
		t.Fatalf("pin before the link = %+v err %v, want an empty zone", rows, err)
	}

	if _, err := seedExtractedZoneSet(t, st, "de_cache", zoneLinkSquares()); err != nil {
		t.Fatalf("seedExtractedZoneSet: %v", err)
	}
	if err := ComputeContextDeferCareer(ctx, st, id, stampCfg(), nil); err != nil {
		t.Fatalf("ComputeContextDeferCareer (with zone set): %v", err)
	}
	rows, err = st.ListUtilityPins("smoke")
	if err != nil || len(rows) != 1 || rows[0].Zone != "Beta" {
		t.Fatalf("pin before the link, after it is written = %+v err %v, want live zone Beta", rows, err)
	}

	if err := st.UnpinUtility(id, 200, "B", "smoke"); err != nil {
		t.Fatalf("UnpinUtility: %v", err)
	}
	if err := st.PinUtility(id, 200, "B", "smoke"); err != nil {
		t.Fatalf("PinUtility after the link: %v", err)
	}
	res, err := st.QueryMetric(ctx, `SELECT zone FROM utility_pins WHERE match_id = ?`, []any{id})
	if err != nil || len(res.Rows) != 1 || res.Rows[0][0] != "Beta" {
		t.Errorf("snapshot of a pin after the link = %v err %v, want Beta", res.Rows, err)
	}
}
