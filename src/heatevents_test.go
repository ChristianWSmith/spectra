package main

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/store/storetest"
)

// heatEventsFixture seeds two career matches with kills, deaths-by-kill,
// damage and grenade rows at varied positions and heights. Player 100 is ct,
// 200 is t in both matches.
func heatEventsFixture(t *testing.T) (*store.Store, []int64) {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/heatevents.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a := seedCareerMatch(t, st, "ev-1", []models.Event{
		{Tick: 10, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200", Weapon: "AK-47", Headshot: true,
			PosX: pf(0), PosY: pf(0), PosZ: pf(10), AttackerPosX: pf(100), AttackerPosY: pf(100), AttackerPosZ: pf(10)},
		{Tick: 30, Round: 1, Kind: models.EventKill, Attacker: "200", Victim: "100", Weapon: "AK-47",
			PosX: pf(50), PosY: pf(50), PosZ: pf(200), AttackerPosX: pf(200), AttackerPosY: pf(200), AttackerPosZ: pf(300)},
		{Tick: 40, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200", Weapon: "AK-47", Dmg: 30,
			PosX: pf(90), PosY: pf(90), PosZ: pf(10)},
		{Tick: 12, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Smoke Grenade",
			PosX: pf(60), PosY: pf(60), PosZ: pf(20), DetailJSON: `{"thrower":"100"}`},
		{Tick: 25, Round: 1, Kind: models.EventGrenade, Attacker: "100", Weapon: "Smoke Grenade",
			PosX: pf(70), PosY: pf(70), PosZ: pf(5)},
	})
	b := seedCareerMatch(t, st, "ev-2", []models.Event{
		{Tick: 10, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200", Weapon: "AWP",
			PosX: pf(500), PosY: pf(500), PosZ: pf(0), AttackerPosX: pf(120), AttackerPosY: pf(80), AttackerPosZ: pf(10)},
		{Tick: 50, Round: 2, Kind: models.EventKill, Attacker: "200", Victim: "100", Weapon: "AK-47",
			PosX: pf(40), PosY: pf(40), PosZ: pf(0), AttackerPosX: pf(30), AttackerPosY: pf(30), AttackerPosZ: pf(0)},
		{Tick: 20, Round: 2, Kind: models.EventGrenade, Attacker: "100", Weapon: "Smoke Grenade",
			PosX: pf(80), PosY: pf(80), PosZ: pf(400)},
	})
	// The grenade rows read only current derivations, so the fixture's matches are analysed.
	storetest.StampAnalyzedMatches(t, st, []int64{a, b})
	return st, []int64{b, a}
}

