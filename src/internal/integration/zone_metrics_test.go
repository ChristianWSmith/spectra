package integration_test

// The zone metrics compute from the stored linkages (event_zones), and
// every scope partitions by "<map>|<zone_key>" — the owner's ruling: a zone
// label is unique neither within a set (names repeat freely) nor across
// maps, so "Bomb Site A" on de_mirage and the same-named zone on de_nuke
// must never fold into one row. This runs a match-grain zone metric against
// analyzed fixture data (the golden demo through analytics.ComputeContextProgress), then
// the career and map pools over it, pins the cross-map separation, and
// pins the map pool's crux: dirty an upstream match unit and the pool's
// read forces it fresh before summing rather than pooling stale rows.

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// zoneFixture is one zone labelled like a place every defuse map carries:
// the label the two maps below SHARE, so only the dim's map half tells the
// two apart.
func zoneFixture(label string) []models.Zone {
	return []models.Zone{{
		Label:   label,
		Name:    label,
		Polygon: [][2]float64{{0, 0}, {4096, 0}, {4096, 4096}, {0, 4096}},
	}}
}

// zoneMetricID resolves one seeded zone metric's definition id.
func zoneMetricID(t *testing.T, st *store.Store, name string) int64 {
	t.Helper()
	def, err := st.GetMetricByName(name)
	if err != nil {
		t.Fatalf("GetMetricByName(%s): %v", name, err)
	}
	return def.ID
}

// zoneDims collects the dim of every non-NULL value row.
func zoneDims(rows []models.MetricValue) []string {
	var out []string
	for _, v := range rows {
		if v.Value == nil {
			continue
		}
		out = append(out, v.Dim)
	}
	return out
}

func hasDim(dims []string, want string) bool {
	for _, d := range dims {
		if d == want {
			return true
		}
	}
	return false
}

