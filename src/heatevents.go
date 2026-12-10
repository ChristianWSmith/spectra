package main

import (
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// HeatmapBBox is the world rectangle a heatmap list read selects. A row is
// kept when its admitted point (the same point the raster plots) lies inside
// it, edges included.
type HeatmapBBox struct {
	MinX float64 `json:"minX"`
	MinY float64 `json:"minY"`
	MaxX float64 `json:"maxX"`
	MaxY float64 `json:"maxY"`
}

func (b HeatmapBBox) contains(x, y float64) bool {
	return x >= b.MinX && x <= b.MaxX && y >= b.MinY && y <= b.MaxY
}

// heatEventListDefault caps the rows a list read returns when the caller
// sends no limit; Total still counts every in-box row.
const heatEventListDefault = 500

// HeatmapPoint is a world position; Z is nil when the event carries none.
type HeatmapPoint struct {
	X float64  `json:"x"`
	Y float64  `json:"y"`
	Z *float64 `json:"z,omitempty"`
}

// HeatmapEventPlayer is one party of an event: the steam id, the name the
// event recorded, and the side the party played that round ("" when unknown).
type HeatmapEventPlayer struct {
	SteamID string `json:"steamId"`
	Name    string `json:"name"`
	Side    string `json:"side"`
}

// HeatmapEventRow is one event inside the selected box. Kind is the heatmap
// kind the row was admitted under: kills/deaths/damage, or a grenade kind
// (<util>_thrown / <util>_det); for kd each row says kills or deaths.
//
// Attacker is the killer, the damaging player or the thrower; Victim the
// killed or damaged player. Pos is the admitted point (kills: the attacker's
// position; grenades: the throw origin or the blast). VictimPos is the event's
// own victim/hit position on kill rows. DetailJSON is the event's stored
// payload for grenade rows (the throw contract throwfacts parses).
type HeatmapEventRow struct {
	EventID       int64               `json:"eventId"`
	MatchID       int64               `json:"matchId"`
	Match         string              `json:"match"`
	Map           string              `json:"map"`
	Round         int                 `json:"round"`
	Tick          int                 `json:"tick"`
	TickRate      float64             `json:"tickRate"`
	Kind          string              `json:"kind"`
	Weapon        string              `json:"weapon"`
	Attacker      *HeatmapEventPlayer `json:"attacker,omitempty"`
	Victim        *HeatmapEventPlayer `json:"victim,omitempty"`
	Headshot      bool                `json:"headshot"`
	Wallbang      bool                `json:"wallbang"`
	ThroughSmoke  bool                `json:"throughSmoke"`
	AttackerBlind bool                `json:"attackerBlind"`
	Damage        int                 `json:"damage"`
	Pos           HeatmapPoint        `json:"pos"`
	VictimPos     *HeatmapPoint       `json:"victimPos,omitempty"`
	DetailJSON    string              `json:"detailJson,omitempty"`
}

// HeatmapEventList is the rows inside a box: at most limit of them, in the
// app-wide match order then round, tick and seq. Total counts every in-box
// row; Truncated reports Total > len(Rows).
type HeatmapEventList struct {
	Rows      []HeatmapEventRow `json:"rows"`
	Total     int               `json:"total"`
	Truncated bool              `json:"truncated"`
	Limit     int               `json:"limit"`
}

// heatEventCand is one admitted in-box row awaiting the final order.
type heatEventCand struct {
	rank    int
	kindIdx int
	mr      store.MatchEventRow
	pt      HeatmapPoint
	kind    string
}

// heatEventList is the one list read behind GetMapHeatmapEvents and
// GetCareerHeatmapEvents. It walks the same rows the raster walks, admits
// them with admitEventPoint (the raster's rule), keeps the rows whose point
// is inside the box, and orders them by the app-wide match order. kd walks the
// kill rows once and admits each as a kill and as a death. Candidates are
// held in a buffer trimmed to 2*limit, so memory is bounded by the limit, not
// by the row count.
func heatEventList(st *store.Store, matchIDs []int64, kind string, f HeatmapFilter, box HeatmapBBox, limit int) (HeatmapEventList, error) {
	if kind == "presence" {
		return HeatmapEventList{}, errors.New("presence is a sample raster with no events; it has no event list")
	}
	if err := validHeatmapKind(kind); err != nil {
		return HeatmapEventList{}, err
	}
	if limit <= 0 {
		limit = heatEventListDefault
	}
	out := HeatmapEventList{Rows: []HeatmapEventRow{}, Limit: limit}
	order, err := st.MatchesInListOrder(matchIDs)
	if err != nil {
		return out, err
	}
	info := make(map[int64]store.MatchListOrder, len(order))
	rank := make(map[int64]int, len(order))
	ids := make([]int64, 0, len(order))
	for i, m := range order {
		info[m.ID] = m
		rank[m.ID] = i
		ids = append(ids, m.ID)
	}

	// Sides are resolved per match on first use: the team filter needs them
	// for every row, the output needs them for the kept rows only.
	sides := map[int64]map[int]map[string]string{}
	var sideErr error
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

	kinds := []string{kind}
	eventKind, _ := eventHeatmapKind(kind)
	if kind == "kd" {
		kinds = []string{"kills", "deaths"}
		eventKind, _ = eventHeatmapKind("kills")
	}
	var buf []heatEventCand
	trim := func() {
		sort.SliceStable(buf, func(i, j int) bool { return heatEventLess(buf[i], buf[j]) })
		if len(buf) > limit {
			buf = buf[:limit]
		}
	}
	err = st.ForEachEventsForMatches(models.EventFilter{Kind: eventKind, SteamID: f.SteamID}, ids, func(batch []store.MatchEventRow) error {
		for _, mr := range batch {
			for ki, k := range kinds {
				row, x, y, ok := admitEventPoint(mr, k, f, sideAt)
				if !ok || !box.contains(x, y) {
					continue
				}
				out.Total++
				buf = append(buf, heatEventCand{rank: rank[mr.MatchID], kindIdx: ki, mr: mr,
					pt: HeatmapPoint{X: x, Y: y, Z: pointZ(row, k)}, kind: k})
			}
		}
		if len(buf) > 2*limit {
			trim()
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if sideErr != nil {
		return out, sideErr
	}
	trim()
	out.Truncated = out.Total > len(buf)

	for _, c := range buf {
		row := c.mr.Row
		m := info[c.mr.MatchID]
		r := HeatmapEventRow{
			EventID:       row.ID,
			MatchID:       c.mr.MatchID,
			Match:         fmt.Sprintf("%s %d-%d", m.Map, m.ScoreCT, m.ScoreT),
			Map:           m.Map,
			Round:         row.Round,
			Tick:          row.Tick,
			TickRate:      m.TickRate,
			Kind:          c.kind,
			Weapon:        row.Weapon,
			Headshot:      row.Headshot,
			Wallbang:      row.Wallbang,
			ThroughSmoke:  row.ThroughSmoke,
			AttackerBlind: row.AttackerBlind,
			Damage:        row.Dmg,
			Pos:           c.pt,
		}
		if row.Attacker != "" {
			r.Attacker = &HeatmapEventPlayer{SteamID: row.Attacker, Name: row.AttackerName, Side: sideAt(c.mr.MatchID, row.Attacker, row.Round)}
		}
		if row.Victim != "" {
			r.Victim = &HeatmapEventPlayer{SteamID: row.Victim, Name: row.VictimName, Side: sideAt(c.mr.MatchID, row.Victim, row.Round)}
		}
		if c.kind == "kills" && row.PosX != nil && row.PosY != nil {
			r.VictimPos = &HeatmapPoint{X: *row.PosX, Y: *row.PosY, Z: row.PosZ}
		}
		if _, util := eventHeatmapKind(c.kind); util != "" {
			detail, err := st.EventDetailJSON(row.ID)
			if err != nil {
				return out, err
			}
			r.DetailJSON = detail
		}
		out.Rows = append(out.Rows, r)
	}
	return out, nil
}

// pointZ is the Z of the point eventSample plots for a row under kind: the
// attacker's Z on a kill whose attacker position is set, else the row's own.
func pointZ(row models.EventRow, kind string) *float64 {
	if kind == "kills" && row.AttackerPosX != nil && row.AttackerPosY != nil {
		return row.AttackerPosZ
	}
	return row.PosZ
}

// heatEventLess orders candidates: match order, round, tick, seq, then the
// kind index (kd's kills before deaths on the same event).
func heatEventLess(a, b heatEventCand) bool {
	if a.rank != b.rank {
		return a.rank < b.rank
	}
	if a.mr.Row.Round != b.mr.Row.Round {
		return a.mr.Row.Round < b.mr.Row.Round
	}
	if a.mr.Row.Tick != b.mr.Row.Tick {
		return a.mr.Row.Tick < b.mr.Row.Tick
	}
	if a.mr.Row.Seq != b.mr.Row.Seq {
		return a.mr.Row.Seq < b.mr.Row.Seq
	}
	return a.kindIdx < b.kindIdx
}

// GetMapHeatmapEvents lists the events inside a box of one map's heatmap: the
// rows the map raster (GetMapHeatmap) would plot for the same kind, side and
// filters, with their point inside box. limit <= 0 means 500 rows.
func (s *MapService) GetMapHeatmapEvents(mapName, side, kind string, f HeatmapFilter, box HeatmapBBox, limit int) (HeatmapEventList, error) {
	if !mappack.IsMapName(mapName) {
		return HeatmapEventList{}, fmt.Errorf("%q is not a map id (expected a de_ map name)", mapName)
	}
	switch side {
	case "", "all":
		f.Team = ""
	case "t", "ct":
		f.Team = side
	default:
		return HeatmapEventList{}, fmt.Errorf("side must be all, t or ct, not %q", side)
	}
	ids, err := s.st.ReadyMatchIDsForMap(mapName)
	if err != nil {
		return HeatmapEventList{}, err
	}
	return heatEventList(s.st, ids, kind, f, box, limit)
}

// GetCareerHeatmapEvents lists the events inside a box of one career heatmap:
// the rows GetCareerHeatmap would plot for the same scope, kind and filters,
// with their point inside box. limit <= 0 means 500 rows.
func (s *ProfileService) GetCareerHeatmapEvents(steamID, window, mapName, side, kind string, f HeatmapFilter, box HeatmapBBox, limit int) (HeatmapEventList, error) {
	if mapName == "all" || mapName == "" {
		return HeatmapEventList{}, fmt.Errorf("career heatmap needs one map; the scope's map is %q", mapName)
	}
	if kind == "presence" {
		return HeatmapEventList{}, errors.New("presence is a sample raster with no events; it has no event list")
	}
	if err := validHeatmapKind(kind); err != nil {
		return HeatmapEventList{}, err
	}
	scope := metrics.LiveScope{SteamID: steamID, Window: window, Map: mapName, Side: side, Baseline: metrics.BaselineNone}
	idSet, err := metrics.ReadProfileScopeMatchIDs(s.st, scope)
	if err != nil {
		return HeatmapEventList{}, err
	}
	ids := make([]int64, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	f.SteamID = steamID
	return heatEventList(s.st, ids, kind, f, box, limit)
}