// bruteEventIDs is the independent check: walk the same rows, admit them
// with the raster's eventSample, and keep the ids whose point is in the box.
func bruteEventIDs(t *testing.T, st *store.Store, ids []int64, kind string, f HeatmapFilter, box HeatmapBBox) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	sides := map[int64]map[int]map[string]string{}
	sideAt := func(mid int64, steam string, round int) string {
		if _, ok := sides[mid]; !ok {
			s, err := st.GetRoundPlayerSides(mid)
			if err != nil {
				t.Fatalf("sides: %v", err)
			}
			sides[mid] = s
		}
		return sides[mid][round][steam]
	}
	eventKind, _ := eventHeatmapKind(kind)
	if kind == "kd" {
		eventKind, _ = eventHeatmapKind("kills")
	}
	err := st.ForEachEventsForMatches(models.EventFilter{Kind: eventKind, SteamID: f.SteamID}, ids, func(batch []store.MatchEventRow) error {
		for _, mr := range batch {
			kinds := []string{kind}
			if kind == "kd" {
				kinds = []string{"kills", "deaths"}
			}
			for _, k := range kinds {
				if x, y, ok := eventSample(mr, k, f, sideAt); ok && box.contains(x, y) {
					out[fmt.Sprintf("%s:%d", k, mr.Row.ID)] = true
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	return out
}

// TestHeatEventsParityWithRaster: for every kind, the rows a list read keeps
// are exactly the events whose raster point (eventSample) is inside the box,
// under the same z band and side filter the raster uses; and Total over an
// unbounded box equals the raster's sample count.
func TestHeatEventsParityWithRaster(t *testing.T) {
	st, ids := heatEventsFixture(t)
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	box := HeatmapBBox{MinX: 0, MinY: 0, MaxX: 150, MaxY: 150}
	filters := map[string]HeatmapFilter{
		"open": {RoundFrom: -1, RoundTo: -1},
		"band": {RoundFrom: -1, RoundTo: -1, ZMin: pf(0), ZMax: pf(100)},
		"team": {RoundFrom: -1, RoundTo: -1, Team: "ct"},
	}
	for name, f := range filters {
		for _, kind := range []string{"kills", "deaths", "damage", "smoke_thrown", "smoke_det", "kd"} {
			want := bruteEventIDs(t, st, ids, kind, f, box)
			got, err := heatEventList(st, heatTestScope, ids, kind, f, box, 100000, 0)
			if err != nil {
				t.Fatalf("%s/%s: %v", name, kind, err)
			}
			if got.Total != len(want) {
				t.Errorf("%s/%s: Total=%d, brute=%d", name, kind, got.Total, len(want))
			}
			if len(got.Rows) != len(want) {
				t.Errorf("%s/%s: rows=%d, brute=%d", name, kind, len(got.Rows), len(want))
			}
			all, err := heatEventList(st, heatTestScope, ids, kind, f, huge, 100000, 0)
			if err != nil {
				t.Fatalf("%s/%s huge: %v", name, kind, err)
			}
			grid, err := matchSetHeatmap(st, ids, kind, f)
			if err != nil {
				t.Fatalf("%s/%s raster: %v", name, kind, err)
			}
			if kind != "kd" && all.Total != grid.Samples {
				t.Errorf("%s/%s: unbounded Total=%d, raster samples=%d", name, kind, all.Total, grid.Samples)
			}
		}
	}
}

// TestHeatEventsAbsentRoundKeysAreOpen: a filter whose round keys are absent
// from the wire decodes to RoundFrom=0 and RoundTo=0, and must read as open
// exactly like the -1 sentinels (rounds start at 1, so 0 is never a bound).
// A real RoundTo still gates: RoundTo 1 drops the fixture's round-2 kill.
func TestHeatEventsAbsentRoundKeysAreOpen(t *testing.T) {
	st, ids := heatEventsFixture(t)
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	open := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	absent := HeatmapFilter{RoundFrom: 0, RoundTo: 0}
	for _, kind := range []string{"kills", "deaths", "damage", "smoke_thrown", "smoke_det", "kd"} {
		want, err := heatEventList(st, heatTestScope, ids, kind, open, huge, 100000, 0)
		if err != nil {
			t.Fatalf("%s open: %v", kind, err)
		}
		got, err := heatEventList(st, heatTestScope, ids, kind, absent, huge, 100000, 0)
		if err != nil {
			t.Fatalf("%s absent: %v", kind, err)
		}
		if got.Total != want.Total || len(got.Rows) != len(want.Rows) {
			t.Errorf("%s: absent round keys total=%d rows=%d, open total=%d rows=%d",
				kind, got.Total, len(got.Rows), want.Total, len(want.Rows))
		}
		wantGrid, err := matchSetHeatmap(st, ids, kind, open)
		if err != nil {
			t.Fatalf("%s open raster: %v", kind, err)
		}
		gotGrid, err := matchSetHeatmap(st, ids, kind, absent)
		if err != nil {
			t.Fatalf("%s absent raster: %v", kind, err)
		}
		if gotGrid.Samples != wantGrid.Samples {
			t.Errorf("%s: absent round keys raster samples=%d, open=%d", kind, gotGrid.Samples, wantGrid.Samples)
		}
	}
	bounded, err := heatEventList(st, heatTestScope, ids, "kills", HeatmapFilter{RoundFrom: 0, RoundTo: 1}, huge, 100000, 0)
	if err != nil {
		t.Fatalf("bounded: %v", err)
	}
	if bounded.Total != 3 {
		t.Errorf("kills with RoundTo 1: total=%d, want 3 (round-2 kill excluded)", bounded.Total)
	}
}

// TestHeatEventsKDRowsCarryTheirKind: kd lists kills and deaths, each row
// labelled with the kind it was admitted under.
func TestHeatEventsKDRowsCarryTheirKind(t *testing.T) {
	st, ids := heatEventsFixture(t)
	got, err := heatEventList(st, heatTestScope, ids, "kd", HeatmapFilter{RoundFrom: -1, RoundTo: -1},
		HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}, 100, 0)
	if err != nil {
		t.Fatalf("kd: %v", err)
	}
	seen := map[string]int{}
	for _, r := range got.Rows {
		seen[r.Kind]++
	}
	if seen["kills"] != 4 || seen["deaths"] != 4 || len(seen) != 2 {
		t.Fatalf("kd kinds = %v, want 4 kills and 4 deaths", seen)
	}
}

// TestHeatEventsLimitAndTotal: a limit trims the rows, keeps Total at the
// in-box count, reports Truncated, and keeps the first rows in order.
func TestHeatEventsLimitAndTotal(t *testing.T) {
	st, ids := heatEventsFixture(t)
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	full, err := heatEventList(st, heatTestScope, ids, "kills", f, huge, 100, 0)
	if err != nil {
		t.Fatalf("full: %v", err)
	}
	if full.Truncated || full.Total != 4 || len(full.Rows) != 4 {
		t.Fatalf("full = total %d rows %d truncated %v, want 4/4/false", full.Total, len(full.Rows), full.Truncated)
	}
	cut, err := heatEventList(st, heatTestScope, ids, "kills", f, huge, 2, 0)
	if err != nil {
		t.Fatalf("cut: %v", err)
	}
	if !cut.Truncated || cut.Total != 4 || len(cut.Rows) != 2 || cut.Limit != 2 {
		t.Fatalf("cut = total %d rows %d truncated %v limit %d", cut.Total, len(cut.Rows), cut.Truncated, cut.Limit)
	}
	for i := range cut.Rows {
		if cut.Rows[i].EventID != full.Rows[i].EventID {
			t.Fatalf("row %d: limited list is not the head of the full list", i)
		}
	}
}

// TestHeatEventsOffsetPages: an offset pages the same ordered selection — the
// head rows are skipped (never dropped from Total), the pages join up to the
// full list, Truncated says whether rows follow the page, and a page past the
// end is empty with Total intact. A match with no team clan name carries the
// roster rows its `team_<player>` score line synthesizes from.
func TestHeatEventsOffsetPages(t *testing.T) {
	st, ids := heatEventsFixture(t)
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	full, err := heatEventList(st, heatTestScope, ids, "kills", f, huge, 100, 0)
	if err != nil {
		t.Fatalf("full: %v", err)
	}
	if full.Total != 4 || full.Offset != 0 {
		t.Fatalf("full = total %d offset %d, want 4/0", full.Total, full.Offset)
	}
	first, err := heatEventList(st, heatTestScope, ids, "kills", f, huge, 2, 0)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := heatEventList(st, heatTestScope, ids, "kills", f, huge, 2, 2)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if !first.Truncated || second.Truncated {
		t.Fatalf("truncated = first %v second %v, want true/false", first.Truncated, second.Truncated)
	}
	if second.Total != 4 || second.Offset != 2 {
		t.Fatalf("second = total %d offset %d, want 4/2", second.Total, second.Offset)
	}
	if len(first.Rows)+len(second.Rows) != len(full.Rows) {
		t.Fatalf("pages hold %d rows, full holds %d", len(first.Rows)+len(second.Rows), len(full.Rows))
	}
	for i, r := range first.Rows {
		if r.EventID != full.Rows[i].EventID {
			t.Fatalf("page row %d is not the full list's row", i)
		}
	}
	for i, r := range second.Rows {
		if r.EventID != full.Rows[len(first.Rows)+i].EventID {
			t.Fatalf("page two row %d does not continue page one", i)
		}
	}
	after, err := heatEventList(st, heatTestScope, ids, "kills", f, huge, 2, 4)
	if err != nil {
		t.Fatalf("after: %v", err)
	}
	if len(after.Rows) != 0 || after.Truncated || after.Total != 4 {
		t.Fatalf("past the end = %d rows truncated %v total %d, want 0/false/4", len(after.Rows), after.Truncated, after.Total)
	}
	// The score line's synthesis input: a match whose teams rows recorded no
	// clan name arrives with its roster rows, once for the page.
	head := full.Rows[0]
	if head.CTName == "" || head.TName == "" {
		if len(full.Rosters[head.MatchID]) == 0 {
			t.Fatalf("match %d has no team names and no roster rows to synthesize from", head.MatchID)
		}
	}
}

// TestHeatEventsOrder: rows sort by the app match order, then round, tick.
// The first match of ids is the older one (the match order is by
// extracted_at, then id), so the rows of the lower match id come first.
func TestHeatEventsOrder(t *testing.T) {
	st, ids := heatEventsFixture(t)
	got, err := heatEventList(st, heatTestScope, ids, "kills", HeatmapFilter{RoundFrom: -1, RoundTo: -1},
		HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}, 100, 0)
	if err != nil {
		t.Fatalf("order: %v", err)
	}
	order, err := st.MatchesInListOrder(ids)
	if err != nil {
		t.Fatalf("order read: %v", err)
	}
	rank := map[int64]int{}
	for i, m := range order {
		rank[m.ID] = i
	}
	for i := 1; i < len(got.Rows); i++ {
		p, c := got.Rows[i-1], got.Rows[i]
		if rank[p.MatchID] > rank[c.MatchID] ||
			(rank[p.MatchID] == rank[c.MatchID] && (p.Round > c.Round || (p.Round == c.Round && p.Tick > c.Tick))) {
			t.Fatalf("row %d out of order: %+v before %+v", i, p, c)
		}
	}
	// The list's third leading cell: each row carries its match's import date
	// (matches.extracted_at through MatchesInListOrder — the column the order
	// read already returns, never a re-read per row).
	byID := map[int64]store.MatchListOrder{}
	for _, m := range order {
		byID[m.ID] = m
	}
	for _, r := range got.Rows {
		want := byID[r.MatchID]
		if want.ExtractedAt.IsZero() || !r.ExtractedAt.Equal(want.ExtractedAt) {
			t.Fatalf("row %d extractedAt = %v, want the match's %v", r.EventID, r.ExtractedAt, want.ExtractedAt)
		}
	}
}

// TestHeatEventsRefusesPresence: presence is a sample raster with no events.
func TestHeatEventsRefusesPresence(t *testing.T) {
	st, ids := heatEventsFixture(t)
	if _, err := heatEventList(st, heatTestScope, ids, "presence", HeatmapFilter{RoundFrom: -1, RoundTo: -1},
		HeatmapBBox{}, 0, 0); err == nil {
		t.Fatal("presence must be refused")
	}
}

// TestHeatEventsGrenadePayload: a grenade row carries its stored detail JSON
// (the throw contract) and the thrower as attacker with the round side.
func TestHeatEventsGrenadePayload(t *testing.T) {
	st, ids := heatEventsFixture(t)
	got, err := heatEventList(st, heatTestScope, ids, "smoke_thrown", HeatmapFilter{RoundFrom: -1, RoundTo: -1},
		HeatmapBBox{MinX: 0, MinY: 0, MaxX: 150, MaxY: 150}, 10, 0)
	if err != nil {
		t.Fatalf("smoke_thrown: %v", err)
	}
	if len(got.Rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(got.Rows))
	}
	r := got.Rows[0]
	if r.DetailJSON != `{"thrower":"100"}` || r.Attacker == nil || r.Attacker.SteamID != "100" || r.Attacker.Side != "ct" {
		t.Fatalf("grenade row = %+v", r)
	}
}

// TestMapHeatmapEventsMatchesMapRaster: the map list read pools the map's ready
// matches like the map raster, and its unbounded Total equals the raster's
// sample count for the same kind and side.
func TestMapHeatmapEventsMatchesMapRaster(t *testing.T) {
	st, _ := seedMapHeatmapLibrary(t)
	ms := &MapService{st: st}
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	for _, kind := range []string{"kills", "deaths"} {
		grid, err := ms.GetMapHeatmap("de_test", "all", kind, HeatmapFilter{RoundFrom: -1, RoundTo: -1})
		if err != nil {
			t.Fatalf("%s raster: %v", kind, err)
		}
		list, err := ms.GetMapHeatmapEvents("de_test", "all", kind, HeatmapFilter{RoundFrom: -1, RoundTo: -1}, huge, 1000, 0)
		if err != nil {
			t.Fatalf("%s list: %v", kind, err)
		}
		if list.Total != grid.Samples || len(list.Rows) != grid.Samples {
			t.Fatalf("%s: list total=%d rows=%d, raster samples=%d", kind, list.Total, len(list.Rows), grid.Samples)
		}
		for _, r := range list.Rows {
			if r.Map != "de_test" || r.Kind != kind {
				t.Fatalf("%s: row %+v", kind, r)
			}
		}
	}
	if _, err := ms.GetMapHeatmapEvents("not-a-map", "all", "kills", HeatmapFilter{}, HeatmapBBox{}, 0, 0); err == nil {
		t.Fatal("a non-map name must be refused")
	}
}

// TestMatchHeatmapEventsOneMatch: the match list read covers one match only.
// Its kill rows are the pooled kill rows of the fixture split by match, and an
// unanalysed (not ready) match gives an empty list, not an error.
func TestMatchHeatmapEventsOneMatch(t *testing.T) {
	st, ids := heatEventsFixture(t)
	ms := &MatchService{st: st}
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	all := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	pooled, err := heatEventList(st, heatTestScope, ids, "kills", all, huge, 1000, 0)
	if err != nil {
		t.Fatalf("pooled list: %v", err)
	}
	sum := 0
	for _, id := range ids {
		list, err := ms.GetMatchHeatmapEvents(id, "kills", all, huge, 1000, 0)
		if err != nil {
			t.Fatalf("match %d list: %v", id, err)
		}
		if list.Total == 0 {
			t.Fatalf("match %d: expected kill rows", id)
		}
		for _, r := range list.Rows {
			if r.Kind != "kills" || r.MatchID != id {
				t.Fatalf("match %d: row %+v", id, r)
			}
		}
		sum += list.Total
	}
	if sum != pooled.Total {
		t.Fatalf("per-match totals sum to %d, pooled kills are %d", sum, pooled.Total)
	}

	unanalysed, err := st.CreateMatchRow("/d-unanalysed.dem", "unanalysed", 1)
	if err != nil {
		t.Fatalf("CreateMatchRow: %v", err)
	}
	empty, err := ms.GetMatchHeatmapEvents(unanalysed, "kills", all, huge, 1000, 0)
	if err != nil {
		t.Fatalf("unanalysed match must not error: %v", err)
	}
	if empty.Total != 0 || len(empty.Rows) != 0 {
		t.Fatalf("unanalysed match: want an empty list, got total=%d rows=%d", empty.Total, len(empty.Rows))
	}
}

// TestHeatEventsGrenadePairing: a grenade row carries the throw log's fields of
// its paired grenade. A throw row carries its detonation's point and z and the
// blast stats (flash ms, affected); a detonation row carries the paired throw's
// position and its contract (detail JSON with pos and ang), and the same stats.
func TestHeatEventsGrenadePairing(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/heatpair.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	// Two flashes by one player, two ticks apart: the detonation at 150 is the first flash (entity 7),
	// so its throw is the one at 100, not the later one at 102 the tick heuristic would pick.
	id := seedCareerMatch(t, st, "ev-pair", []models.Event{
		{Tick: 100, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Flashbang",
			PosX: pf(60), PosY: pf(60), PosZ: pf(20), DetailJSON: `{"thrower":"100","pos":[60,60,20],"ang":[0,90],"entity":7}`},
		{Tick: 102, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Flashbang",
			PosX: pf(80), PosY: pf(80), PosZ: pf(30), DetailJSON: `{"thrower":"100","pos":[80,80,30],"ang":[0,0],"entity":8}`},
		{Tick: 150, Round: 1, Kind: models.EventGrenade, Attacker: "100", Weapon: "Flashbang",
			PosX: pf(70), PosY: pf(70), PosZ: pf(5), DetailJSON: `{"entity":7}`},
	})
	if err := st.WriteDerivation(id, "Utility", "seed", []models.UtilityEvent{{
		MatchID: id, Seq: 0, Tick: 150, ThrowTick: 102, Round: 1, Thrower: "100", ThrowerName: "alpha",
		Kind: "flash", ThrowX: pf(80), ThrowY: pf(80), DetX: pf(70), DetY: pf(70),
		FlashMs: 600, Affected: `["200"]`,
	}}, store.Stamped(store.ReplaceUtilityTx)); err != nil {
		t.Fatalf("seed utility: %v", err)
	}
	// The throw at seq 0 links the detonation at seq 2: the stored link the read takes.
	if err := st.WriteDerivation(id, "GrenadeLinks", "seed", []models.GrenadeLink{{ThrowSeq: 0, DetSeq: 2}}, store.Stamped(store.ReplaceGrenadeLinksTx)); err != nil {
		t.Fatalf("store links: %v", err)
	}
	storetest.StampAnalyzed(t, st, id)
	all := HeatmapBBox{MinX: -1000, MinY: -1000, MaxX: 1000, MaxY: 1000}
	filter := HeatmapFilter{RoundFrom: -1, RoundTo: -1}

	// The box holds the first throw only (60,60); the second throw (80,80) is outside it.
	first := HeatmapBBox{MinX: 55, MinY: 55, MaxX: 65, MaxY: 65}
	thrown, err := heatEventList(st, heatTestScope, []int64{id}, "flash_thrown", filter, first, 10, 0)
	if err != nil || len(thrown.Rows) != 1 {
		t.Fatalf("flash_thrown: rows=%d err=%v", len(thrown.Rows), err)
	}
	tr := thrown.Rows[0]
	if tr.DetPos == nil || tr.DetPos.X != 70 || tr.DetPos.Y != 70 || tr.DetPos.Z == nil || *tr.DetPos.Z != 5 {
		t.Fatalf("thrown row detonation = %+v, want (70,70,5)", tr.DetPos)
	}
	if tr.FlashMs != 600 || tr.Affected != `["200"]` {
		t.Fatalf("thrown row blast stats = flash %d affected %q", tr.FlashMs, tr.Affected)
	}

	det, err := heatEventList(st, heatTestScope, []int64{id}, "flash_det", filter, all, 10, 0)
	if err != nil || len(det.Rows) != 1 {
		t.Fatalf("flash_det: rows=%d err=%v", len(det.Rows), err)
	}
	dr := det.Rows[0]
	if dr.ThrowPos == nil || dr.ThrowPos.X != 60 || dr.ThrowPos.Y != 60 || dr.ThrowPos.Z == nil || *dr.ThrowPos.Z != 20 {
		t.Fatalf("det row throw = %+v, want (60,60,20)", dr.ThrowPos)
	}
	if dr.ThrowDetailJSON != `{"thrower":"100","pos":[60,60,20],"ang":[0,90],"entity":7}` {
		t.Fatalf("det row throw detail = %q", dr.ThrowDetailJSON)
	}
	if dr.ThrowTick != 100 {
		t.Fatalf("det row throw tick = %d, want 100 (the linked throw, not the tick heuristic's 102)", dr.ThrowTick)
	}
	if dr.FlashMs != 600 || dr.Affected != `["200"]` {
		t.Fatalf("det row blast stats = flash %d affected %q", dr.FlashMs, dr.Affected)
	}
}

// TestHeatEventsStoredGrenadeLinkWins: a match with stored grenade_links reads its link from the
// table, not from the computed rule (the analyze stage wrote the table; the events agree with it).
func TestHeatEventsStoredGrenadeLinkWins(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/heatstored.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id := seedCareerMatch(t, st, "ev-stored", []models.Event{
		{Tick: 100, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Smoke Grenade",
			PosX: pf(60), PosY: pf(60), PosZ: pf(20), DetailJSON: `{"entity":1}`},
		{Tick: 102, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Smoke Grenade",
			PosX: pf(80), PosY: pf(80), PosZ: pf(30), DetailJSON: `{"entity":2}`},
		{Tick: 150, Round: 1, Kind: models.EventGrenade, Attacker: "100", Weapon: "Smoke Grenade",
			PosX: pf(70), PosY: pf(70), PosZ: pf(5), DetailJSON: `{"entity":1}`},
	})
	// seq 1 is the second throw (102): the stored table says so, against the entity rule.
	if err := st.WriteDerivation(id, "GrenadeLinks", "seed", []models.GrenadeLink{{ThrowSeq: 1, DetSeq: 2}}, store.Stamped(store.ReplaceGrenadeLinksTx)); err != nil {
		t.Fatalf("store links: %v", err)
	}
	storetest.StampAnalyzed(t, st, id)
	all := HeatmapBBox{MinX: -1000, MinY: -1000, MaxX: 1000, MaxY: 1000}
	got, err := heatEventList(st, heatTestScope, []int64{id}, "smoke_det", HeatmapFilter{RoundFrom: -1, RoundTo: -1}, all, 10, 0)
	if err != nil || len(got.Rows) != 1 {
		t.Fatalf("smoke_det: rows=%d err=%v", len(got.Rows), err)
	}
	if got.Rows[0].ThrowTick != 102 {
		t.Fatalf("throw tick = %d, want 102 from the stored link", got.Rows[0].ThrowTick)
	}
}

// heatEventZoneSquares is one disjoint square per point a fixture row plots, so the label a row
// carries names the ROLE its zone was read under rather than merely a point's neighbourhood.
func heatEventZoneSquares() []models.Zone {
	sq := func(label string, c float64) models.Zone {
		return models.Zone{Name: label, Label: label, Polygon: [][2]float64{
			{c - 5, c - 5}, {c + 5, c - 5}, {c + 5, c + 5}, {c - 5, c + 5},
		}}
	}
	return []models.Zone{
		sq("kill-attacker", 100),
		sq("kill-victim", 50),
		sq("damage-victim", 150),
		sq("throw-origin", 250),
		sq("blast", 350),
	}
}

// TestHeatEventsCarryStoredZones: a row's zone is the stored linkage of the role it plots
// (heatZoneRole) — the attacker's position on a kill, the victim's on damage, and a grenade
// row's own point plus its paired grenade event's side. The read serves the stored linkage
// (reads never write one); analysis writes it in ComputeContextDeferCareer.
func TestHeatEventsCarryStoredZones(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/heatzones.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id := seedCareerMatch(t, st, "ev-zones", []models.Event{
		{Tick: 100, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200", Weapon: "AK-47",
			PosX: pf(50), PosY: pf(50), PosZ: pf(5), AttackerPosX: pf(100), AttackerPosY: pf(100), AttackerPosZ: pf(10)},
		{Tick: 200, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200", Weapon: "AK-47", Dmg: 30,
			PosX: pf(150), PosY: pf(150), PosZ: pf(5)},
		{Tick: 300, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Smoke Grenade",
			PosX: pf(250), PosY: pf(250), PosZ: pf(20), DetailJSON: `{"entity":7}`},
		{Tick: 330, Round: 1, Kind: models.EventGrenade, Attacker: "100", Weapon: "Smoke Grenade",
			PosX: pf(350), PosY: pf(350), PosZ: pf(5), DetailJSON: `{"entity":7}`},
	})
	// The throw at seq 2 links the detonation at seq 3: the stored link the zone roles read.
	if err := st.WriteDerivation(id, "GrenadeLinks", "seed", []models.GrenadeLink{{ThrowSeq: 2, DetSeq: 3}}, store.Stamped(store.ReplaceGrenadeLinksTx)); err != nil {
		t.Fatalf("store links: %v", err)
	}
	if _, err := storetest.UpsertExtractedZoneSet(t, st, "de_test", heatEventZoneSquares()); err != nil {
		t.Fatalf("zone set: %v", err)
	}
	// Analysis writes the linkages (reads never do): run the pass over the zone set.
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, analytics.Config{}, nil); err != nil {
		t.Fatalf("analysis pass: %v", err)
	}
	filter := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	list := func(kind string) []HeatmapEventRow {
		t.Helper()
		got, err := heatEventList(st, heatTestScope, []int64{id}, kind, filter, huge, 100, 0)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		return got.Rows
	}
	one := func(kind string) HeatmapEventRow {
		t.Helper()
		rows := list(kind)
		if len(rows) != 1 {
			t.Fatalf("%s rows = %d, want 1", kind, len(rows))
		}
		return rows[0]
	}
	// The kill plots the ATTACKER's position; the same event as a death plots the VICTIM's.
	if r := one("kills"); r.Zone != "kill-attacker" {
		t.Errorf("kills zone = %q, want the attacker's zone", r.Zone)
	}
	if r := one("deaths"); r.Zone != "kill-victim" {
		t.Errorf("deaths zone = %q, want the victim's zone", r.Zone)
	}
	// Damage has no attacker position of its own here: the linkage it reads is the victim's.
	if r := one("damage"); r.Zone != "damage-victim" {
		t.Errorf("damage zone = %q, want the victim's zone", r.Zone)
	}
	// The killer and victim zone columns: a kill-shaped row carries BOTH parties'
	// stored labels beside the plotted role's own (Zone and the plotted party's
	// label are the same stored row), and each party's stored point.
	if r := one("kills"); r.AttackerZone != "kill-attacker" || r.VictimZone != "kill-victim" {
		t.Errorf("kills zones = (killer %q, victim %q), want (kill-attacker, kill-victim)",
			r.AttackerZone, r.VictimZone)
	}
	if r := one("deaths"); r.AttackerZone != "kill-attacker" || r.VictimZone != "kill-victim" {
		t.Errorf("deaths zones = (killer %q, victim %q), want (kill-attacker, kill-victim)",
			r.AttackerZone, r.VictimZone)
	}
	// A damage row's attacker has no stored position: no killer zone and no killer
	// point — the dash, never the victim's borrowed as the killer's.
	if r := one("damage"); r.AttackerZone != "" || r.AttackerPos != nil {
		t.Errorf("damage killer side = (zone %q, pos %+v), want empty", r.AttackerZone, r.AttackerPos)
	}
	// A grenade row's table reads Zone / ThrowZone / DetZone; it carries no
	// killer and victim labels (a grenade event names no victim).
	if r := one("smoke_thrown"); r.AttackerZone != "" || r.VictimZone != "" {
		t.Errorf("throw row killer/victim zones = (%q, %q), want empty", r.AttackerZone, r.VictimZone)
	}
	// Both parties' points: the attacker's own (the point its zone resolved
	// against) and the event's victim/hit position.
	if r := one("kills"); pointText(r.AttackerPos) != "100,100,10" || pointText(r.VictimPos) != "50,50,5" {
		t.Errorf("kills points = (killer %s, victim %s), want (100,100,10 and 50,50,5)",
			pointText(r.AttackerPos), pointText(r.VictimPos))
	}
	// A throw row: its own origin, plus the linked detonation's blast.
	if r := one("smoke_thrown"); r.Zone != "throw-origin" || r.ThrowZone != "throw-origin" || r.DetZone != "blast" {
		t.Errorf("throw row zones = (own %q, throw %q, det %q), want (throw-origin, throw-origin, blast)",
			r.Zone, r.ThrowZone, r.DetZone)
	}
	// A detonation row: its own blast, plus the linked throw's origin.
	if r := one("smoke_det"); r.Zone != "blast" || r.DetZone != "blast" || r.ThrowZone != "throw-origin" {
		t.Errorf("det row zones = (own %q, throw %q, det %q), want (blast, throw-origin, blast)",
			r.Zone, r.ThrowZone, r.DetZone)
	}
}