func TestGoldenZoneMetricsCompute(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping golden-demo parse in -short mode")
	}
	if skip, reason := shouldSkip(demoPath); skip {
		t.Skip(reason)
	}
	m := parseGolden(t)

	st, err := store.Open(filepath.Join(t.TempDir(), "zone-metrics.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	const sharedLabel = "Bomb Site A"
	goldenMap := m.Match.Map
	if _, err := storetest.UpsertExtractedZoneSet(t, st, goldenMap, zoneFixture(sharedLabel)); err != nil {
		t.Fatalf("zone set %s: %v", goldenMap, err)
	}
	if _, err := storetest.UpsertExtractedZoneSet(t, st, "de_nuke", zoneFixture(sharedLabel)); err != nil {
		t.Fatalf("zone set de_nuke: %v", err)
	}

	goldenID, err := st.CreateMatchRow("golden-zone", "sha-golden-zone", 0)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	if err := st.SaveExtracted(goldenID, m); err != nil {
		t.Fatalf("SaveExtracted: %v", err)
	}
	if err := st.SetMatchStatus(goldenID, "ready", ""); err != nil {
		t.Fatalf("SetMatchStatus: %v", err)
	}
	seeded, err := st.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if err := analytics.ComputeContextProgress(context.Background(), st, goldenID, analytics.ConfigFrom(seeded, defaultBuy(), 0), nil); err != nil {
		t.Fatalf("analytics.ComputeContextProgress: %v", err)
	}

	// The player with the most kills in the golden match: the subject both
	// matches share, so the career pool has something to fold.
	res, err := st.RunReadOnly(
		`SELECT e.attacker FROM events AS e WHERE e.match_id = ? AND e.kind = 'kill' AND e.attacker <> ''
		 GROUP BY e.attacker ORDER BY COUNT(*) DESC, e.attacker LIMIT 1`,
		[]any{goldenID}, 1, 5000)
	if err != nil || len(res.Rows) == 0 {
		t.Fatalf("golden kill subject: rows=%d err=%v", len(res.Rows), err)
	}
	subject := res.Rows[0][0].(string)

	// A second match on another map, same zone label, one kill by the same
	// player, its linkages stored exactly as analyze writes them.
	nuke := &models.ExtractedMatch{
		Match:   models.Match{Map: "de_nuke", TickRate: 64},
		Players: []models.Player{{SteamID: subject, Name: "z", Side: "ct"}, {SteamID: "999999999999999999", Name: "q", Side: "t"}},
		Rounds:  []models.Round{{Number: 1, Winner: "ct", Reason: "CTWin", StartTick: 100, EndTick: 7620}},
		Events: []models.Event{{
			Tick: 100, Round: 1, Kind: models.EventKill, Attacker: subject, Victim: "999999999999999999",
			Weapon: "ak47", PosX: fptr(1024), PosY: fptr(1024), PosZ: fptr(0),
			AttackerPosX: fptr(1024), AttackerPosY: fptr(1024), AttackerPosZ: fptr(0),
		}},
	}
	nukeID, err := st.CreateMatchRow("/d/zone-nuke.dem", "sha-zone-nuke", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow(nuke): %v", err)
	}
	if err := st.SaveExtracted(nukeID, nuke); err != nil {
		t.Fatalf("SaveExtracted(nuke): %v", err)
	}
	// The kill is counted (kill_credit, the scoreboard's rule): the zone counts
	// gate on it, and this fixture skips ComputeContextProgress, so it writes the row itself.
	if err := st.WriteDerivation(nukeID, "KillCredit", "seed", []models.KillCredit{{Seq: 0, CountsAsKill: true, CountsAsDeath: true}}, store.Stamped(store.ReplaceKillCreditTx)); err != nil {
		t.Fatalf("ReplaceKillCredit(nuke): %v", err)
	}
	// Production stamps each analyzed match's derivations as part of analyze,
	// BEFORE the
	// match flips to ready (internal/library: analyze → SetMatchStatus). The
	// golden match above gets those stamps from
	// analytics.ComputeContextProgress; this fixture builds its rows directly, so it has to
	// carry the same stamps. Without them the match is "ready but never
	// analyzed" — a state the import path cannot produce — and the read gate
	// correctly refuses the unit as AnalysisPending, leaving no rows here.
	storetest.StampAnalyzed(t, st, nukeID)
	if err := st.SetMatchStatus(nukeID, "ready", ""); err != nil {
		t.Fatalf("SetMatchStatus(nuke): %v", err)
	}
	if err := st.WriteDerivation(nukeID, "ZoneLinks", zoneLinksStampOf(t, st, nukeID), []models.EventZone{
		{Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleAttacker, Zone: sharedLabel, ZoneKey: 0},
		{Src: models.EventZoneSrcEvent, Seq: 0, Role: models.EventZoneRoleVictim, Zone: sharedLabel, ZoneKey: 0},
	}, store.Stamped(store.ReplaceEventZonesTx)); err != nil {
		t.Fatalf("ReplaceEventZones: %v", err)
	}

	metrics.InstallReadGate(st)
	matchID := zoneMetricID(t, st, "match_zone_kills")
	careerID := zoneMetricID(t, st, "career_zone_kills")
	mapID := zoneMetricID(t, st, "map_zone_all_kills")

	// (1) The match-grain metric reads the golden match's analyzed linkages:
	// non-empty, every dim "<golden map>|<zone key>", every value present.
	got, err := st.GetMetricValuesForMatch(goldenID, []int64{matchID})
	if err != nil {
		t.Fatalf("GetMetricValuesForMatch(golden): %v", err)
	}
	goldenDims := zoneDims(got)
	if len(goldenDims) == 0 {
		t.Fatal("match_zone_kills returned no rows for the analyzed golden match")
	}
	for _, d := range goldenDims {
		if !strings.HasPrefix(d, goldenMap+"|") || d == goldenMap+"|" {
			t.Errorf("golden dim %q, want %q plus a zone key", d, goldenMap+"|")
		}
	}

	// (2) The second map's match, same zone LABEL: its dim names its own map.
	nukeRows, err := st.GetMetricValuesForMatch(nukeID, []int64{matchID})
	if err != nil {
		t.Fatalf("GetMetricValuesForMatch(nuke): %v", err)
	}
	if !hasDim(zoneDims(nukeRows), "de_nuke|0") {
		t.Errorf("nuke match dims = %v, want de_nuke|0", zoneDims(nukeRows))
	}

	// (3) The career pool keeps the two maps apart — the ruling: the same
	// label on two maps must not fold into one pooled row.
	careerRows, err := st.GetMetricValuesForPlayer(subject, []int64{careerID})
	if err != nil {
		t.Fatalf("GetMetricValuesForPlayer: %v", err)
	}
	careerDims := zoneDims(careerRows)
	if !hasDim(careerDims, "de_nuke|0") {
		t.Errorf("career dims = %v, want de_nuke|0 among them", careerDims)
	}
	folded := 0
	for _, d := range careerDims {
		if !strings.Contains(d, "|") {
			folded++
		}
	}
	if folded > 0 {
		t.Errorf("career pool folded %d row(s) without a map half: %v", folded, careerDims)
	}
	if len(careerDims) < 2 {
		t.Errorf("career dims = %v, want both maps' zones", careerDims)
	}

	// (4) The map pool reads that map's match-grain values (the map-bound
	// reference's own path), never the linkages themselves.
	mapRows, err := st.GetMetricValuesForMap("de_nuke", []int64{mapID})
	if err != nil {
		t.Fatalf("GetMetricValuesForMap: %v", err)
	}
	if !hasDim(zoneDims(mapRows), "de_nuke|0") {
		t.Errorf("map dims = %v, want de_nuke|0", zoneDims(mapRows))
	}

	// (5) The map pool's crux: dirty an upstream match unit — a semantic
	// edit of the match-grain metric bumps its version, and the cascade
	// bumps the pool with it — then read the pool again. The read must
	// force the upstream match units fresh BEFORE it sums: a pool that
	// summed the now-stale rows would store NULLs in their place (a behind
	// reference reads as NULL), so the values it serves prove the
	// recompute happened rather than a stale sum.
	stale := map[string]float64{}
	for _, v := range mapRows {
		if v.Value != nil {
			stale[v.Dim] = *v.Value
		}
	}
	if len(stale) == 0 {
		t.Fatal("the map pool has no non-NULL values to compare against")
	}
	upstream, err := st.GetMetricByName("match_zone_all_kills")
	if err != nil {
		t.Fatalf("GetMetricByName(match_zone_all_kills): %v", err)
	}
	savedUp, err := st.SaveBuiltinMetric(upstream, nil, true, store.MetricOverrideWrite{Shipped: upstream.Expr})
	if err != nil {
		t.Fatalf("semantic edit of the upstream: %v", err)
	}
	pool, err := st.GetMetricByName("map_zone_all_kills")
	if err != nil {
		t.Fatalf("GetMetricByName(map_zone_all_kills): %v", err)
	}
	poolFresh, err := st.UnitFresh(pool.ID, pool.Version, pool.Touched, store.RawScope{Map: "de_nuke"})
	if err != nil {
		t.Fatalf("UnitFresh(map pool): %v", err)
	}
	if poolFresh {
		t.Fatal("the map pool still reads fresh after its upstream's semantic edit")
	}
	reRead, err := st.GetMetricValuesForMap("de_nuke", []int64{mapID})
	if err != nil {
		t.Fatalf("GetMetricValuesForMap after the dirtying: %v", err)
	}
	served := map[string]float64{}
	for _, v := range reRead {
		if v.Value != nil {
			served[v.Dim] = *v.Value
		}
	}
	for dim, want := range stale {
		have, ok := served[dim]
		if !ok {
			t.Errorf("map pool lost %q after the dirtying — a stale sum serves NULL here", dim)
			continue
		}
		if have != want {
			t.Errorf("map pool %q = %v, want the recomputed %v", dim, have, want)
		}
	}
	// The upstream's nuke match unit reads fresh again: the read forced it
	// before summing (the P3 crux), rather than pooling stale rows.
	upFresh, err := st.UnitFresh(savedUp.ID, savedUp.Version, savedUp.Touched, store.RawScope{MatchID: nukeID})
	if err != nil {
		t.Fatalf("UnitFresh(upstream): %v", err)
	}
	if !upFresh {
		t.Error("the upstream's nuke match unit is still behind after the pool's read")
	}
}

func fptr(v float64) *float64 { return &v }

// zoneLinksStampOf is the ZoneLinks stamp analysis wrote for the match: a fixture that replaces
// the linkage rows keeps it, so the match stays current for ZoneLinks.
func zoneLinksStampOf(t *testing.T, st *store.Store, id int64) string {
	t.Helper()
	fp, ok, err := st.DerivationStamp(id, store.ZoneLinksDerivation)
	if err != nil || !ok {
		t.Fatalf("ZoneLinks stamp of match %d = (%q, %v, %v); want the analysis stamp", id, fp, ok, err)
	}
	return fp
}
