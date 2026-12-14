package integration_test

// The all-players zone statistics (the Match and Maps zone views' aggregate
// rows): the owner's ruling — "Humans only — sum the columns you'd have
// shown" — pinned three ways.
//
//   1. The all-players row equals the SUM of the per-player rows of the same
//      kind, and a bot's linked events appear in neither (the humans-only
//      guard stays in the folded body).
//   2. K/D is a RATIO OF SUMS, never an average of the per-player ratios:
//      a zone where one player goes 4/1 and another 0/9 must read 4/10 =
//      0.4, not the mean of 4.0 and 0.0. This is the pin that catches a
//      naive fold.
//   3. The map pool composes the same way across that map's matches: pooled
//      kills ÷ pooled deaths over every match, equal to the sum of the
//      per-player map columns.

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// The fixture's three players: two humans and one synthetic bot key (the
// extractor's accumulator key, high byte 0xFF — models.IsBotKey), whose
// linked events must reach neither the per-player columns nor the total.
const (
	aggHumanA = "76561198000000001"
	aggHumanB = "76561198000000002"
	aggBot    = "18374686479671623681"
)

// aggKill is one kill event with its positions inside the fixture zone's
// square (the linkage is written directly; the positions keep the fixture
// honest against a future linkage refresh).
func aggKill(tick int, attacker, victim string) models.Event {
	return models.Event{
		Tick: tick, Round: 1, Kind: models.EventKill,
		Attacker: attacker, Victim: victim, Weapon: "ak47",
		PosX: fptr(1024), PosY: fptr(1024), PosZ: fptr(0),
		AttackerPosX: fptr(1024), AttackerPosY: fptr(1024), AttackerPosZ: fptr(0),
	}
}

// aggLink is one stored linkage row for the match's single zone (key 0).
func aggLink(seq int, role string) models.EventZone {
	return models.EventZone{
		Src: models.EventZoneSrcEvent, Seq: seq, Role: role,
		Zone: "Bomb Site A", ZoneKey: 0,
	}
}

// saveAggregateMatch stores one ready, analyzed match on mapName with the
// given events and linkages, and returns its id. The production stamp order
// (analyze → stamp the derivations → SetMatchStatus) is preserved: a match
// that is "ready but never analyzed" is a state the import path cannot
// produce, and the read gate refuses such a unit.
func saveAggregateMatch(t *testing.T, st *store.Store, path, sha string, seed int64, mapName string,
	events []models.Event, links []models.EventZone) int64 {
	t.Helper()
	m := &models.ExtractedMatch{
		Match: models.Match{Map: mapName, TickRate: 64},
		Players: []models.Player{
			{SteamID: aggHumanA, Name: "alice", Side: "ct"},
			{SteamID: aggHumanB, Name: "bob", Side: "t"},
			{SteamID: aggBot, Name: "BOT Carol", Side: "t"},
		},
		Rounds: []models.Round{{Number: 1, Winner: "ct", Reason: "CTWin", StartTick: 100, EndTick: 7620}},
		Events: events,
	}
	id, err := st.CreateMatchRow(path, sha, seed)
	if err != nil {
		t.Fatalf("CreateMatchRow(%s): %v", path, err)
	}
	if err := st.SaveExtracted(id, m); err != nil {
		t.Fatalf("SaveExtracted(%s): %v", path, err)
	}
	// The credit rows the zone counts gate on (kill_credit, damage_credit): this
	// fixture skips Compute, so it writes the counted kills and damage itself.
	var kcs []models.KillCredit
	var dcs []models.DamageCredit
	for i, ev := range events {
		switch ev.Kind {
		case models.EventKill:
			kcs = append(kcs, models.KillCredit{Seq: i, CountsAsKill: true, CountsAsDeath: true})
		case models.EventDamage:
			dcs = append(dcs, models.DamageCredit{Seq: i, Counts: true})
		}
	}
	if err := st.ReplaceKillCredit(id, kcs); err != nil {
		t.Fatalf("ReplaceKillCredit(%s): %v", path, err)
	}
	if err := st.ReplaceDamageCredit(id, dcs); err != nil {
		t.Fatalf("ReplaceDamageCredit(%s): %v", path, err)
	}
	storetest.StampAnalyzed(t, st, id)
	if err := st.SetMatchStatus(id, "ready", ""); err != nil {
		t.Fatalf("SetMatchStatus(%s): %v", path, err)
	}
	if err := st.ReplaceEventZones(id, links, zoneLinksStampOf(t, st, id)); err != nil {
		t.Fatalf("ReplaceEventZones(%s): %v", path, err)
	}
	return id
}