// pointText spells a row's stored point for a test comparison ("x,y,z", or
// "none" for the honest unknown — the party has no stored position).
func pointText(p *HeatmapPoint) string {
	if p == nil {
		return "none"
	}
	if p.Z == nil {
		return fmt.Sprintf("%g,%g,?", p.X, p.Y)
	}
	return fmt.Sprintf("%g,%g,%g", p.X, p.Y, *p.Z)
}

// killerVictimZoneSquares is the zone set for the honest-absence shapes below:
// one disjoint square per event point, so a row's killer and victim labels
// name exactly the party whose position the linkage was resolved against.
func killerVictimZoneSquares() []models.Zone {
	sq := func(label string, c float64) models.Zone {
		return models.Zone{Name: label, Label: label, Polygon: [][2]float64{
			{c - 5, c - 5}, {c + 5, c - 5}, {c + 5, c + 5}, {c - 5, c + 5},
		}}
	}
	return []models.Zone{
		sq("death-spot", 50),
		sq("pawn-spot", 100),
		sq("hit-spot", 150),
	}
}

// TestHeatEventsKillShapedRowsCarryBothSides: the killer and victim columns of
// a kill-shaped row are honest about what the event recorded. A world kill
// (no attacker at all) has no killer: no killer zone, no killer point, no
// chip — the dash. A kill whose attacker position was never stored reads the
// linkage's fallback point (analytics.AttackerLinkPoint: the event's own point
// — the rule the linkage was written under), so the killer zone and the killer
// point name that same spot. A damage row's attacker has no stored position,
// so its killer side stays empty instead of borrowing the victim's. The victim
// carries its name and round side whatever the killer side does.
func TestHeatEventsKillShapedRowsCarryBothSides(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/heatboth.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id := seedCareerMatch(t, st, "ev-both", []models.Event{
		// A world kill: no attacker entity, no attacker position.
		{Tick: 100, Round: 1, Kind: models.EventKill, Victim: "200", Weapon: "World",
			PosX: pf(50), PosY: pf(50), PosZ: pf(5)},
		// A kill whose attacker position was never stored: both parties' linkages
		// resolve against the event's own point.
		{Tick: 200, Round: 1, Kind: models.EventKill, Attacker: "100", Victim: "200", Weapon: "AK-47",
			PosX: pf(100), PosY: pf(100), PosZ: pf(10)},
		// A damage row: the attacker has no stored position.
		{Tick: 300, Round: 1, Kind: models.EventDamage, Attacker: "100", Victim: "200", Weapon: "AK-47", Dmg: 30,
			PosX: pf(150), PosY: pf(150), PosZ: pf(5)},
	})
	if _, err := storetest.UpsertExtractedZoneSet(t, st, "de_test", killerVictimZoneSquares()); err != nil {
		t.Fatalf("zone set: %v", err)
	}
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, analytics.Config{}, nil); err != nil {
		t.Fatalf("analysis pass: %v", err)
	}
	filter := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	list := func(kind string) map[int64]HeatmapEventRow {
		t.Helper()
		got, err := heatEventList(st, heatTestScope, []int64{id}, kind, filter, huge, 100, 0)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		byTick := map[int64]HeatmapEventRow{}
		for _, r := range got.Rows {
			byTick[int64(r.Tick)] = r
		}
		return byTick
	}
	kills := list("kills")
	world, ok := kills[100]
	if !ok {
		t.Fatal("the world kill is missing from the kills list")
	}
	if world.Attacker != nil || world.AttackerZone != "" || world.AttackerPos != nil {
		t.Errorf("world kill killer side = (%+v, zone %q, pos %s), want empty",
			world.Attacker, world.AttackerZone, pointText(world.AttackerPos))
	}
	if world.Victim == nil || world.Victim.SteamID != "200" || world.Victim.Name != "b" || world.Victim.Side != "t" {
		t.Errorf("world kill victim = %+v, want the recorded player with its round side", world.Victim)
	}
	if world.VictimZone != "death-spot" || pointText(world.VictimPos) != "50,50,5" {
		t.Errorf("world kill victim side = (zone %q, pos %s), want (death-spot, 50,50,5)",
			world.VictimZone, pointText(world.VictimPos))
	}
	fallback, ok := kills[200]
	if !ok {
		t.Fatal("the no-attacker-position kill is missing from the kills list")
	}
	if fallback.Attacker == nil || fallback.Attacker.SteamID != "100" || fallback.Attacker.Side != "ct" {
		t.Fatalf("kill attacker = %+v, want the recorded player with its round side", fallback.Attacker)
	}
	if fallback.AttackerZone != "pawn-spot" || pointText(fallback.AttackerPos) != "100,100,10" {
		t.Errorf("kill killer side = (zone %q, pos %s), want the linkage's fallback (pawn-spot, 100,100,10)",
			fallback.AttackerZone, pointText(fallback.AttackerPos))
	}
	if fallback.VictimZone != "pawn-spot" || pointText(fallback.VictimPos) != "100,100,10" {
		t.Errorf("kill victim side = (zone %q, pos %s), want (pawn-spot, 100,100,10)",
			fallback.VictimZone, pointText(fallback.VictimPos))
	}
	damage, ok := list("damage")[300]
	if !ok {
		t.Fatal("the damage row is missing from the damage list")
	}
	if damage.AttackerZone != "" || damage.AttackerPos != nil {
		t.Errorf("damage killer side = (zone %q, pos %s), want empty (never the victim's point)",
			damage.AttackerZone, pointText(damage.AttackerPos))
	}
	if damage.VictimZone != "hit-spot" || pointText(damage.VictimPos) != "150,150,5" {
		t.Errorf("damage victim side = (zone %q, pos %s), want (hit-spot, 150,150,5)",
			damage.VictimZone, pointText(damage.VictimPos))
	}
}

