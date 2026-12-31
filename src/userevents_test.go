package main

import (
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
)

// userKillsWithEvent is the kills positions statement naming its event: the tick and seq columns
// make a row replayable.
const userKillsWithEvent = `SELECT match_id, round, COALESCE(apos_x, pos_x) AS x, COALESCE(apos_y, pos_y) AS y,
	attacker AS subject_key, tick, seq FROM events WHERE match_id = :match_id AND kind = 'kill'`

// userVictimsAtOrigin is the victims of the same kills, all placed at the origin (the fixture's
// victim position), as a negative end.
const userVictimsAtOrigin = `SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key
	FROM events WHERE match_id = :match_id AND kind = 'kill'`

// The zones statements of the filter tests: a count of kills per attacker that reads the round range
// and the player filter itself.
const userKillsFiltered = `SELECT attacker AS subject_key, 'de_test|A' AS dim, COUNT(*) AS value
	FROM events WHERE kind = 'kill' AND attacker <> ''
	AND (:round_from IS NULL OR round >= :round_from) AND (:round_to IS NULL OR round <= :round_to)
	AND (:steam_id IS NULL OR attacker = :steam_id) GROUP BY attacker`

// userKillEvents is a zones events statement: one row per kill, in the zone 'de_test|A', carrying its
// tick and seq and the attacker's position.
const userKillEvents = `SELECT e.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
	'de_test|A' AS dim, e.tick AS tick, e.seq AS seq, e.pos_x AS x, e.pos_y AS y
	FROM events e WHERE e.kind = 'kill' AND e.attacker <> ''
	AND (:round_from IS NULL OR e.round >= :round_from)`

// TestUserHeatmapEventsRegion: a region drill lists the rows the raster plots in the box. A row
// that names its tick and seq carries them (the replay link); a statement without those columns
// lists its rows with no tick. A polar kind reads the end its source names.
func TestUserHeatmapEventsRegion(t *testing.T) {
	st := openUserScopeStore(t, "userevents-heat")
	us := &UserKindService{st: st}
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	career := metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: "100", Window: "all", Map: "de_test", Side: "all"}
	around := HeatmapBBox{MinX: 50, MinY: 50, MaxX: 150, MaxY: 150}

	got, err := us.GetUserHeatmapEvents(career, UserKindDef{Kind: UserKindHeatmap, Positive: userKillsWithEvent}, f, around, "", 0, 0)
	if err != nil {
		t.Fatalf("GetUserHeatmapEvents: %v", err)
	}
	if got.Total != 1 || len(got.Rows) != 1 {
		t.Fatalf("box around the first kill: total %d rows %d, want one", got.Total, len(got.Rows))
	}
	if r := got.Rows[0]; r.Subject != "100" || r.Tick == nil || r.Seq == nil || r.Map != "de_test" {
		t.Fatalf("row %+v: want subject 100 with its tick, seq and map", r)
	}

	plain := UserKindDef{Kind: UserKindHeatmap, Positive: userKillsPerMatch}
	got, err = us.GetUserHeatmapEvents(career, plain, f, around, "", 0, 0)
	if err != nil {
		t.Fatalf("GetUserHeatmapEvents (no event columns): %v", err)
	}
	if got.Total != 1 || got.Rows[0].Tick != nil || got.Rows[0].Seq != nil {
		t.Fatalf("a row with no event columns: %+v, want listed with no tick", got)
	}

	polar := UserKindDef{Kind: UserKindHeatmap, Polar: true, Positive: userKillsWithEvent, Negative: userVictimsAtOrigin,
		PositiveLabel: "Kills", NegativeLabel: "Deaths"}
	origin := HeatmapBBox{MinX: -10, MinY: -10, MaxX: 10, MaxY: 10}
	// Two kills' victims stand at the origin (the third is at -500, -500).
	for source, want := range map[string]struct {
		total   int
		segment string
	}{"positive": {0, ""}, "negative": {2, "negative"}, "both": {2, "negative"}} {
		got, err := us.GetUserHeatmapEvents(metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}, polar, f, origin, source, 0, 0)
		if err != nil {
			t.Fatalf("polar %s: %v", source, err)
		}
		if got.Total != want.total {
			t.Errorf("polar %s: total %d, want %d", source, got.Total, want.total)
		}
		for _, r := range got.Rows {
			if r.Source != want.segment {
				t.Errorf("polar %s: row source %q, want %q", source, r.Source, want.segment)
			}
		}
	}
	if _, err := us.GetUserHeatmapEvents(career, polar, f, origin, "", 0, 0); err == nil {
		t.Error("a polar list with no source ran")
	}
	if _, err := us.GetUserHeatmapEvents(career, plain, f, origin, "negative", 0, 0); err == nil {
		t.Error("a single-source list named the negative end")
	}
}

