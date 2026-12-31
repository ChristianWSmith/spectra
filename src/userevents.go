package main

import (
	"errors"
	"fmt"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/metrics"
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
}

// UserEventList is one page of a sideloaded list. Total counts every row; Truncated reports rows
// after this page.
type UserEventList struct {
	Rows      []UserEventRow `json:"rows"`
	Total     int            `json:"total"`
	Truncated bool           `json:"truncated"`
	Limit     int            `json:"limit"`
	Offset    int            `json:"offset"`
}

// The sources a polar heatmap list reads: its positive end, its negative end, or both (a cell
// with no sign). A single-source kind has one source, named "" or "positive".
const (
	userSourcePositive = "positive"
	userSourceNegative = "negative"
	userSourceBoth     = "both"
)

// GetUserHeatmapEvents lists the rows behind a region of a sideloaded heatmap, for a scope. The
// rows are the positions rows the raster plots inside the box, admitted by the view's filter
// (userSideLookup and heatPoint.admit, as the raster admits them). A polar kind reads the end the
// cell's sign names: source is "positive" or "negative", or "both" for a cell with no sign.
func (s *UserKindService) GetUserHeatmapEvents(sc metrics.UserScope, def UserKindDef, f HeatmapFilter, box HeatmapBBox, source string, limit, offset int) (UserEventList, error) {
	if def.Kind != UserKindHeatmap {
		return UserEventList{}, fmt.Errorf("user kind %q is not a heatmap", def.Kind)
	}
	if err := validUserKind(def); err != nil {
		return UserEventList{}, err
	}
	if box.Zone != nil {
		return UserEventList{}, errors.New("a sideloaded heatmap's region is a box, not a zone")
	}
	picked, err := userHeatSources(def, source)
	if err != nil {
		return UserEventList{}, err
	}
	ctx, release := s.startRun()
	defer release()
	sc, err = normalUserScope(sc)
	if err != nil {
		return UserEventList{}, err
	}
	ids, err := s.scopeMatchIDs(sc, true)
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
	for _, i := range picked {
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
	ids, err := s.scopeMatchIDs(sc, false)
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

// userHeatSources picks the statements a heatmap list reads, by the source the drill names.
func userHeatSources(def UserKindDef, source string) ([]int, error) {
	if !def.Polar {
		if source != "" && source != userSourcePositive {
			return nil, fmt.Errorf("a single-source heatmap has no %q end", source)
		}
		return []int{0}, nil
	}
	switch source {
	case userSourcePositive:
		return []int{0}, nil
	case userSourceNegative:
		return []int{1}, nil
	case userSourceBoth:
		return []int{0, 1}, nil
	}
	return nil, fmt.Errorf("a polar heatmap list names its end: %q, %q or %q", userSourcePositive, userSourceNegative, userSourceBoth)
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
	return UserEventList{Rows: page, Total: total, Truncated: hi < total, Limit: limit, Offset: offset}, nil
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