// flashPairingFixture seeds the pairing fixture of TestHeatEventsGrenadePairing without its links:
// two flash throws and the detonation of the first (entity 7), with the utility row for the blast.
func flashPairingFixture(t *testing.T, sha string) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/heat-" + sha + ".db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	id := seedCareerMatch(t, st, sha, []models.Event{
		{Tick: 100, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Flashbang",
			PosX: pf(60), PosY: pf(60), PosZ: pf(20), DetailJSON: `{"thrower":"100","pos":[60,60,20],"ang":[0,90],"entity":7}`},
		{Tick: 102, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "Flashbang",
			PosX: pf(80), PosY: pf(80), PosZ: pf(30), DetailJSON: `{"thrower":"100","pos":[80,80,30],"ang":[0,0],"entity":8}`},
		{Tick: 150, Round: 1, Kind: models.EventGrenade, Attacker: "100", Weapon: "Flashbang",
			PosX: pf(70), PosY: pf(70), PosZ: pf(5), DetailJSON: `{"entity":7}`},
	})
	if err := st.WriteDerivation(id, "Utility", "seed", []models.UtilityEvent{{
		MatchID: id, Seq: 0, Tick: 150, ThrowTick: 102, Round: 1, Thrower: "100", ThrowerName: "alpha",
		Kind: "flash", ThrowX: pf(80), ThrowY: pf(80), DetX: pf(70), DetY: pf(70),
		FlashMs: 600, Affected: `["200"]`,
	}}, store.Stamped(store.ReplaceUtilityTx)); err != nil {
		t.Fatalf("seed utility: %v", err)
	}
	return st, id
}

