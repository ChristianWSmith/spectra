package main

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/analytics"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/zones"
)

// HeatmapBBox is the world rectangle a heatmap list read selects. A row is
// kept when its admitted point (the same point the raster plots) lies inside
// it, edges included.
//
// Zone, when set, selects one zone of the map's effective zone set (its
// zone-set index, the zone key the count and the click both carry) instead of
// the rectangle: a row is kept when its point resolves to that zone on its own
// floor (zones.Resolver: the carved region, else the nearest centroid), the
// same rule the event linkage (event_zones) was written with. MinX..MaxY are
// ignored then.
type HeatmapBBox struct {
	MinX float64 `json:"minX"`
	MinY float64 `json:"minY"`
	MaxX float64 `json:"maxX"`
	MaxY float64 `json:"maxY"`
	Zone *int    `json:"zone,omitempty"`
}

// contains reports whether (x, y) is in the rectangle.
func (b HeatmapBBox) contains(x, y float64) bool {
	return x >= b.MinX && x <= b.MaxX && y >= b.MinY && y <= b.MaxY
}

// heatZoneResolver is the zone resolver of the matches' map: the map's active
// zone set and its pack layers, the same inputs ZoneLinks resolved with. The
// matches are one map's (a map or career list), so the first match names it.
func heatZoneResolver(st *store.Store, matchIDs []int64) (*zones.Resolver, error) {
	order, err := st.MatchesInListOrder(matchIDs)
	if err != nil || len(order) == 0 {
		return zones.NewResolver(nil, nil), err
	}
	mapName := order[0].Map
	set, ok, err := st.ActiveZoneSet(mapName)
	if err != nil || !ok {
		return zones.NewResolver(nil, nil), err
	}
	pack, ok, err := st.MapPack(mapName)
	if err != nil {
		return nil, err
	}
	var layers []zones.LayerBand
	if ok {
		if layers, err = zones.ParseLayerBands(pack.Layers); err != nil {
			return nil, err
		}
	}
	return zones.NewResolver(set.Zones, layers), nil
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
// position; grenades: the throw origin or the blast). On a kill-shaped row
// (kills, deaths, damage) VictimPos is the event's own victim/hit position
// (nil when the event records no victim) and AttackerPos the point the
// attacker's stored zone was resolved against (analytics.AttackerLinkPoint —
// nil when the event records no attacker or stores no position for it).
// DetailJSON is the event's stored payload for grenade rows (the throw contract
// throwfacts parses).
type HeatmapEventRow struct {
	EventID int64  `json:"eventId"`
	MatchID int64  `json:"matchId"`
	Map     string `json:"map"`
	ScoreCT int    `json:"scoreCt"`
	ScoreT  int    `json:"scoreT"`
	// ExtractedAt is the match's import date (matches.extracted_at, through
	// MatchListOrder): the list's third leading cell, beside the score line and
	// the map. The Go zero (a match the extract never stamped) draws as the dash
	// through fmtDate.
	ExtractedAt time.Time `json:"extractedAt"`
	// The teams rows' clan names for this row's match ("" when the extract
	// recorded none): the list's match cell is the score line, which names
	// TEAMS — the frontend resolves a missing name from RostersForMatches'
	// `team_<player>` synthesis.
	CTName        string              `json:"ctName"`
	TName         string              `json:"tName"`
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
	// AttackerPos is the attacker's own point on a kill-shaped row: the point
	// the stored attacker zone was resolved against (analytics.AttackerLinkPoint,
	// the same rule the linkage was written under — a kill with no attacker
	// position falls back to the event's point, a damage row never borrows the
	// victim's). Nil is the honest unknown (the event records no attacker, or
	// stores no position for it) and the list draws no coordinates, never a
	// guess.
	AttackerPos *HeatmapPoint `json:"attackerPos,omitempty"`
	DetailJSON  string        `json:"detailJson,omitempty"`
	// The throw log's fields for a grenade row, paired as analytics.Utility pairs
	// them (the match Utility throw log reads the same rows). A detonation row
	// (<util>_det) carries the blast's damage, flash ms and affected victims
	// (Affected is the JSON steamId array), the paired throw's origin (ThrowPos)
	// and the throw's contract (ThrowDetailJSON). A throw row (<util>_thrown)
	// carries the paired detonation's position (DetPos, Z from the detonation).
	FlashMs         int           `json:"flashMs"`
	Affected        string        `json:"affected,omitempty"`
	ThrowPos        *HeatmapPoint `json:"throwPos,omitempty"`
	ThrowDetailJSON string        `json:"throwDetailJson,omitempty"`
	DetPos          *HeatmapPoint `json:"detPos,omitempty"`
	// ThrowTick is the paired throw's own tick on a detonation row (0 when unpaired); a throw row
	// carries its own tick.
	ThrowTick int `json:"throwTick,omitempty"`
	// Zone is the stored zone of Pos (event_zones): the linkage of the role this
	// kind plots — heatZoneRole says which — resolved against the map's active
	// zone set at analyze time, never here. "" is the honest unknown (no zone
	// set, or no stored position for that party) and the list shows the dash.
	Zone string `json:"zone,omitempty"`
	// AttackerZone and VictimZone are the two parties' stored zones on a
	// kill-shaped row (kills, deaths, damage — the killer and victim zone
	// columns): the attacker-role and victim-role linkages of the same event,
	// read beside Zone in one batched ask (Zone and the plotted role's label
	// are the same stored row). "" is the honest unknown — no stored position
	// for that party, or no active zone set — and the list shows the dash,
	// never a guess. A grenade row carries neither: its table reads Zone,
	// ThrowZone and DetZone.
	AttackerZone string `json:"attackerZone,omitempty"`
	VictimZone   string `json:"victimZone,omitempty"`
	// ThrowZone and DetZone are a grenade row's two positions as zones: its own
	// side is Zone's label, the paired grenade event's side (ThrowPos / DetPos,
	// filled by grenadePairs.enrich) is read beside it. "" when that side is
	// absent (no link, or a party with no stored position) — the dash, never a
	// guess.
	ThrowZone string `json:"throwZone,omitempty"`
	DetZone   string `json:"detZone,omitempty"`
	// seq is the row's event seq in its match (the link's key); not serialised.
	seq int
	// pairedSeq is the seq of the grenade event this row's other side came from
	// (the detonation of a throw row, the throw of a detonation row), set by
	// grenadePairs.enrich beside ThrowPos / DetPos. Not serialised.
	pairedSeq int
}

// HeatmapEventList is the rows inside one page of the box: at most limit of
// them, starting at offset, in the app-wide match order then round, tick and
// seq. Total counts every in-box row; Truncated reports rows after this page.
// Rosters carries the human roster rows of the page's matches that recorded
// no team clan name (models.MatchListPage's shape) — the input the score
// line's `team_<player>` synthesis needs, read once for the page.
type HeatmapEventList struct {
	Rows      []HeatmapEventRow            `json:"rows"`
	Rosters   map[int64][]models.PlayerRef `json:"rosters,omitempty"`
	Total     int                          `json:"total"`
	Truncated bool                         `json:"truncated"`
	Limit     int                          `json:"limit"`
	Offset    int                          `json:"offset"`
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
// kill rows once and admits each as a kill and as a death. The result is one
// page: offset rows skipped, at most limit returned, so a caller pages the
// selection instead of losing the rows past the cap. Candidates are held in
// a buffer trimmed to offset+limit, so memory is bounded by the page
// position, not by the row count.
func heatEventList(st *store.Store, sc metrics.UserScope, matchIDs []int64, kind string, f HeatmapFilter, box HeatmapBBox, limit, offset int) (HeatmapEventList, error) {
	return heatEventListFrom(st, sc, matchIDs, kind, f, box, limit, offset, heatListStatements)
}

// heatEventListFrom is heatEventList with the row source named: heatListStatements reads the
// built-in statement rows (kills, deaths, damage, kd), heatListWalk the Go walk over the events.
func heatEventListFrom(st *store.Store, sc metrics.UserScope, matchIDs []int64, kind string, f HeatmapFilter, box HeatmapBBox, limit, offset int, source heatListSource) (HeatmapEventList, error) {
	if kind == "presence" || kind == heatmapKindComms {
		return HeatmapEventList{}, errors.New(kind + " is a sample raster with no events; it has no event list")
	}
	if err := validHeatmapKind(kind); err != nil {
		return HeatmapEventList{}, err
	}
	var zoneOf *zones.Resolver
	if box.Zone != nil {
		var err error
		if zoneOf, err = heatZoneResolver(st, matchIDs); err != nil {
			return HeatmapEventList{}, err
		}
	}
	if _, _, ok := grenadeUtilKind(kind); ok {
		var err error
		if matchIDs, err = heatGrenadeCurrent(st, matchIDs); err != nil {
			return HeatmapEventList{}, err
		}
	}
	if limit <= 0 {
		limit = heatEventListDefault
	}
	if offset < 0 {
		offset = 0
	}
	keep := limit + offset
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
		if len(buf) > keep {
			buf = buf[:keep]
		}
	}
	if source == heatListStatements && heatStatementKind(kind) {
		err = heatStatementWalk(st, sc, ids, kind, f, box, zoneOf, rank, sideAt, &buf, &out.Total, keep, trim)
	} else {
		err = st.ForEachEventsForMatches(models.EventFilter{Kind: eventKind, SteamID: f.SteamID}, ids, func(batch []store.MatchEventRow) error {
			for _, mr := range batch {
				for ki, k := range kinds {
					row, x, y, ok := admitEventPoint(mr, k, f, sideAt)
					if !ok {
						continue
					}
					z := pointZ(row, k)
					if box.Zone != nil {
						if zoneOf.Resolve(x, y, z) != *box.Zone {
							continue
						}
					} else if !box.contains(x, y) {
						continue
					}
					out.Total++
					buf = append(buf, heatEventCand{rank: rank[mr.MatchID], kindIdx: ki, mr: mr,
						pt: HeatmapPoint{X: x, Y: y, Z: z}, kind: k})
				}
			}
			if len(buf) > 2*keep {
				trim()
			}
			return nil
		})
	}
	if err != nil {
		return out, err
	}
	if sideErr != nil {
		return out, sideErr
	}
	trim()
	// One page of the ordered candidates: the offset rows are skipped, never
	// dropped from the selection — Total still counts every in-box row, and
	// Truncated says whether rows follow this page.
	if offset > len(buf) {
		offset = len(buf)
	}
	out.Offset = offset
	page := buf[offset:]
	out.Truncated = out.Total > offset+len(page)

	for _, c := range page {
		row := c.mr.Row
		m := info[c.mr.MatchID]
		r := HeatmapEventRow{
			EventID:       row.ID,
			MatchID:       c.mr.MatchID,
			Map:           m.Map,
			ScoreCT:       m.ScoreCT,
			ScoreT:        m.ScoreT,
			ExtractedAt:   m.ExtractedAt,
			CTName:        m.CTName,
			TName:         m.TName,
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
			seq:           row.Seq,
		}
		if row.Attacker != "" {
			r.Attacker = &HeatmapEventPlayer{SteamID: row.Attacker, Name: row.AttackerName, Side: sideAt(c.mr.MatchID, row.Attacker, row.Round)}
		}
		if row.Victim != "" {
			r.Victim = &HeatmapEventPlayer{SteamID: row.Victim, Name: row.VictimName, Side: sideAt(c.mr.MatchID, row.Victim, row.Round)}
		}
		if _, util := eventHeatmapKind(c.kind); util == "" {
			// A kill-shaped row carries BOTH parties' points: the victim's
			// (the event's own hit position — the point the victim's stored
			// zone names) and the attacker's (analytics.AttackerLinkPoint —
			// the point the attacker's stored zone names, the same rule the
			// linkage was written under). A party the event never recorded
			// keeps nil beside its absent zone — the cell draws no
			// coordinates, never a guess.
			if row.Victim != "" && row.PosX != nil && row.PosY != nil {
				r.VictimPos = &HeatmapPoint{X: *row.PosX, Y: *row.PosY, Z: row.PosZ}
			}
			if row.Attacker != "" {
				if x, y, z := analytics.AttackerLinkPoint(models.EventFromRow(row)); x != nil && y != nil {
					r.AttackerPos = &HeatmapPoint{X: *x, Y: *y, Z: z}
				}
			}
		} else {
			detail, err := st.EventDetailJSON(row.ID)
			if err != nil {
				return out, err
			}
			r.DetailJSON = detail
		}
		out.Rows = append(out.Rows, r)
	}
	// The score line's `team_<player>` input: ONE batched read for this page's
	// matches that recorded no team clan name (the ListMatchesPage precedent) —
	// never a per-row or per-match read.
	var needRoster []int64
	seenRoster := map[int64]bool{}
	for _, r := range out.Rows {
		if (r.CTName == "" || r.TName == "") && !seenRoster[r.MatchID] {
			seenRoster[r.MatchID] = true
			needRoster = append(needRoster, r.MatchID)
		}
	}
	if len(needRoster) > 0 {
		ros, rosterErr := st.RostersForMatches(needRoster)
		if rosterErr != nil {
			return out, rosterErr
		}
		out.Rosters = ros
	}
	pairs, err := loadGrenadePairs(st, out.Rows)
	if err != nil {
		return out, err
	}
	for i := range out.Rows {
		if err := pairs.enrich(st, &out.Rows[i]); err != nil {
			return out, err
		}
	}
	if err := fillHeatEventZones(st, out.Rows); err != nil {
		return out, err
	}
	return out, nil
}

// grenadeUtilKind splits a grenade heatmap kind (<util>_thrown / <util>_det)
// into its utility kind and whether it is the throw side.
func grenadeUtilKind(kind string) (util string, thrown bool, ok bool) {
	switch {
	case strings.HasSuffix(kind, "_thrown"):
		return strings.TrimSuffix(kind, "_thrown"), true, true
	case strings.HasSuffix(kind, "_det"):
		return strings.TrimSuffix(kind, "_det"), false, true
	}
	return "", false, false
}

// grenadePairs holds, per match of the kept grenade rows, what a grenade row reads from its
// other side: the utility rows (the blast stats, store.GetUtility), the throw and detonation
// events by seq, and the throw → detonation link (the stored grenade_links rows only).
type grenadePairs struct {
	util       map[int64][]models.UtilityEvent
	throwBySeq map[int64]map[int]store.MatchEventRow
	detBySeq   map[int64]map[int]store.MatchEventRow
	throwOfDet map[int64]map[int]int
	detOfThrow map[int64]map[int]int
}

// heatGrenadeCurrent keeps the matches whose grenade rows can be read honestly: the GrenadeLinks
// and Utility stamps are both current under the live fingerprints. A behind or never-analysed match
// is excluded whole (the same fail-closed rule the read gate applies to a behind scope), so its
// rows are absent from the list rather than paired by a read-time rule. Nothing is recomputed here.
func heatGrenadeCurrent(st *store.Store, matchIDs []int64) ([]int64, error) {
	out := make([]int64, 0, len(matchIDs))
	for _, id := range matchIDs {
		current, err := st.DerivationsCurrent(id, []string{"GrenadeLinks", "Utility"})
		if err != nil {
			return nil, err
		}
		if current {
			out = append(out, id)
		}
	}
	return out, nil
}

func loadGrenadePairs(st *store.Store, rows []HeatmapEventRow) (grenadePairs, error) {
	p := grenadePairs{
		util:       map[int64][]models.UtilityEvent{},
		throwBySeq: map[int64]map[int]store.MatchEventRow{},
		detBySeq:   map[int64]map[int]store.MatchEventRow{},
		throwOfDet: map[int64]map[int]int{},
		detOfThrow: map[int64]map[int]int{},
	}
	var ids []int64
	seen := map[int64]bool{}
	for _, r := range rows {
		if _, _, ok := grenadeUtilKind(r.Kind); !ok || seen[r.MatchID] {
			continue
		}
		seen[r.MatchID] = true
		ids = append(ids, r.MatchID)
	}
	for _, id := range ids {
		u, _, err := st.GetUtility(id)
		if err != nil {
			return p, err
		}
		p.util[id] = u
		p.throwBySeq[id] = map[int]store.MatchEventRow{}
		p.detBySeq[id] = map[int]store.MatchEventRow{}
		p.throwOfDet[id] = map[int]int{}
		p.detOfThrow[id] = map[int]int{}
		// The stored links are the GrenadeLinks derivation's rows. A current match with none
		// stored has no pairs; the rule is never run at read time.
		links, err := st.GrenadeLinksOf(id)
		if err != nil {
			return p, err
		}
		for _, l := range links {
			p.throwOfDet[id][l.DetSeq] = l.ThrowSeq
			p.detOfThrow[id][l.ThrowSeq] = l.DetSeq
		}
	}
	if len(ids) == 0 {
		return p, nil
	}
	visit := func(kind string, into map[int64]map[int]store.MatchEventRow) error {
		return st.ForEachEventsForMatches(models.EventFilter{Kind: kind}, ids, func(batch []store.MatchEventRow) error {
			for _, mr := range batch {
				into[mr.MatchID][mr.Row.Seq] = mr
			}
			return nil
		})
	}
	if err := visit(models.EventGrenadeThrow, p.throwBySeq); err != nil {
		return p, err
	}
	return p, visit(models.EventGrenade, p.detBySeq)
}

// blastOf is the utility row of a detonation: the one at the detonation's tick by its thrower of its
// kind, preferring the row whose blast point is the detonation's own point.
func (p grenadePairs) blastOf(matchID int64, tick int, x, y *float64, thrower, util string) *models.UtilityEvent {
	var pick *models.UtilityEvent
	rows := p.util[matchID]
	for i := range rows {
		u := &rows[i]
		if u.Tick != tick || u.Thrower != thrower || u.Kind != util {
			continue
		}
		if pick == nil {
			pick = u
		}
		if u.DetX != nil && x != nil && *u.DetX == *x && u.DetY != nil && y != nil && *u.DetY == *y {
			return u
		}
	}
	return pick
}

// enrich fills the throw log's fields of one grenade row from its linked other side. Both sides
// carry the blast stats of the detonation (damage, flash ms, affected) from the detonation's
// utility row. A throw row carries its detonation's point and z (DetPos); a detonation row carries
// its throw's origin and contract (ThrowPos, ThrowDetailJSON) and the throw's tick (ThrowTick). A
// row with no link keeps the other side empty: nothing is guessed.
func (p grenadePairs) enrich(st *store.Store, r *HeatmapEventRow) error {
	util, thrown, ok := grenadeUtilKind(r.Kind)
	if !ok || r.Attacker == nil {
		return nil
	}
	thrower := r.Attacker.SteamID
	if thrown {
		detSeq, linked := p.detOfThrow[r.MatchID][r.seq]
		if !linked {
			return nil
		}
		det, ok := p.detBySeq[r.MatchID][detSeq]
		if !ok {
			return nil
		}
		if blast := p.blastOf(r.MatchID, det.Row.Tick, det.Row.PosX, det.Row.PosY, thrower, util); blast != nil {
			r.Damage = blast.Damage
			r.FlashMs = blast.FlashMs
			r.Affected = blast.Affected
		}
		if det.Row.PosX != nil && det.Row.PosY != nil {
			r.DetPos = &HeatmapPoint{X: *det.Row.PosX, Y: *det.Row.PosY, Z: det.Row.PosZ}
			r.pairedSeq = detSeq
		}
		return nil
	}
	throwSeq, linked := p.throwOfDet[r.MatchID][r.seq]
	if !linked {
		return nil
	}
	throw, ok := p.throwBySeq[r.MatchID][throwSeq]
	if !ok {
		return nil
	}
	px, py := r.Pos.X, r.Pos.Y
	if blast := p.blastOf(r.MatchID, r.Tick, &px, &py, thrower, util); blast != nil {
		r.Damage = blast.Damage
		r.FlashMs = blast.FlashMs
		r.Affected = blast.Affected
	}
	r.ThrowTick = throw.Row.Tick
	if throw.Row.PosX != nil && throw.Row.PosY != nil {
		r.ThrowPos = &HeatmapPoint{X: *throw.Row.PosX, Y: *throw.Row.PosY, Z: throw.Row.PosZ}
		r.pairedSeq = throwSeq
	}
	detail, err := st.EventDetailJSON(throw.Row.ID)
	if err != nil {
		return err
	}
	r.ThrowDetailJSON = detail
	return nil
}

// pointZ is the Z of the point eventSample plots for a row under kind: the
// attacker's Z on a kill whose attacker position is set, else the row's own.
func pointZ(row models.EventRow, kind string) *float64 {
	if kind == "kills" && row.AttackerPosX != nil && row.AttackerPosY != nil {
		return row.AttackerPosZ
	}
	return row.PosZ
}

// heatZoneRole is the event_zones role the row's plotted point was stored
// under — the role naming the SAME position admitEventPoint picked: a kill
// plots the attacker's position (falling back to the event's own, the raster's
// documented rule, which analytics.AttackerLinkPoint mirrors), deaths and
// damage plot the victim's, and both grenade flavors plot the event's own
// point under the thrower. kd walks its kills and its deaths rows, so its
// displayed position decides exactly as those kinds do. "" names no role (an
// unrecognised kind): such a row carries no zone.
func heatZoneRole(kind string) string {
	switch kind {
	case "kills":
		return models.EventZoneRoleAttacker
	case "deaths", "damage":
		return models.EventZoneRoleVictim
	}
	if _, util := eventHeatmapKind(kind); util != "" {
		return models.EventZoneRoleAttacker
	}
	return ""
}

// fillHeatEventZones stamps each kept row with its stored zones (event_zones
// through store.EventZoneLabels): Zone is the zone of the row's own Pos under
// the role heatZoneRole names; a kill-shaped row also carries BOTH parties'
// labels (AttackerZone / VictimZone — the killer and victim zone columns,
// asked in the same batch, so Zone and the plotted party's label are the same
// stored row); and a grenade row's ThrowZone / DetZone are its own side plus
// the paired grenade event's side (the ThrowPos / DetPos grenadePairs.enrich
// filled — read only when that side carries a position, so an unpaired row
// keeps the dash it showed before).
//
// The page reads the stored linkages only: a zone-set write deletes the
// affected matches' ZoneLinks stamps, and the recompute batch re-links them
// (reads never write). Nothing resolves a zone here: the linkage is data and
// analytics owns the resolution (the owner's ruling).
func fillHeatEventZones(st *store.Store, rows []HeatmapEventRow) error {
	// One ask per row: the roles its table reads — a kill-shaped row reads
	// BOTH parties (the killer and victim zone columns), a grenade row its own
	// side plus its paired event's (always the attacker role — a grenade event's
	// own point is what ZoneLinks stores under it) when the row carries that
	// side's position.
	type ask struct {
		row         int
		seq         int
		both        bool
		own         store.EventZoneKey
		pair        store.EventZoneKey
		hasPair     bool
		pairIsThrow bool
	}
	perMatch := map[int64][]ask{}
	for i := range rows {
		r := &rows[i]
		role := heatZoneRole(r.Kind)
		if role == "" {
			continue
		}
		a := ask{row: i, seq: r.seq, own: store.EventZoneKey{Seq: r.seq, Role: role}}
		if util, thrown, ok := grenadeUtilKind(r.Kind); ok {
			if util != "" && ((thrown && r.DetPos != nil) || (!thrown && r.ThrowPos != nil)) {
				a.pair = store.EventZoneKey{Seq: r.pairedSeq, Role: models.EventZoneRoleAttacker}
				a.hasPair = true
				a.pairIsThrow = !thrown
			}
		} else {
			a.both = true
		}
		perMatch[r.MatchID] = append(perMatch[r.MatchID], a)
	}
	for matchID, asks := range perMatch {
		keys := make([]store.EventZoneKey, 0, 3*len(asks))
		attackerKey := func(seq int) store.EventZoneKey {
			return store.EventZoneKey{Seq: seq, Role: models.EventZoneRoleAttacker}
		}
		victimKey := func(seq int) store.EventZoneKey {
			return store.EventZoneKey{Seq: seq, Role: models.EventZoneRoleVictim}
		}
		for _, a := range asks {
			keys = append(keys, a.own)
			if a.both {
				keys = append(keys, attackerKey(a.seq), victimKey(a.seq))
			}
			if a.hasPair {
				keys = append(keys, a.pair)
			}
		}
		labels, err := st.EventZoneLabels(matchID, keys)
		if err != nil {
			return err
		}
		for _, a := range asks {
			r := &rows[a.row]
			r.Zone = labels[a.own]
			if a.both {
				r.AttackerZone = labels[attackerKey(a.seq)]
				r.VictimZone = labels[victimKey(a.seq)]
			}
			if _, thrown, ok := grenadeUtilKind(r.Kind); ok {
				if thrown {
					r.ThrowZone = r.Zone
				} else {
					r.DetZone = r.Zone
				}
			}
			if a.hasPair {
				if a.pairIsThrow {
					r.ThrowZone = labels[a.pair]
				} else {
					r.DetZone = labels[a.pair]
				}
			}
		}
	}
	return nil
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
// filters, with their point inside box. limit <= 0 means 500 rows; offset
// skips that many of the ordered rows (the page window).
func (s *MapService) GetMapHeatmapEvents(mapName, side, kind string, f HeatmapFilter, box HeatmapBBox, limit, offset int) (HeatmapEventList, error) {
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
	return heatEventList(s.st, metrics.UserScope{Kind: metrics.UserScopeMap, Map: mapName}, ids, kind, f, box, limit, offset)
}

// GetCareerHeatmapEvents lists the events inside a box of one career heatmap:
// the rows GetCareerHeatmap would plot for the same scope, kind and filters,
// with their point inside box. limit <= 0 means 500 rows; offset skips that
// many of the ordered rows (the page window).
func (s *ProfileService) GetCareerHeatmapEvents(steamID, window, mapName, side, kind string, f HeatmapFilter, box HeatmapBBox, limit, offset int) (HeatmapEventList, error) {
	if mapName == "all" || mapName == "" {
		return HeatmapEventList{}, fmt.Errorf("career heatmap needs one map; the scope's map is %q", mapName)
	}
	if kind == "presence" || kind == heatmapKindComms {
		return HeatmapEventList{}, errors.New(kind + " is a sample raster with no events; it has no event list")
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
	return heatEventList(s.st, metrics.UserScope{Kind: metrics.UserScopeCareer, SteamID: steamID, Window: window, Map: mapName, Side: side}, ids, kind, f, box, limit, offset)
}

// GetMatchHeatmapEvents lists the events inside a box of one match: the rows
// the match's own heatmap would plot for the same kind, side and filters, with
// their point inside box. An unanalysed match (not ready) is not an error: it
// has no rows yet, so the list is empty, as GetMapHeatmapEvents skips a map's
// unready matches. limit <= 0 means 500 rows; offset skips that many of the
// ordered rows (the page window).
func (s *MatchService) GetMatchHeatmapEvents(matchID int64, kind string, f HeatmapFilter, box HeatmapBBox, limit, offset int) (HeatmapEventList, error) {
	ready, err := s.st.ReadyMatchIDs()
	if err != nil {
		return HeatmapEventList{}, err
	}
	if !slices.Contains(ready, matchID) {
		return HeatmapEventList{}, nil
	}
	return heatEventList(s.st, metrics.UserScope{Kind: metrics.UserScopeMatch, MatchID: matchID}, []int64{matchID}, kind, f, box, limit, offset)
}