// TestUserHeatmapEventsPaging: rows come in the built-in order (match order, round, tick), pages
// are offset and limit, and Truncated reports the rows after a page.
func TestUserHeatmapEventsPaging(t *testing.T) {
	st := openUserScopeStore(t, "userevents-page")
	us := &UserKindService{st: st}
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	all := metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}
	def := UserKindDef{Kind: UserKindHeatmap, Positive: userKillsWithEvent}
	box := HeatmapBBox{MinX: -1000, MinY: -1000, MaxX: 1000, MaxY: 1000}

	first, err := us.GetUserHeatmapEvents(all, def, f, box, "", 2, 0)
	if err != nil {
		t.Fatalf("page one: %v", err)
	}
	if first.Total != 3 || len(first.Rows) != 2 || !first.Truncated {
		t.Fatalf("page one: total %d rows %d truncated %v, want 3, 2, true", first.Total, len(first.Rows), first.Truncated)
	}
	second, err := us.GetUserHeatmapEvents(all, def, f, box, "", 2, 2)
	if err != nil {
		t.Fatalf("page two: %v", err)
	}
	if len(second.Rows) != 1 || second.Truncated {
		t.Fatalf("page two: rows %d truncated %v, want 1 and false", len(second.Rows), second.Truncated)
	}
	if first.Rows[0].Tick == nil || *first.Rows[0].Tick > *first.Rows[1].Tick {
		t.Errorf("rows are not in tick order: %+v", first.Rows)
	}
}

// TestUserZoneFiltersAreHonoured: a zones statement reads the view's round range and player filter
// through its filter binds; the same statement under a filter that excludes its rows returns none.
func TestUserZoneFiltersAreHonoured(t *testing.T) {
	st := openUserScopeStore(t, "userevents-zonefilter")
	us := &UserKindService{st: st}
	match := metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}
	def := UserKindDef{Kind: UserKindZones, Positive: userKillsFiltered}

	binds, err := us.UserZoneFilters(def)
	if err != nil {
		t.Fatalf("UserZoneFilters: %v", err)
	}
	if strings.Join(binds, ",") != ":round_from,:round_to,:steam_id" {
		t.Fatalf("filters %v, want the three the statement reads, sorted", binds)
	}

	open := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	rows, err := us.GetUserZoneValues(match, def, open)
	if err != nil {
		t.Fatalf("GetUserZoneValues: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("unfiltered rows %+v, want one per attacker", rows)
	}
	late := HeatmapFilter{RoundFrom: 2, RoundTo: -1}
	if rows, err := us.GetUserZoneValues(match, def, late); err != nil || len(rows) != 0 {
		t.Errorf("round filter from 2: rows %+v err %v, want none", rows, err)
	}
	one := HeatmapFilter{RoundFrom: -1, RoundTo: -1, SteamID: "200"}
	rows, err = us.GetUserZoneValues(match, def, one)
	if err != nil || len(rows) != 1 || rows[0].Subject != "200" {
		t.Errorf("player filter 200: rows %+v err %v, want the one row for 200", rows, err)
	}

	noFilterBind := UserKindDef{Kind: UserKindZones, Positive: `SELECT attacker AS subject_key, 'de_test|A' AS dim, 1 AS value FROM events`}
	if binds, err := us.UserZoneFilters(noFilterBind); err != nil || len(binds) != 0 {
		t.Errorf("a statement reading no filter: binds %v err %v, want none", binds, err)
	}
	if _, err := us.GetUserHeatmapEvents(match, UserKindDef{Kind: UserKindHeatmap, Positive: `SELECT match_id, round, pos_x AS x, pos_y AS y, victim AS subject_key
		FROM events WHERE match_id = :match_id AND :round_from IS NULL`}, open, HeatmapBBox{MinX: -1, MinY: -1, MaxX: 1, MaxY: 1}, "", 0, 0); err == nil {
		t.Error("a positions statement reading a zones filter ran")
	}
}