// TestHeatEventsGrenadeLinksAreStoredOnly: the grenade list reads the stored grenade_links rows and
// never runs the link rule at read time. A current match with zero stored links has no pairs, even
// though its entities would link; a match whose derivations are not current is excluded whole,
// its grenade rows absent, and nothing is recomputed for it.
func TestHeatEventsGrenadeLinksAreStoredOnly(t *testing.T) {
	all := HeatmapBBox{MinX: -1000, MinY: -1000, MaxX: 1000, MaxY: 1000}
	filter := HeatmapFilter{RoundFrom: -1, RoundTo: -1}

	t.Run("current with zero stored links has no pairs", func(t *testing.T) {
		st, id := flashPairingFixture(t, "ev-zero-links")
		storetest.StampAnalyzed(t, st, id)
		det, err := heatEventList(st, heatTestScope, []int64{id}, "flash_det", filter, all, 10, 0)
		if err != nil || len(det.Rows) != 1 {
			t.Fatalf("flash_det: rows=%d err=%v", len(det.Rows), err)
		}
		if r := det.Rows[0]; r.ThrowPos != nil || r.ThrowTick != 0 || r.ThrowDetailJSON != "" {
			t.Fatalf("det row paired with no stored link: throwPos=%v throwTick=%d", r.ThrowPos, r.ThrowTick)
		}
		thrown, err := heatEventList(st, heatTestScope, []int64{id}, "flash_thrown", filter, all, 10, 0)
		if err != nil || len(thrown.Rows) != 2 {
			t.Fatalf("flash_thrown: rows=%d err=%v", len(thrown.Rows), err)
		}
		for _, r := range thrown.Rows {
			if r.DetPos != nil {
				t.Fatalf("thrown row detonation = %+v, want none without a stored link", r.DetPos)
			}
		}
	})

	t.Run("stale stamp is excluded whole", func(t *testing.T) {
		st, id := flashPairingFixture(t, "ev-stale")
		storetest.StampAnalyzed(t, st, id)
		// A stamp under an older fingerprint: the GrenadeLinks row is no longer current.
		if err := st.WriteDerivation(id, "GrenadeLinks", "stale", struct{}{}, store.Stamped[struct{}](nil)); err != nil {
			t.Fatalf("stale stamp: %v", err)
		}
		got, err := heatEventList(st, heatTestScope, []int64{id}, "flash_thrown", filter, all, 10, 0)
		if err != nil {
			t.Fatalf("flash_thrown: %v", err)
		}
		if len(got.Rows) != 0 || got.Total != 0 {
			t.Fatalf("flash_thrown: rows=%d total=%d, want a stale match excluded", len(got.Rows), got.Total)
		}
		// The raster excludes the same match: its grid equals the grid of no matches.
		raster, err := matchSetHeatmap(st, []int64{id}, "flash_thrown", filter)
		if err != nil {
			t.Fatalf("flash_thrown raster: %v", err)
		}
		empty, err := matchSetHeatmap(st, nil, "flash_thrown", filter)
		if err != nil {
			t.Fatalf("flash_thrown empty raster: %v", err)
		}
		if !reflect.DeepEqual(raster, empty) {
			t.Fatalf("flash_thrown raster plots a behind match: %+v, want the empty grid %+v", raster, empty)
		}
	})
}

