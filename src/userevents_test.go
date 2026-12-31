package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/store"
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
// lists its rows with no tick. A polar kind lists both ends.
func TestUserHeatmapEventsRegion(t *testing.T) {
	st := openUserScopeStore(t, "userevents-heat")
	us := &UserKindService{st: st}
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	career := metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: "100", Window: "all", Map: "de_test", Side: "all"}
	around := HeatmapBBox{MinX: 50, MinY: 50, MaxX: 150, MaxY: 150}

	got, err := us.GetUserHeatmapEvents(career, UserKindDef{Kind: UserKindHeatmap, Positive: userKillsWithEvent}, f, around, 0, 0)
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
	got, err = us.GetUserHeatmapEvents(career, plain, f, around, 0, 0)
	if err != nil {
		t.Fatalf("GetUserHeatmapEvents (no event columns): %v", err)
	}
	if got.Total != 1 || got.Rows[0].Tick != nil || got.Rows[0].Seq != nil {
		t.Fatalf("a row with no event columns: %+v, want listed with no tick", got)
	}

	polar := UserKindDef{Kind: UserKindHeatmap, Polar: true, Positive: userKillsWithEvent, Negative: userVictimsAtOrigin,
		PositiveLabel: "Kills", NegativeLabel: "Deaths"}
	origin := HeatmapBBox{MinX: -10, MinY: -10, MaxX: 10, MaxY: 10}
	// Two kills' victims stand at the origin (the third is at -500, -500): a polar list reads both
	// ends, and each row names its end.
	got, err = us.GetUserHeatmapEvents(metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}, polar, f, origin, 0, 0)
	if err != nil {
		t.Fatalf("polar: %v", err)
	}
	if got.Total != 2 {
		t.Errorf("polar list at the origin: total %d, want the two negative-end rows", got.Total)
	}
	for _, r := range got.Rows {
		if r.Source != userSourceNegative {
			t.Errorf("polar row source %q, want %q", r.Source, userSourceNegative)
		}
	}
	bothEnds := HeatmapBBox{MinX: -1000, MinY: -1000, MaxX: 1000, MaxY: 1000}
	got, err = us.GetUserHeatmapEvents(metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"}, polar, f, bothEnds, 0, 0)
	if err != nil {
		t.Fatalf("polar, whole map: %v", err)
	}
	if got.Total != 6 {
		t.Errorf("polar list over the whole map: total %d, want 6 (three kill rows and three death rows)", got.Total)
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

	first, err := us.GetUserHeatmapEvents(all, def, f, box, 2, 0)
	if err != nil {
		t.Fatalf("page one: %v", err)
	}
	if first.Total != 3 || len(first.Rows) != 2 || !first.Truncated {
		t.Fatalf("page one: total %d rows %d truncated %v, want 3, 2, true", first.Total, len(first.Rows), first.Truncated)
	}
	second, err := us.GetUserHeatmapEvents(all, def, f, box, 2, 2)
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
		FROM events WHERE match_id = :match_id AND :round_from IS NULL`}, open, HeatmapBBox{MinX: -1, MinY: -1, MaxX: 1, MaxY: 1}, 0, 0); err == nil {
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

// TestUserEventsRichRows: a sideloaded row that names its event carries the rich row a built-in list
// shows for that event (the same HeatmapEventRow, from the same enrichment), and a row that names none
// stays plain. The kill is the kills built-in's row for the same kill and scope.
func TestUserEventsRichRows(t *testing.T) {
	st := openUserScopeStore(t, "userevents-rich")
	us := &UserKindService{st: st}
	f := HeatmapFilter{RoundFrom: -1, RoundTo: -1}
	career := metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: "100", Window: "all", Map: "de_test", Side: "all"}
	around := HeatmapBBox{MinX: 50, MinY: 50, MaxX: 150, MaxY: 150}

	got, err := us.GetUserHeatmapEvents(career, UserKindDef{Kind: UserKindHeatmap, Positive: userKillsWithEvent}, f, around, 0, 0)
	if err != nil || got.Total != 1 {
		t.Fatalf("GetUserHeatmapEvents: total %d err %v, want one kill", got.Total, err)
	}
	if got.Rows[0].Event == nil {
		t.Fatalf("a row that names its event carries no rich row: %+v", got.Rows[0])
	}
	ids, err := us.scopeMatchIDs(career, true)
	if err != nil {
		t.Fatalf("scopeMatchIDs: %v", err)
	}
	built, err := heatEventList(st, career, ids, "kills", f, around, 0, 0)
	if err != nil || len(built.Rows) != 1 {
		t.Fatalf("built-in kills list: rows %d err %v, want one", len(built.Rows), err)
	}
	// The user statement selects no z column, so its point has no Z; the built-in row's Z is the
	// statement's own. Every other field is the same event read the same way.
	user, want := *got.Rows[0].Event, built.Rows[0]
	user.Pos.Z, want.Pos.Z = nil, nil
	if !reflect.DeepEqual(user, want) {
		t.Errorf("user kill row differs from the built-in kills row:\nuser  %+v\nbuilt %+v", user, want)
	}
	if got.Rosters == nil && built.Rosters != nil {
		t.Errorf("user list has no rosters, the built-in list has some")
	}

	plain, err := us.GetUserHeatmapEvents(career, UserKindDef{Kind: UserKindHeatmap, Positive: userKillsPerMatch}, f, around, 0, 0)
	if err != nil || plain.Total != 1 || plain.Rows[0].Event != nil {
		t.Errorf("a row with no event columns: %+v err %v, want one plain row", plain, err)
	}

	zone, err := us.GetUserZoneEvents(metrics.UserScope{Kind: metrics.UserScopeMap, Map: "de_test"},
		UserKindDef{Kind: UserKindZones, Events: userKillEvents}, "de_test|A", f, 0, 0)
	if err != nil || zone.Total != 3 {
		t.Fatalf("zone A events: total %d err %v, want 3", zone.Total, err)
	}
	for _, r := range zone.Rows {
		if r.Event == nil || r.Event.Attacker == nil || r.Event.Attacker.SteamID != r.Subject || r.Event.Kind != "kills" {
			t.Errorf("zone row %+v: want its kill's rich row with the attacker", r)
		}
	}
}

// userGuideZoneEventsOnly is the worked events-only zones kind of the user guide: a kill per zone, as
// the built-in kills zone counts it (a kill that the kill_credit rule counts, placed at the killer's own
// position, the event's when it has none; no position, no row). It declares no statement of its own.
// Its values are the counts of its rows per player and zone, and a zone's list is those rows.
const userGuideZoneEventsOnly = `SELECT p.match_id, p.round, p.subject_key, p.dim, p.tick, p.seq, p.x, p.y, p.z FROM (
	SELECT ez.match_id AS match_id, e.round AS round, e.attacker AS subject_key,
		m.map || '|' || CAST(ez.zone_key AS TEXT) AS dim, e.tick AS tick, e.seq AS seq,
		CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_x ELSE e.pos_x END AS x,
		CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_y ELSE e.pos_y END AS y,
		CASE WHEN e.apos_x IS NOT NULL AND e.apos_y IS NOT NULL THEN e.apos_z ELSE e.pos_z END AS z
	FROM event_zones AS ez
	JOIN events AS e ON e.match_id = ez.match_id AND e.seq = ez.seq
	JOIN matches AS m ON m.id = ez.match_id
	JOIN kill_credit AS kcr ON kcr.match_id = e.match_id AND kcr.seq = e.seq AND kcr.counts_as_kill = 1
	WHERE ez.match_id IN (SELECT value FROM json_each(:match_ids))
		AND ez.src = 'event' AND ez.role = 'attacker' AND ez.zone_key IS NOT NULL
		AND e.kind = 'kill' AND e.attacker <> '' AND NOT is_bot_key(e.attacker)
) AS p
WHERE p.x IS NOT NULL AND p.y IS NOT NULL
	AND (:round_from IS NULL OR p.round >= :round_from)
	AND (:round_to IS NULL OR p.round <= :round_to)
	AND (:steam_id IS NULL OR p.subject_key = :steam_id)
	AND (:steam_ids IS NULL OR p.subject_key IN (SELECT value FROM json_each(:steam_ids)))
	AND (:side_rounds IS NULL OR EXISTS (SELECT 1 FROM json_each(:side_rounds) AS sr
		WHERE json_extract(sr.value, '$[0]') = p.match_id AND json_extract(sr.value, '$[1]') = p.round
		AND json_extract(sr.value, '$[2]') = p.subject_key))
	AND ((:z_min IS NULL AND :z_max IS NULL)
		OR (p.z IS NULL AND :include_unknown_z = 1)
		OR (p.z IS NOT NULL AND (:z_min IS NULL OR p.z >= :z_min) AND (:z_max IS NULL OR p.z < :z_max)))`

// TestZoneEventsOnlyCounts: a zones kind with only its events statement is valued from those rows, per
// player and zone with the all-players fold, and the values are the built-in kills zone figures under
// every filter and scope the zone views send. Each zone's list has as many rows as its fold value.
func TestZoneEventsOnlyCounts(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "zone-events-only.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	matchID := seedZoneValueMatch(t, st)
	seedTeamKillMatch(t, st)
	seedZonePoolFixtures(t, st)
	metrics.InstallReadGate(st)
	us := &UserKindService{st: st}
	def := UserKindDef{Kind: UserKindZones, Events: userGuideZoneEventsOnly}
	scopes := []metrics.UserScope{
		{Kind: metrics.UserScopeMatch, MatchID: matchID},
		{Kind: metrics.UserScopeMap, Map: "de_test"},
		{Kind: metrics.UserScopeCareer, SteamID: "100", Window: "all", Map: "de_test", Side: "all"},
	}
	for _, sc := range scopes {
		for _, fc := range zoneSQLFilters() {
			got, err := us.GetUserZoneValues(sc, def, fc.f)
			if err != nil {
				t.Fatalf("%s %s: events-only values: %v", sc.Kind, fc.name, err)
			}
			want, err := zoneSQLRows(t, st, sc, "kills", fc.f)
			if err != nil {
				t.Fatalf("%s %s: built-in kills: %v", sc.Kind, fc.name, err)
			}
			requireSameZonePairs(t, sc.Kind+" "+fc.name, zonePairs(t, got), zonePairs(t, want))
			if fc.name != "none" {
				continue
			}
			if len(got) == 0 {
				t.Fatalf("%s: the fixture's kills count in no zone, so the example checks nothing", sc.Kind)
			}
			if sc.Kind != metrics.UserScopeMatch {
				continue
			}
			for _, r := range got {
				if r.Subject != "" {
					continue
				}
				list, err := us.GetUserZoneEvents(sc, def, r.Dim, fc.f, 0, 0)
				if err != nil {
					t.Fatalf("zone %s list: %v", r.Dim, err)
				}
				if float64(list.Total) != *r.Value {
					t.Errorf("zone %s: value %v but its list has %d rows", r.Dim, *r.Value, list.Total)
				}
			}
		}
	}
}