// TestUserZoneEventsList: a zones kind's events statement lists the rows of one zone (its dim), with
// the view's filter applied by the statement; a zone with no rows lists none; a kind with no events
// statement has no list.
func TestUserZoneEventsList(t *testing.T) {
	st := openUserScopeStore(t, "userevents-zone")
	us := &UserKindService{st: st}
	match := metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}
	def := UserKindDef{Kind: UserKindZones, Positive: userKillsFiltered, Events: userKillEvents}
	open := HeatmapFilter{RoundFrom: -1, RoundTo: -1}

	got, err := us.GetUserZoneEvents(match, def, "de_test|A", open, 0, 0)
	if err != nil {
		t.Fatalf("GetUserZoneEvents: %v", err)
	}
	if got.Total != 3 {
		t.Fatalf("zone A events: total %d, want 3 kills", got.Total)
	}
	if r := got.Rows[0]; r.Tick == nil || r.Seq == nil || r.X == nil {
		t.Fatalf("zone row %+v: want tick, seq and position", r)
	}
	if got, err := us.GetUserZoneEvents(match, def, "de_test|B", open, 0, 0); err != nil || got.Total != 0 {
		t.Errorf("zone B events: %+v err %v, want none", got, err)
	}
	if got, err := us.GetUserZoneEvents(match, def, "de_test|A", HeatmapFilter{RoundFrom: 2, RoundTo: -1}, 0, 0); err != nil || got.Total != 0 {
		t.Errorf("zone A events from round 2: %+v err %v, want none", got, err)
	}
	if _, err := us.GetUserZoneEvents(match, UserKindDef{Kind: UserKindZones, Positive: userKillsFiltered}, "de_test|A", open, 0, 0); err == nil {
		t.Error("a zones kind with no events statement listed events")
	}
	bad := def
	bad.Events = `SELECT attacker AS subject_key, 'de_test|A' AS dim FROM events`
	if _, err := us.GetUserZoneEvents(match, bad, "de_test|A", open, 0, 0); err == nil || !strings.Contains(err.Error(), "round") {
		t.Errorf("an events statement with no round column: err %v, want a refusal naming it", err)
	}
	if err := validUserKind(UserKindDef{Kind: UserKindHeatmap, Positive: userKillsWithEvent, Events: userKillEvents}); err == nil {
		t.Error("a heatmap kind with an events statement was accepted")
	}
}

// The worked zones example of the user guide (the zones view on the Profile): its statement and its
// events statement must pass the gate and run, with the view's filter binds, over the scope.
const userGuideZoneKills = `SELECT e.attacker AS subject_key, m.map || '|' || ez.zone_key AS dim, COUNT(*) AS value
	FROM events e JOIN matches m ON m.id = e.match_id
	JOIN event_zones ez ON ez.match_id = e.match_id AND ez.src = 'event' AND ez.seq = e.seq AND ez.role = 'attacker'
	WHERE e.kind = 'kill' AND e.attacker <> '' AND ez.zone_key IS NOT NULL
	AND (:round_from IS NULL OR e.round >= :round_from) AND (:round_to IS NULL OR e.round <= :round_to)
	AND (:steam_id IS NULL OR e.attacker = :steam_id)
	AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) sr
		WHERE json_extract(sr.value, '$[0]') = e.match_id AND json_extract(sr.value, '$[1]') = e.round
		AND json_extract(sr.value, '$[2]') = e.attacker))
	GROUP BY e.attacker, dim`

func TestUserGuideZoneExampleRuns(t *testing.T) {
	st := openUserScopeStore(t, "userevents-guide")
	us := &UserKindService{st: st}
	mapScope := metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}
	def := UserKindDef{Kind: UserKindZones, Positive: userGuideZoneKills, Events: userKillEvents}
	rows, err := us.GetUserZoneValues(mapScope, def, HeatmapFilter{RoundFrom: -1, RoundTo: -1})
	if err != nil {
		t.Fatalf("the guide's zones statement: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("the fixture has no zone linkages, so the guide's statement reads none: %+v", rows)
	}
	binds, err := us.UserZoneFilters(def)
	if err != nil {
		t.Fatalf("UserZoneFilters: %v", err)
	}
	if strings.Join(binds, ",") != ":round_from,:round_to,:side_rounds,:steam_id" {
		t.Fatalf("the guide's filters %v", binds)
	}
	if _, err := us.GetUserZoneEvents(mapScope, def, "de_test|1", HeatmapFilter{RoundFrom: -1, RoundTo: -1}, 0, 0); err != nil {
		t.Fatalf("the guide's events statement: %v", err)
	}
}