// TestZoneCountEqualsZoneClick: a zone's count (the zone values read over event_zones) and its
// zone click (the heat list narrowed to the zone's key) are one rule, so the totals agree for
// every zone. The fixture carves a hole out of a larger zone, and puts two throws outside every
// carved region: they take the nearest centroid, and that zone's count and click both carry them.
func TestZoneCountEqualsZoneClick(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/zonecount.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	sq := func(label string, x0, y0, x1, y1 float64) models.Zone {
		return models.Zone{Name: label, Label: label, Polygon: [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}}
	}
	zoneSet := []models.Zone{
		sq("outer", 0, 0, 400, 400),
		sq("hole", 100, 100, 200, 200),
		sq("far", 500, 500, 600, 600),
	}
	throw := func(tick int, x, y float64) models.Event {
		return models.Event{Tick: tick, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "HE Grenade",
			PosX: pf(x), PosY: pf(y), PosZ: pf(20), DetailJSON: fmt.Sprintf(`{"entity":%d}`, tick)}
	}
	id := seedCareerMatch(t, st, "zone-count", []models.Event{
		throw(10, 50, 50),   // outer's carved region
		throw(20, 150, 150), // inside the hole: the hole's region
		throw(30, 450, 450), // outside every region: nearest centroid (far)
		throw(40, 800, 800), // outside every region: nearest centroid (far)
		throw(50, 300, 300), // outer's carved region
	})
	if _, err := storetest.UpsertExtractedZoneSet(t, st, "de_test", zoneSet); err != nil {
		t.Fatalf("zone set: %v", err)
	}
	storetest.StampAnalyzedMatches(t, st, []int64{id})
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, analytics.Config{}, nil); err != nil {
		t.Fatalf("analysis pass: %v", err)
	}
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	// The unfiltered read, and the same read narrowed to the thrower's roster and a floor band
	// (every throw sits at z 20, inside [10, 30)): the figure and the click agree under both.
	lo, hi := 10.0, 30.0
	filters := []HeatmapFilter{
		{RoundFrom: -1, RoundTo: -1},
		{RoundFrom: -1, RoundTo: -1, SteamIDs: []string{"100"}, ZMin: &lo, ZMax: &hi},
	}
	want := map[int]float64{0: 2, 1: 1, 2: 2}
	for _, filter := range filters {
		counts, err := zoneValuesForMatches(st, []int64{id}, "he_thrown", filter)
		if err != nil {
			t.Fatalf("zone values: %v", err)
		}
		for key := range zoneSet {
			count := 0.0
			for _, v := range counts {
				if v.Subject == "" && v.Dim == fmt.Sprintf("de_test|%d", key) && v.Value != nil {
					count = *v.Value
				}
			}
			if count != want[key] {
				t.Errorf("zone %d count = %v, want %v (filter %+v)", key, count, want[key], filter)
			}
			box := huge
			k := key
			box.Zone = &k
			got, err := heatEventList(st, heatTestScope, []int64{id}, "he_thrown", filter, box, 100, 0)
			if err != nil {
				t.Fatalf("zone %d click: %v", key, err)
			}
			if float64(got.Total) != count {
				t.Errorf("zone %d: count %v but click Total %d (filter %+v)", key, count, got.Total, filter)
			}
		}
	}
}