// aggValue is one row's value keyed by subject, failing when the row is
// absent or NULL — an absent row is a broken fixture, never a zero.
func aggValue(t *testing.T, rows []models.MetricValue, subject string) float64 {
	t.Helper()
	for _, r := range rows {
		if r.SubjectKey == subject {
			if r.Value == nil {
				t.Fatalf("subject %q has a NULL value", subject)
			}
			return *r.Value
		}
	}
	t.Fatalf("no row for subject %q among %d rows", subject, len(rows))
	return 0
}

func aggNear(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// TestZoneAggregateMetricsCompute is the value pin for the all-players zone
// statistics at both scopes.
func TestZoneAggregateMetricsCompute(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-aggregate.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	const mapName = "de_mirage"
	if _, err := st.UpsertExtractedZoneSet(mapName, zoneFixture("Bomb Site A")); err != nil {
		t.Fatalf("zone set: %v", err)
	}

	// Match 1 — the ratio-of-sums case, in ONE zone (key 0):
	//   kills:   human A ×4 (attacker rows), bot ×3 (attacker rows)
	//   deaths:  human A ×1, human B ×9 (victim rows)
	// Per-player columns: A kills 4, deaths 1 (K/D 4.0); B deaths 9 (K/D 0.0);
	// the bot has no column at all. The totals must be 4 and 10, and the
	// aggregate K/D 4/10 = 0.4 — the mean of the per-player ratios would be 2.0.
	var events1 []models.Event
	var links1 []models.EventZone
	seq := 0
	add := func(ev models.Event, roles ...string) {
		events1 = append(events1, ev)
		for _, r := range roles {
			links1 = append(links1, aggLink(seq, r))
		}
		seq++
	}
	for i := 0; i < 4; i++ {
		add(aggKill(200+i, aggHumanA, aggHumanB), models.EventZoneRoleAttacker)
	}
	add(aggKill(300, aggHumanB, aggHumanA), models.EventZoneRoleVictim)
	for i := 0; i < 9; i++ {
		add(aggKill(400+i, aggHumanA, aggHumanB), models.EventZoneRoleVictim)
	}
	for i := 0; i < 3; i++ {
		add(aggKill(500+i, aggBot, aggHumanA), models.EventZoneRoleAttacker)
	}
	m1 := saveAggregateMatch(t, st, "/d/agg-one.dem", "sha-agg-one", 2, mapName, events1, links1)

	// Match 2 — the map pool's second match: 2 kills by A, 1 death of B.
	var events2 []models.Event
	var links2 []models.EventZone
	for i := 0; i < 2; i++ {
		events2 = append(events2, aggKill(600+i, aggHumanA, aggHumanB))
		links2 = append(links2, aggLink(i, models.EventZoneRoleAttacker))
	}
	events2 = append(events2, aggKill(700, aggHumanA, aggHumanB))
	links2 = append(links2, aggLink(2, models.EventZoneRoleVictim))
	m2 := saveAggregateMatch(t, st, "/d/agg-two.dem", "sha-agg-two", 3, mapName, events2, links2)

	metrics.InstallReadGate(st)

	ids := func(names ...string) []int64 {
		out := make([]int64, 0, len(names))
		for _, n := range names {
			out = append(out, zoneMetricID(t, st, n))
		}
		return out
	}

	// (1) The match scope: the total equals the sum of the human columns,
	// and the bot's three linked attacker events are in neither. The
	// per-player rows are read per metric so each subject is unambiguous.
	per := func(metric string, subject string) float64 {
		r, err := st.GetMetricValuesForMatch(m1, ids(metric))
		if err != nil {
			t.Fatalf("GetMetricValuesForMatch(%s): %v", metric, err)
		}
		return aggValue(t, r, subject)
	}
	killsA := per("match_zone_kills", aggHumanA)
	deathsA := per("match_zone_deaths", aggHumanA)
	deathsB := per("match_zone_deaths", aggHumanB)
	kdA := per("match_zone_kd", aggHumanA)
	kdB := per("match_zone_kd", aggHumanB)
	presenceA := per("match_zone_presence", aggHumanA)
	presenceB := per("match_zone_presence", aggHumanB)

	if killsA != 4 {
		t.Errorf("human A's zone kills = %v, want 4", killsA)
	}
	if deathsA != 1 || deathsB != 9 {
		t.Errorf("zone deaths A/B = %v/%v, want 1/9", deathsA, deathsB)
	}
	aggNear(t, "human A's zone K/D", kdA, 4.0)
	aggNear(t, "human B's zone K/D", kdB, 0.0)

	all := func(metric string) float64 {
		r, err := st.GetMetricValuesForMatch(m1, ids(metric))
		if err != nil {
			t.Fatalf("GetMetricValuesForMatch(%s): %v", metric, err)
		}
		return aggValue(t, r, "")
	}
	// The sum of the columns the table showed: 4 kills, 10 deaths, and the
	// presence footprint (5 rows for A, 9 for B) — never the bot's events.
	if got := all("match_zone_all_kills"); got != killsA {
		t.Errorf("all-players zone kills = %v, want the human sum %v (a bot's linked events must not count)", got, killsA)
	}
	if got := all("match_zone_all_kills"); got == 7 {
		t.Errorf("all-players zone kills = 7 — the bot's three attacker rows leaked in")
	}
	if got := all("match_zone_all_deaths"); got != deathsA+deathsB {
		t.Errorf("all-players zone deaths = %v, want the human sum %v", got, deathsA+deathsB)
	}
	if got := all("match_zone_all_presence"); got != presenceA+presenceB {
		t.Errorf("all-players zone presence = %v, want the human sum %v", got, presenceA+presenceB)
	}
	// THE ratio-of-sums pin: 4 kills ÷ max(10 deaths, 1) = 0.4. The mean of
	// the per-player ratios (4.0 and 0.0) would be 2.0; a sum of ratios 4.0.
	aggNear(t, "all-players zone K/D", all("match_zone_all_kd"), 0.4)

	// (2) The map scope: the pool across the map's two matches, composed as
	// a ratio of the POOLED sums — 6 kills ÷ 11 deaths = 6/11, not the mean
	// of the two matches' K/Ds (0.4 and 2.0) and not the mean of the
	// players' map K/Ds.
	mapRows := func(metric string) []models.MetricValue {
		r, err := st.GetMetricValuesForMap(mapName, ids(metric))
		if err != nil {
			t.Fatalf("GetMetricValuesForMap(%s): %v", metric, err)
		}
		return r
	}
	if got := aggValue(t, mapRows("map_zone_all_kills"), ""); got != 6 {
		t.Errorf("map all-players zone kills = %v, want 6 (4 + 2 across the map's matches)", got)
	}
	if got := aggValue(t, mapRows("map_zone_all_deaths"), ""); got != 11 {
		t.Errorf("map all-players zone deaths = %v, want 11 (10 + 1 across the map's matches)", got)
	}
	aggNear(t, "map all-players zone K/D", aggValue(t, mapRows("map_zone_all_kd"), ""), 6.0/11.0)

	// The map columns it must equal: the per-player map rows summed over
	// the humans (A: 4 + 2 kills; A 1 + B 10 deaths).
	mapKillsA := aggValue(t, mapRows("map_zone_kills"), aggHumanA)
	if mapKillsA != 6 {
		t.Errorf("human A's map zone kills = %v, want 6", mapKillsA)
	}
	mapDeathsA := aggValue(t, mapRows("map_zone_deaths"), aggHumanA)
	mapDeathsB := aggValue(t, mapRows("map_zone_deaths"), aggHumanB)
	if mapDeathsA+mapDeathsB != 11 {
		t.Errorf("human map zone deaths sum = %v, want 11", mapDeathsA+mapDeathsB)
	}

	// The map pool reads its upstream match units fresh through the same
	// reference the per-player map pools use (no linkage read of its own).
	up, err := st.GetMetricByName("match_zone_all_kills")
	if err != nil {
		t.Fatalf("GetMetricByName(match_zone_all_kills): %v", err)
	}
	fresh, err := st.UnitFresh(up.ID, up.Version, up.Touched, store.RawScope{MatchID: m2})
	if err != nil {
		t.Fatalf("UnitFresh(match_zone_all_kills): %v", err)
	}
	if !fresh {
		t.Error("the map pool's read left its upstream match unit behind — it pooled without forcing freshness")
	}
}
