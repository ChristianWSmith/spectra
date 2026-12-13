package analytics

// The zone-event linkages (schema.sql event_zones): Compute writes them beside
// grenade_links, resolved against the map's active zone set — and a read that
// finds its ZoneLinks stamp missing or not equal to the live fingerprint (which
// folds in the map's effective zone set) re-links the match (EnsureZoneLinks). A map with no zone set still gets its
// rows, every zone the honest unknown.

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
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

// zoneLinkKey is one linkage's identity as it is keyed in the table.
func zoneLinkKey(r models.EventZone) string {
	return fmt.Sprintf("%s/%d/%s", r.Src, r.Seq, r.Role)
}

func mustEventZones(t *testing.T, st *store.Store, id int64) []models.EventZone {
	t.Helper()
	rows, err := st.EventZoneRows(id)
	if err != nil {
		t.Fatalf("EventZoneRows: %v", err)
	}
	return rows
}

// TestComputeWritesZoneLinkages pins the analyze-time write: every linkable
// party of every plotted event kind gets one row (a kill needs BOTH of its
// parties — the kd view shows it as a kill and as a death), the utility row
// gets its throw and its detonation, and a map with no zone set records every
// zone as the honest unknown instead of skipping the row.
func TestComputeWritesZoneLinkages(t *testing.T) {
	st, id := seedZoneLinkMatch(t)

	if err := Compute(st, id, stampCfg(1)); err != nil {
		t.Fatalf("Compute: %v", err)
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
	if err := Compute(st, id, stampCfg(1)); err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if _, err := st.UpsertExtractedZoneSet("de_cache", zoneLinkSquares()); err != nil {
		t.Fatalf("UpsertExtractedZoneSet: %v", err)
	}
	if rec, ok, err := st.DerivationStamp(id, "ZoneLinks"); err != nil || !ok || rec == liveLinksFP(t, st, id) {
		t.Fatalf("ZoneLinks stamp after a zone-set change = (%q, ok %v, err %v); want present and stale", rec, ok, err)
	}
	rows := EnsureOrFatal(t, st, id)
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
	// A fresh fingerprint serves what is stored: write a marker under the current
	// hash and the next read must return it untouched instead of re-linking.
	hash := liveLinksFP(t, st, id)
	marker := []models.EventZone{{Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleAttacker, Zone: "marker", ZoneKey: 0}}
	if err := st.ReplaceEventZones(id, marker, hash); err != nil {
		t.Fatalf("ReplaceEventZones: %v", err)
	}
	got, err := EnsureZoneLinks(st, id)
	if err != nil {
		t.Fatalf("EnsureZoneLinks (fresh): %v", err)
	}
	if len(got) != 1 || got[0].Zone != "marker" {
		t.Fatalf("a fresh fingerprint re-linked the match: %v, want the stored marker", got)
	}
	// A different active set changes the content: the write hook drops the
	// fingerprint again and the read re-links against the new set.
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
	if rec, ok, err := st.DerivationStamp(id, "ZoneLinks"); err != nil || !ok || rec == liveLinksFP(t, st, id) {
		t.Fatalf("ZoneLinks stamp after selecting another set = (%q, ok %v, err %v); want present and stale", rec, ok, err)
	}
	rows = EnsureOrFatal(t, st, id)
	if len(rows) != len(want) {
		t.Fatalf("re-linked rows = %d, want %d", len(rows), len(want))
	}
	for _, r := range rows {
		if r.Zone != "Big" {
			t.Errorf("%s = %q, want %q (the selected set)", zoneLinkKey(r), r.Zone, "Big")
		}
	}
}

// liveLinksFP is the ZoneLinks fingerprint a read of match id computes right now:
// the match's tick rate and the map's effective zone set (none: the empty set).
func liveLinksFP(t *testing.T, st *store.Store, id int64) string {
	t.Helper()
	m, err := st.GetMatch(id)
	if err != nil {
		t.Fatalf("GetMatch: %v", err)
	}
	zh, err := store.ZoneSetZonesHash(nil)
	if err != nil {
		t.Fatalf("ZoneSetZonesHash: %v", err)
	}
	if set, ok, err := st.ActiveZoneSet(m.Map); err != nil {
		t.Fatalf("ActiveZoneSet: %v", err)
	} else if ok {
		if zh, err = store.ZoneSetZonesHash(set.Zones); err != nil {
			t.Fatalf("ZoneSetZonesHash: %v", err)
		}
	}
	fp, err := ZoneLinksFingerprint(m.TickRate, zh)
	if err != nil {
		t.Fatalf("ZoneLinksFingerprint: %v", err)
	}
	return fp
}

// EnsureOrFatal is EnsureZoneLinks for a test.
func EnsureOrFatal(t *testing.T, st *store.Store, id int64) []models.EventZone {
	t.Helper()
	rows, err := EnsureZoneLinks(st, id)
	if err != nil {
		t.Fatalf("EnsureZoneLinks: %v", err)
	}
	return rows
}

// TestZoneLinksStampMatchesTheSetUsedForLinkages pins the invariant the
// ZoneLinks stamp exists for: the stored fingerprint describes the set the
// stored rows were RESOLVED AGAINST — derived from that very set
// (store.ZoneSetZonesHash over the loaded zones), never from a separate hash
// read a zone-set write could race between. Analyze and the lazy read both
// satisfy it, and a record left inconsistent by a write that landed without
// its invalidation hook (the aftermath the race would produce: rows and
// fingerprint of set A while the map now resolves against set B) is repaired
// by the next read instead of being served.
func TestZoneLinksStampMatchesTheSetUsedForLinkages(t *testing.T) {
	st, id := seedZoneLinkMatch(t)
	if err := Compute(st, id, stampCfg(1)); err != nil {
		t.Fatalf("Compute: %v", err)
	}
	// Analyze wrote rows resolved against the map's set — absent here, so the
	// empty content — and stored exactly that hash beside them.
	emptyFP := liveLinksFP(t, st, id)
	if rec, ok, err := st.DerivationStamp(id, "ZoneLinks"); err != nil || !ok || rec != emptyFP {
		t.Fatalf("fingerprint after analyze = (%q, %v, %v), want the empty-set fingerprint %q", rec, ok, err, emptyFP)
	}

	// A zone set arrives: the hook drops the record, the read re-links, and
	// the stored fingerprint equals the hash of the set those rows came from
	// (the map-based vs loaded-set spelling parity lives in store's
	// TestZoneSetHashAgreesWithTheLoadedSet — only one spelling is exported).
	if _, err := st.UpsertExtractedZoneSet("de_cache", zoneLinkSquares()); err != nil {
		t.Fatalf("UpsertExtractedZoneSet: %v", err)
	}
	EnsureOrFatal(t, st, id)
	eff := liveLinksFP(t, st, id)
	if rec, ok, err := st.DerivationStamp(id, "ZoneLinks"); err != nil || !ok || rec != eff {
		t.Fatalf("fingerprint after re-link = (%q, %v, %v), want %q", rec, ok, err, eff)
	}

	// The race aftermath, made stateable: rows resolved against set A with
	// A's fingerprint, while the map now resolves against set B (the set
	// change fired its hook, then the old record was put back — exactly what
	// a write landing between the old two reads left behind). The next read
	// must not serve this: it re-links against B and stores B's hash, so the
	// stored fingerprint again describes the rows it sits beside.
	rowsA := EnsureOrFatal(t, st, id)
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
	if err := st.ReplaceEventZones(id, rowsA, eff); err != nil {
		t.Fatalf("ReplaceEventZones (stale record): %v", err)
	}
	rowsB := EnsureOrFatal(t, st, id)
	bFP := liveLinksFP(t, st, id)
	if rec, ok, err := st.DerivationStamp(id, "ZoneLinks"); err != nil || !ok || rec != bFP {
		t.Fatalf("fingerprint after repairing the stale record = (%q, %v, %v), want %q (the fingerprint of the set the rows were resolved against)", rec, ok, err, bFP)
	}
	for _, r := range rowsB {
		if r.Zone != "Big" {
			t.Fatalf("%s = %q, want %q (the set in force, not the fingerprint's)", zoneLinkKey(r), r.Zone, "Big")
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
	rows := ZoneLinks(events, utils, zoneList)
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

// TestZoneLinksLazyRerunMatchesFullPass is the parity pin between the two
// writers of the ZoneLinks derivation. The analyze pass feeds ZoneLinks the
// utility rows it just computed (Utility's slice order, seq = index); the lazy
// runner reloads them from storage (GetUtility, ORDER BY seq) and the stored
// events. A linkage that moved under the reload would name a different
// utility row for the same role, so: after a full pass, a stale stamp forces a
// lazy re-run, and the re-run's rows must equal the full pass's rows exactly.
func TestZoneLinksLazyRerunMatchesFullPass(t *testing.T) {
	st, id := seedZoneLinkMatch(t)
	if _, err := st.UpsertExtractedZoneSet("de_cache", zoneLinkSquares()); err != nil {
		t.Fatalf("UpsertExtractedZoneSet: %v", err)
	}
	if err := Compute(st, id, stampCfg(1)); err != nil {
		t.Fatalf("Compute: %v", err)
	}
	full, err := st.EventZoneRows(id)
	if err != nil {
		t.Fatalf("EventZoneRows (full pass): %v", err)
	}
	if len(full) == 0 {
		t.Fatal("the full pass wrote no linkages: the fixture does not exercise ZoneLinks")
	}
	// Make the stored stamp stale (a fingerprint no live read computes), so the
	// next read is a lazy re-run over the stored rows and utility.
	if err := st.ReplaceEventZones(id, nil, "stale-before-rerun"); err != nil {
		t.Fatalf("ReplaceEventZones (stale): %v", err)
	}
	lazy := EnsureOrFatal(t, st, id)
	if len(lazy) != len(full) {
		t.Fatalf("lazy re-run wrote %d linkages, full pass %d", len(lazy), len(full))
	}
	byKey := map[string]models.EventZone{}
	for _, r := range full {
		byKey[zoneLinkKey(r)] = r
	}
	for _, r := range lazy {
		want, ok := byKey[zoneLinkKey(r)]
		if !ok {
			t.Errorf("lazy re-run has %s, the full pass does not", zoneLinkKey(r))
			continue
		}
		if r.Zone != want.Zone || r.ZoneKey != want.ZoneKey {
			t.Errorf("%s = (%q, %d) lazily, (%q, %d) in the full pass",
				zoneLinkKey(r), r.Zone, r.ZoneKey, want.Zone, want.ZoneKey)
		}
	}
	stored, err := st.EventZoneRows(id)
	if err != nil {
		t.Fatalf("EventZoneRows (lazy): %v", err)
	}
	if len(stored) != len(full) {
		t.Fatalf("stored after the lazy re-run = %d rows, full pass %d", len(stored), len(full))
	}
	for i := range stored {
		if stored[i].Src != full[i].Src || stored[i].Seq != full[i].Seq || stored[i].Role != full[i].Role ||
			stored[i].Zone != full[i].Zone || stored[i].ZoneKey != full[i].ZoneKey {
			t.Fatalf("stored row %d after the lazy re-run = %+v, full pass %+v", i, stored[i], full[i])
		}
	}
}