// TestHeatZoneBBoxAgreesWithStoredLinkage: a zone click's rows are the ones whose stored linkage
// names that zone. The fixture puts a throw in the gap between two carved squares, so it
// takes the nearest-centroid fallback; the click on that zone must return it, and every row a
// click returns must carry the stored label of the zone it was clicked on.
func TestHeatZoneBBoxAgreesWithStoredLinkage(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/zonebbox.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	sq := func(label string, x0, y0, x1, y1 float64) models.Zone {
		return models.Zone{Name: label, Label: label, Polygon: [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}}
	}
	zoneSet := []models.Zone{
		sq("inner", 0, 0, 100, 100),
		sq("outer", 300, 300, 500, 500),
	}
	throw := func(tick int, x, y float64) models.Event {
		return models.Event{Tick: tick, Round: 1, Kind: models.EventGrenadeThrow, Attacker: "100", Weapon: "HE Grenade",
			PosX: pf(x), PosY: pf(y), PosZ: pf(20), DetailJSON: fmt.Sprintf(`{"entity":%d}`, tick)}
	}
	id := seedCareerMatch(t, st, "zone-bbox", []models.Event{
		throw(10, 50, 50),   // inner's carved region
		throw(20, 200, 200), // the gap: nearest centroid is inner (50,50)
		throw(30, 450, 450), // outer's carved region
		throw(40, 900, 900), // beyond every region: nearest centroid is outer (400,400)
	})
	if _, err := storetest.UpsertExtractedZoneSet(t, st, "de_test", zoneSet); err != nil {
		t.Fatalf("zone set: %v", err)
	}
	storetest.StampAnalyzedMatches(t, st, []int64{id})
	if err := analytics.ComputeContextDeferCareer(context.Background(), st, id, analytics.Config{}, nil); err != nil {
		t.Fatalf("analysis pass: %v", err)
	}
	filter := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	want := map[int]int{0: 2, 1: 2}
	for key, z := range zoneSet {
		k := key
		box := huge
		box.Zone = &k
		got, err := heatEventList(st, heatTestScope, []int64{id}, "he_thrown", filter, box, 100, 0)
		if err != nil {
			t.Fatalf("zone %d click: %v", key, err)
		}
		if got.Total != want[key] || len(got.Rows) != want[key] {
			t.Errorf("zone %d (%s) click Total %d rows %d, want %d", key, z.Label, got.Total, len(got.Rows), want[key])
		}
		for _, r := range got.Rows {
			if r.Zone != z.Label {
				t.Errorf("zone %d (%s) click returned a row stored as %q", key, z.Label, r.Zone)
			}
		}
	}
}

// heatTestScope is the scope the fixture's lists read in: a career over every match the fixture
// seeds (the statements bind only the match, so the scope names the lists' caller, not a filter).
var heatTestScope = metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: "", Window: "all", Map: "all", Side: "all"}

