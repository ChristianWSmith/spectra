package main

import (
	"errors"
	"fmt"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The event lists of a sideloaded kind. A heatmap region drill lists the rows behind the region:
// the positions rows the raster plots there, admitted by the same filter. A zones list shows the
// events statement's rows of one zone. A row names its event when it carries a tick (the replay
// opens there); a row without one is listed with no link. Rows are ordered as the built-in lists
// order events: the app-wide match order, then round, tick and seq (rows without one last).

// UserEventRow is one row of a sideloaded list. Source names the end of a polar heatmap the row
// came from ("positive" or "negative"; "" for a single source and a zones list). X and Y are nil
// for a zones row that carries no position.
type UserEventRow struct {
	MatchID  int64    `json:"matchId"`
	Map      string   `json:"map"`
	TickRate float64  `json:"tickRate"`
	Round    int      `json:"round"`
	Tick     *int64   `json:"tick,omitempty"`
	Seq      *int64   `json:"seq,omitempty"`
	Subject  string   `json:"subject"`
	X        *float64 `json:"x,omitempty"`
	Y        *float64 `json:"y,omitempty"`
	Weight   float64  `json:"weight"`
	Source   string   `json:"source,omitempty"`
	// Event is the rich row of the event this row names (a match and a seq the events table holds
	// as a kill, damage or grenade row): the same row a built-in list shows, built by richHeatRow and
	// enriched by finishHeatRows. Nil when the row names no such event; the plain fields then stand alone.
	Event *HeatmapEventRow `json:"event,omitempty"`
}

// UserEventList is one page of a sideloaded list. Total counts every row; Truncated reports rows
// after this page. Rosters is the built-in list's roster input for the rich rows of the page.
type UserEventList struct {
	Rows      []UserEventRow               `json:"rows"`
	Rosters   map[int64][]models.PlayerRef `json:"rosters,omitempty"`
	Total     int                          `json:"total"`
	Truncated bool                         `json:"truncated"`
	Limit     int                          `json:"limit"`
	Offset    int                          `json:"offset"`
}

// The end names a polar heatmap's rows carry. A single-source kind's rows carry none.
const (
	userSourcePositive = "positive"
	userSourceNegative = "negative"
)

// GetUserHeatmapEvents lists the rows behind a region of a sideloaded heatmap, for a scope. The
// rows are the positions rows the raster plots inside the box, admitted by the view's filter
// (userSideLookup and heatPoint.admit, as the raster admits them). A polar kind lists both ends'
// rows, as the built-in K/D list lists kills and deaths whatever the cell holds; each row names its end.
func (s *UserKindService) GetUserHeatmapEvents(sc metrics.UserScope, def UserKindDef, f HeatmapFilter, box HeatmapBBox, limit, offset int) (UserEventList, error) {
	if def.Kind != UserKindHeatmap {
		return UserEventList{}, fmt.Errorf("user kind %q is not a heatmap", def.Kind)
	}
	if err := validUserKind(def); err != nil {
		return UserEventList{}, err
	}
	if box.Zone != nil {
		return UserEventList{}, errors.New("a sideloaded heatmap's region is a box, not a zone")
	}
	ctx, release := s.startRun()
	defer release()
	sc, err := normalUserScope(sc)
	if err != nil {
		return UserEventList{}, err
	}
	ids, err := s.scopeSet(sc, def, true)
	if err != nil {
		return UserEventList{}, err
	}
	if err := s.gateAll(ctx, sc, ids, def); err != nil {
		return UserEventList{}, err
	}
	if sc.Kind == metrics.UserScopeCareer {
		f.SteamID = sc.SteamID
	}
	sideAt, err := userSideLookup(s.st, ids, f)
	if err != nil {
		return UserEventList{}, err
	}
	stmts := userKindStatements(def)
	var rows []UserEventRow
	for i := range stmts {
		prs, err := metrics.RunPositions(ctx, s.st, stmts[i], sc, ids, def.Params)
		if err != nil {
			return UserEventList{}, err
		}
		name := ""
		if def.Polar {
			name = userSourcePositive
			if i == 1 {
				name = userSourceNegative
			}
		}
		for _, r := range prs {
			p := heatPoint{X: r.X, Y: r.Y, Weight: r.Weight, MatchID: r.MatchID, Round: r.Round, Subject: r.Subject}
			if r.Z != nil {
				p.Z, p.HasZ = *r.Z, true
			}
			if !p.admit(f, sideAt) || !box.contains(r.X, r.Y) {
				continue
			}
			x, y := r.X, r.Y
			rows = append(rows, UserEventRow{MatchID: r.MatchID, Round: r.Round, Tick: r.Tick, Seq: r.Seq,
				Subject: r.Subject, X: &x, Y: &y, Weight: r.Weight, Source: name})
		}
	}
	return pageUserEvents(s.st, ids, rows, limit, offset)
}

// GetUserZoneEvents lists the events of one zone of a zones kind that declares an events statement.
// zone is the zone's dim (the zones statement's own spelling, "map|key"); the statement reads the
// view's filter binds itself, so the rows are the filtered events.
func (s *UserKindService) GetUserZoneEvents(sc metrics.UserScope, def UserKindDef, zone string, f HeatmapFilter, limit, offset int) (UserEventList, error) {
	if def.Kind != UserKindZones {
		return UserEventList{}, fmt.Errorf("user kind %q is not a zones kind", def.Kind)
	}
	if def.Events == "" {
		return UserEventList{}, errors.New("this zones kind declares no events statement, so its zones have no list")
	}
	if err := validUserKind(def); err != nil {
		return UserEventList{}, err
	}
	ctx, release := s.startRun()
	defer release()
	sc, err := normalUserScope(sc)
	if err != nil {
		return UserEventList{}, err
	}
	ids, err := s.scopeSet(sc, def, false)
	if err != nil {
		return UserEventList{}, err
	}
	if err := s.gateAll(ctx, sc, ids, def); err != nil {
		return UserEventList{}, err
	}
	if perr, err := metrics.ZoneEventsGate(def.Events, sc, def.Params); err != nil {
		return UserEventList{}, err
	} else if perr != nil {
		return UserEventList{}, fmt.Errorf("invalid events statement: %s (at %d)", perr.Message, perr.Pos)
	}
	if sc.Kind == metrics.UserScopeCareer {
		f.SteamID = sc.SteamID
	}
	uf, err := s.userFilter(sc, ids, f)
	if err != nil {
		return UserEventList{}, err
	}
	evs, err := metrics.RunUserZoneEvents(ctx, s.st, def.Events, sc, ids, def.Params, uf)
	if err != nil {
		return UserEventList{}, err
	}
	var rows []UserEventRow
	for _, e := range evs {
		if e.Dim != zone {
			continue
		}
		rows = append(rows, UserEventRow{MatchID: e.MatchID, Round: e.Round, Tick: e.Tick, Seq: e.Seq,
			Subject: e.Subject, X: e.X, Y: e.Y})
	}
	return pageUserEvents(s.st, ids, rows, limit, offset)
}

// UserZoneFilters lists the view's filter binds a zones kind reads (its statement and its events
// statement), sorted and without repeats. The view offers only the filters listed here.
func (s *UserKindService) UserZoneFilters(def UserKindDef) ([]string, error) {
	if def.Kind != UserKindZones {
		return nil, fmt.Errorf("user kind %q has no zone filters", def.Kind)
	}
	if err := validUserKind(def); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, expr := range []string{def.Positive, def.Events} {
		if expr == "" {
			continue
		}
		binds, perr, err := metrics.ZoneFilterBinds(expr)
		if err != nil {
			return nil, err
		}
		if perr != nil {
			return nil, fmt.Errorf("invalid statement: %s (at %d)", perr.Message, perr.Pos)
		}
		for _, b := range binds {
			if !seen[b] {
				seen[b] = true
				out = append(out, b)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// userFilter is the view's filter as a zones statement's filter binds take it: the round range, the
// player, the final-side roster (SteamIDs), the side at each round (the team filter, as the
// player-rounds of the set on that side), and the floor's z band.
func (s *UserKindService) userFilter(sc metrics.UserScope, ids []int64, f HeatmapFilter) (metrics.UserFilter, error) {
	var u metrics.UserFilter
	if f.RoundFrom >= 0 {
		v := int64(f.RoundFrom)
		u.RoundFrom = &v
	}
	if f.RoundTo > 0 {
		v := int64(f.RoundTo)
		u.RoundTo = &v
	}
	if f.SteamID != "" {
		v := f.SteamID
		u.SteamID = &v
	}
	u.SteamIDs = f.SteamIDs
	if f.ZMin != nil {
		v := *f.ZMin
		u.ZMin = &v
	}
	if f.ZMax != nil {
		v := *f.ZMax
		u.ZMax = &v
	}
	u.IncludeUnknownZ = f.IncludeUnknownZ
	if f.Team != "" {
		u.SideRounds = []metrics.RoundPlayer{}
		for _, id := range ids {
			exact, err := s.st.GetRoundPlayerSides(id)
			if err != nil {
				return metrics.UserFilter{}, err
			}
			for round, players := range exact {
				for steam, side := range players {
					if side == f.Team {
						u.SideRounds = append(u.SideRounds, metrics.RoundPlayer{MatchID: id, Round: round, SteamID: steam})
					}
				}
			}
		}
	}
	return u, nil
}

// pageUserEvents orders the rows as the built-in lists order events, fills each row's match
// (map and tick rate, the replay's loop needs the rate), and returns one page.
func pageUserEvents(st *store.Store, matchIDs []int64, rows []UserEventRow, limit, offset int) (UserEventList, error) {
	order, err := st.MatchesInListOrder(matchIDs)
	if err != nil {
		return UserEventList{}, err
	}
	rank := make(map[int64]int, len(order))
	info := make(map[int64]store.MatchListOrder, len(order))
	for i, m := range order {
		rank[m.ID] = i
		info[m.ID] = m
	}
	for i := range rows {
		m := info[rows[i].MatchID]
		rows[i].Map = m.Map
		rows[i].TickRate = m.TickRate
	}
	sort.SliceStable(rows, func(a, b int) bool {
		x, y := rows[a], rows[b]
		if rx, ry := rankOf(rank, x.MatchID), rankOf(rank, y.MatchID); rx != ry {
			return rx < ry
		}
		if x.Round != y.Round {
			return x.Round < y.Round
		}
		if c := cmpOptInt(x.Tick, y.Tick); c != 0 {
			return c < 0
		}
		if c := cmpOptInt(x.Seq, y.Seq); c != 0 {
			return c < 0
		}
		if x.Source != y.Source {
			return x.Source < y.Source
		}
		return x.Subject < y.Subject
	})
	if limit <= 0 {
		limit = heatEventListDefault
	}
	if offset < 0 {
		offset = 0
	}
	total := len(rows)
	lo := min(offset, total)
	hi := min(lo+limit, total)
	page := rows[lo:hi]
	if page == nil {
		page = []UserEventRow{}
	}
	rosters, err := attachUserEvents(st, page, info)
	if err != nil {
		return UserEventList{}, err
	}
	return UserEventList{Rows: page, Rosters: rosters, Total: total, Truncated: hi < total, Limit: limit, Offset: offset}, nil
}

// attachUserEvents gives each page row that names its event the rich row of that event. A row names
// its event by its match and seq, and the events table must hold that seq as a kill, damage or grenade
// row (heatKindOfEventRow). The rich row is built by richHeatRow and enriched by finishHeatRows, as a
// built-in row is. A grenade event counts only in a match whose grenade derivations are current, as
// the built-in grenade lists admit it. A row that names no such event keeps its plain fields. It
// returns the rosters the page's rich rows need.
func attachUserEvents(st *store.Store, page []UserEventRow, info map[int64]store.MatchListOrder) (map[int64][]models.PlayerRef, error) {
	want := map[int64]map[int]bool{}
	var ids []int64
	for _, r := range page {
		if r.Seq == nil {
			continue
		}
		if want[r.MatchID] == nil {
			want[r.MatchID] = map[int]bool{}
			ids = append(ids, r.MatchID)
		}
		want[r.MatchID][int(*r.Seq)] = true
	}
	if len(ids) == 0 {
		return nil, nil
	}
	events := map[int64]map[int]models.EventRow{}
	err := st.ForEachEventsForMatches(models.EventFilter{Kinds: models.PlottedEventKinds}, ids, func(batch []store.MatchEventRow) error {
		for _, mr := range batch {
			if !want[mr.MatchID][mr.Row.Seq] {
				continue
			}
			if events[mr.MatchID] == nil {
				events[mr.MatchID] = map[int]models.EventRow{}
			}
			events[mr.MatchID][mr.Row.Seq] = mr.Row
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	type named struct {
		i    int
		row  models.EventRow
		kind string
	}
	var found []named
	var grenadeIDs []int64
	seenGrenade := map[int64]bool{}
	for i, r := range page {
		if r.Seq == nil {
			continue
		}
		row, ok := events[r.MatchID][int(*r.Seq)]
		if !ok {
			continue
		}
		kind, ok := heatKindOfEventRow(row)
		if !ok {
			continue
		}
		if _, util := eventHeatmapKind(kind); util != "" && !seenGrenade[r.MatchID] {
			seenGrenade[r.MatchID] = true
			grenadeIDs = append(grenadeIDs, r.MatchID)
		}
		found = append(found, named{i: i, row: row, kind: kind})
	}
	current, err := heatGrenadeCurrent(st, grenadeIDs)
	if err != nil {
		return nil, err
	}
	currentSet := make(map[int64]bool, len(current))
	for _, id := range current {
		currentSet[id] = true
	}

	var sideErr error
	sides := map[int64]map[int]map[string]string{}
	sideAt := func(matchID int64, steamID string, round int) string {
		m, ok := sides[matchID]
		if !ok {
			var err error
			m, err = st.GetRoundPlayerSides(matchID)
			if err != nil && sideErr == nil {
				sideErr = err
			}
			sides[matchID] = m
		}
		return m[round][steamID]
	}

	var rich []HeatmapEventRow
	var at []int
	for _, f := range found {
		r := page[f.i]
		if _, util := eventHeatmapKind(f.kind); util != "" && !currentSet[r.MatchID] {
			continue
		}
		var pt HeatmapPoint
		if r.X != nil && r.Y != nil {
			pt = HeatmapPoint{X: *r.X, Y: *r.Y}
		}
		hr, err := richHeatRow(st, info[r.MatchID], r.MatchID, f.row, f.kind, pt, sideAt)
		if err != nil {
			return nil, err
		}
		rich = append(rich, hr)
		at = append(at, f.i)
	}
	if sideErr != nil {
		return nil, sideErr
	}
	rosters, err := finishHeatRows(st, rich)
	if err != nil {
		return nil, err
	}
	for j, i := range at {
		page[i].Event = &rich[j]
	}
	return rosters, nil
}

// heatKindOfEventRow is the built-in heatmap kind an events row is listed under: a kill is kills, a
// damage row is damage, and a grenade throw or detonation is its utility's <util>_thrown or <util>_det
// (models.UtilityWeaponKind names the utility). Any other row has no built-in list, so it is ("", false).
func heatKindOfEventRow(row models.EventRow) (string, bool) {
	switch row.Kind {
	case models.EventKill:
		return "kills", true
	case models.EventDamage:
		return "damage", true
	case models.EventGrenade, models.EventGrenadeThrow:
		util := models.UtilityWeaponKind(row.Weapon)
		if util == "" {
			return "", false
		}
		if row.Kind == models.EventGrenadeThrow {
			return util + "_thrown", true
		}
		return util + "_det", true
	}
	return "", false
}

// rankOf is a match's place in the app-wide order (a match the order does not name sorts last).
func rankOf(rank map[int64]int, id int64) int {
	if r, ok := rank[id]; ok {
		return r
	}
	return len(rank)
}

// cmpOptInt orders two optional integers with nil last.
func cmpOptInt(a, b *int64) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	case *a < *b:
		return -1
	case *a > *b:
		return 1
	}
	return 0
}