// heatRowLine is one list row as the pinned expectations read it: the kind, the match, the event,
// round and tick, the parties with their sides and names, the damage and flags, and the three
// points (Pos, the victim's and the attacker's), with the zone cells.
func heatRowLine(r HeatmapEventRow) string {
	side := func(p *HeatmapEventPlayer) string {
		if p == nil {
			return "-"
		}
		return p.SteamID + "/" + p.Side + "/" + p.Name
	}
	line := fmt.Sprintf("%s m%d e%d r%d t%d %s %s %s h%v dmg%d pos=%s vpos=%s apos=%s z=%q/%q/%q",
		r.Kind, r.MatchID, r.EventID, r.Round, r.Tick, side(r.Attacker), side(r.Victim), r.Weapon,
		r.Headshot, r.Damage, pointText(&r.Pos), pointText(r.VictimPos), pointText(r.AttackerPos),
		r.Zone, r.AttackerZone, r.VictimZone)
	if r.FlashMs != 0 || r.Affected != "" || r.ThrowPos != nil || r.DetPos != nil || r.ThrowTick != 0 || r.DetailJSON != "" {
		line += fmt.Sprintf(" fl%d aff=%q tp=%s dp=%s tt%d tz=%q dz=%q throwJ=%q detJ=%q",
			r.FlashMs, r.Affected, pointText(r.ThrowPos), pointText(r.DetPos), r.ThrowTick, r.ThrowZone, r.DetZone,
			r.ThrowDetailJSON, r.DetailJSON)
	}
	return line
}

// heatListLines lists a page's rows in heatRowLine form.
func heatListLines(l HeatmapEventList) []string {
	out := make([]string, 0, len(l.Rows))
	for _, r := range l.Rows {
		out = append(out, heatRowLine(r))
	}
	return out
}

// TestHeatKillListPinned pins the kill-shaped built-in lists on the fixture: the rows, their order,
// the totals, and a page. The expected values are the rows the events walk produced before the
// walk stopped reading kill-shaped kinds (the statement rows are the one source now), so a change
// to the statements, the admission or the row fields moves these lines.
func TestHeatKillListPinned(t *testing.T) {
	st, ids := heatEventsFixture(t)
	huge := HeatmapBBox{MinX: -1e9, MinY: -1e9, MaxX: 1e9, MaxY: 1e9}
	open := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	ct := HeatmapFilter{RoundFrom: -1, RoundTo: -1, Team: "ct"}
	cases := []struct {
		kind string
		f    HeatmapFilter
		want []string
	}{
		{"kills", open, []string{
			"kills m1 e1 r1 t10 100/ct/a 200/t/b AK-47 htrue dmg0 pos=100,100,10 vpos=0,0,10 apos=100,100,10 z=\"\"/\"\"/\"\"",
			"kills m1 e2 r1 t30 200/t/b 100/ct/a AK-47 hfalse dmg0 pos=200,200,300 vpos=50,50,200 apos=200,200,300 z=\"\"/\"\"/\"\"",
			"kills m2 e6 r1 t10 100/ct/a 200/t/b AWP hfalse dmg0 pos=120,80,10 vpos=500,500,0 apos=120,80,10 z=\"\"/\"\"/\"\"",
			"kills m2 e7 r2 t50 200//b 100//a AK-47 hfalse dmg0 pos=30,30,0 vpos=40,40,0 apos=30,30,0 z=\"\"/\"\"/\"\"",
		}},
		{"kills", ct, []string{
			"kills m1 e1 r1 t10 100/ct/a 200/t/b AK-47 htrue dmg0 pos=100,100,10 vpos=0,0,10 apos=100,100,10 z=\"\"/\"\"/\"\"",
			"kills m2 e6 r1 t10 100/ct/a 200/t/b AWP hfalse dmg0 pos=120,80,10 vpos=500,500,0 apos=120,80,10 z=\"\"/\"\"/\"\"",
		}},
		{"deaths", open, []string{
			"deaths m1 e1 r1 t10 100/ct/a 200/t/b AK-47 htrue dmg0 pos=0,0,10 vpos=0,0,10 apos=100,100,10 z=\"\"/\"\"/\"\"",
			"deaths m1 e2 r1 t30 200/t/b 100/ct/a AK-47 hfalse dmg0 pos=50,50,200 vpos=50,50,200 apos=200,200,300 z=\"\"/\"\"/\"\"",
			"deaths m2 e6 r1 t10 100/ct/a 200/t/b AWP hfalse dmg0 pos=500,500,0 vpos=500,500,0 apos=120,80,10 z=\"\"/\"\"/\"\"",
			"deaths m2 e7 r2 t50 200//b 100//a AK-47 hfalse dmg0 pos=40,40,0 vpos=40,40,0 apos=30,30,0 z=\"\"/\"\"/\"\"",
		}},
		{"damage", open, []string{
			"damage m1 e3 r1 t40 100/ct/a 200/t/b AK-47 hfalse dmg30 pos=90,90,10 vpos=90,90,10 apos=none z=\"\"/\"\"/\"\"",
		}},
		{"damage", ct, []string{}},
		{"kd", ct, []string{
			"kills m1 e1 r1 t10 100/ct/a 200/t/b AK-47 htrue dmg0 pos=100,100,10 vpos=0,0,10 apos=100,100,10 z=\"\"/\"\"/\"\"",
			"deaths m1 e2 r1 t30 200/t/b 100/ct/a AK-47 hfalse dmg0 pos=50,50,200 vpos=50,50,200 apos=200,200,300 z=\"\"/\"\"/\"\"",
			"kills m2 e6 r1 t10 100/ct/a 200/t/b AWP hfalse dmg0 pos=120,80,10 vpos=500,500,0 apos=120,80,10 z=\"\"/\"\"/\"\"",
		}},
	}
	for _, c := range cases {
		got, err := heatEventList(st, heatTestScope, ids, c.kind, c.f, huge, 100000, 0)
		if err != nil {
			t.Fatalf("%s: %v", c.kind, err)
		}
		if got.Total != len(c.want) || !reflect.DeepEqual(heatListLines(got), c.want) {
			t.Errorf("%s team=%q:\n got total=%d %q\nwant total=%d %q", c.kind, c.f.Team, got.Total, heatListLines(got), len(c.want), c.want)
		}
	}
	// A page: the second and third rows of the open kd list, with the total unchanged.
	page, err := heatEventList(st, heatTestScope, ids, "kd", open, huge, 2, 1)
	if err != nil {
		t.Fatalf("kd page: %v", err)
	}
	if page.Total != 8 || !page.Truncated || !reflect.DeepEqual(heatListLines(page), []string{
		"deaths m1 e1 r1 t10 100/ct/a 200/t/b AK-47 htrue dmg0 pos=0,0,10 vpos=0,0,10 apos=100,100,10 z=\"\"/\"\"/\"\"",
		"kills m1 e2 r1 t30 200/t/b 100/ct/a AK-47 hfalse dmg0 pos=200,200,300 vpos=50,50,200 apos=200,200,300 z=\"\"/\"\"/\"\"",
	}) {
		t.Errorf("kd page: total=%d truncated=%v rows=%q", page.Total, page.Truncated, heatListLines(page))
	}
}
