package report

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The Map dump: a Markdown copy of what the Map view shows by default, in
// the view's tab order (Overview, Economy, XvY). The match dump's rule
// applies verbatim (match_dump.go's header): tabs are headings, sub-tabs are
// subheadings, each panel is a table. The Heatmaps tab (raster images, not
// metrics) and the Reports tab are not in the dump, exactly as the Match
// dump omits its Positioning and Reports tabs.
//
// Every value is a Go read: the map-grain metric rows
// (store.GetMetricValuesForMap, ONE read for the whole dump) over the
// official map's ready matches. Nothing is computed here — a card's rate is
// the stored metric's own value, and a metric with no fresh row shows the
// honest dash like every other cell.
//
// Labels: a panel takes the metric's catalog title where the view labels a
// pile by it, and the view's own words for a dimension (side, buy class,
// role, site); an unlabelled dimension (a round-end reason) prints its dim
// exactly as the view's card does.

// MapReport is the map-scope data map (builtin + plugin templates).
type MapReport struct {
	// MapName is the official map the report addresses (:map_name's value).
	MapName string
	// Sections is the built-in Map dump (buildMapSections): the Map
	// view's default tabs and panels, in view order.
	Sections    []Section
	GeneratedAt time.Time
}

// mapReadNames is every metric the Map dump reads, once.
var mapReadNames = []string{
	"map_matches", "map_rounds", "map_avg_round_seconds", "map_round_win_pct",
	"map_round_end_reasons", "map_bomb_plant_sites", "map_bomb_defuse_pct",
	"map_buy_class_win_pct", "map_role_win_pct", "map_xvy_win_pct",
}

// mapSideNames are the display names of the side dims.
var mapSideNames = map[string]string{"ct": "CT", "t": "T"}

// mapClassNames are the buy-class labels of the `side:class` dims
// (econ.js BUY_CLASSES order, labelled as the Economy cards label them).
var mapClassNames = map[string]string{
	"pistol": "Pistol", "eco": "Eco", "hero": "Hero", "force": "Force", "full": "Full buy",
}

// mapRoleNames are the role dims of map_role_win_pct. The view shows only
// favourite and underdog (the even role is always half the pool); the dump
// carries every dim the stored rows hold, so no stored value is hidden.
var mapRoleNames = map[string]string{
	"favorite": "Favorite", "underdog": "Underdog", "even": "Even",
}

// mapSiteName uppercases a bomb-site dim ('a' → "A").
func mapSiteName(site string) string { return strings.ToUpper(site) }

// BuildMapData composes the map-scope data for one official map: its own
// dump sections from the stored map-grain values. Only fresh stored values
// are read; nothing is calculated.
func BuildMapData(st *store.Store, mapName string) (*MapReport, error) {
	if strings.TrimSpace(mapName) == "" {
		return nil, fmt.Errorf("no map was selected for this report")
	}
	sections, err := buildMapSections(st, mapName)
	if err != nil {
		return nil, err
	}
	return &MapReport{
		MapName: mapName, Sections: sections, GeneratedAt: time.Now().UTC(),
	}, nil
}

// buildMapSections assembles the Map dump's section list: one section per
// Map-view tab the dump carries (Overview, Economy, XvY), each panel a
// table.
func buildMapSections(st *store.Store, mapName string) ([]Section, error) {
	m, err := readMapMetrics(st, mapName, mapReadNames)
	if err != nil {
		return nil, err
	}

	var out []Section

	// Overview: the totals, the round win % by side, how rounds ended and
	// the bomb's plant and defuse shares per site.
	out = append(out, headingSec(2, "Overview"))
	out = append(out, tableSec(3, "Totals",
		[]string{"Stat", "Value"},
		m.statRows("", "map_matches", "map_rounds", "map_avg_round_seconds")))
	out = append(out, tableSec(3, "Round win %",
		[]string{"Side", "Round win %"}, sideWinRows(m, "map_round_win_pct")))
	out = append(out, tableSec(3, "Round end reasons",
		[]string{"Reason", "Share"}, dimValueRows(m, "map_round_end_reasons", nil)))
	out = append(out, tableSec(3, "Bombs",
		[]string{"Site", "Plant share", "Defuse %"}, bombRows(m)))

	// Economy: the buy-class win % per side and the favourite/underdog
	// rates (the view's Economy tab piles).
	out = append(out, headingSec(2, "Economy"))
	out = append(out, tableSec(3, "Buy-class win %",
		[]string{"Side", "Buy class", "Round win %"}, buyClassRows(m)))
	out = append(out, tableSec(3, "Favorite and underdog",
		[]string{"Role", "Round win %"}, dimValueRows(m, "map_role_win_pct", mapRoleNames)))

	// XvY: the round win % of each alive state, per side (the view's
	// matrix flattened: one row per reached state).
	out = append(out, headingSec(2, "XvY"))
	out = append(out, tableSec(3, "XvY win %",
		[]string{"Side", "Alive", "Round win %"}, xvyRows(m)))

	return out, nil
}

// sideWinRows is a per-side value table (dims ct and t), the view's side
// order; a side with no row still prints, at the dash.
func sideWinRows(m *metricSet, name string) [][]string {
	rows := make([][]string, 0, 2)
	for _, side := range []string{"ct", "t"} {
		rows = append(rows, mdRow(mapSideNames[side], m.cell(name, "", side)))
	}
	return rows
}

// dimValueRows is a "dimension | value" table over every dim the metric
// holds, largest value first (the view's card order), ties by dim. labels
// maps a dim to its display word; an unlisted dim prints as stored.
func dimValueRows(m *metricSet, name string, labels map[string]string) [][]string {
	dims := append([]string(nil), m.dims(name)...)
	sort.SliceStable(dims, func(i, j int) bool {
		vi, okI := m.value(name, "", dims[i])
		vj, okJ := m.value(name, "", dims[j])
		if okI != okJ {
			return okI // a value sorts before a missing one
		}
		if okI && vi != vj {
			return vi > vj
		}
		return dims[i] < dims[j]
	})
	rows := make([][]string, 0, len(dims))
	for _, d := range dims {
		label := d
		if l, ok := labels[d]; ok {
			label = l
		}
		rows = append(rows, mdRow(label, m.cell(name, "", d)))
	}
	return rows
}

// bombRows is the bomb panel: one row per site that carries a plant or a
// defuse row (the view's four cards flattened to Site | Plant share | Defuse %).
func bombRows(m *metricSet) [][]string {
	sites := map[string]bool{}
	for _, name := range []string{"map_bomb_plant_sites", "map_bomb_defuse_pct"} {
		for _, d := range m.dims(name) {
			sites[d] = true
		}
	}
	out := make([][]string, 0, len(sites))
	for _, site := range sortedKeys(sites) {
		out = append(out, mdRow(
			mapSiteName(site),
			m.cell("map_bomb_plant_sites", "", site),
			m.cell("map_bomb_defuse_pct", "", site),
		))
	}
	return out
}

// buyClassRows is the buy-class panel: one row per `side:class` dim, in the
// view's side and buy-class order (CT, then T; pistol, eco, hero, force,
// full), only the classes the stored rows carry.
func buyClassRows(m *metricSet) [][]string {
	classOrder := []string{"pistol", "eco", "hero", "force", "full"}
	dims := m.dims("map_buy_class_win_pct")
	bySide := map[string]map[string]bool{"ct": {}, "t": {}}
	for _, d := range dims {
		side, class, ok := strings.Cut(d, ":")
		if !ok {
			continue
		}
		if bySide[side] == nil {
			bySide[side] = map[string]bool{}
		}
		bySide[side][class] = true
	}
	var rows [][]string
	for _, side := range []string{"ct", "t"} {
		classes := bySide[side]
		ordered := make([]string, 0, len(classes))
		for _, c := range classOrder {
			if classes[c] {
				ordered = append(ordered, c)
			}
		}
		for _, c := range ordered {
			rows = append(rows, mdRow(mapSideNames[side], mapClassNames[c], m.cell("map_buy_class_win_pct", "", side+":"+c)))
		}
	}
	return rows
}

// xvyRows flattens the view's matrix: one row per reached alive state, per
// side, the view's own ordering (own alive descending, then the opponent's).
// The dim is "<own> v <other>" — for the CT subject that is CT alive v T
// alive, exactly what the matrix cell shows.
func xvyRows(m *metricSet) [][]string {
	type state struct {
		side, dim  string
		own, other int
	}
	var states []state
	for _, side := range []string{"ct", "t"} {
		for _, d := range m.dims("map_xvy_win_pct") {
			if _, ok := m.value("map_xvy_win_pct", side, d); !ok {
				continue
			}
			own, other, ok := parseXvyDim(d)
			if !ok {
				continue
			}
			states = append(states, state{side: side, dim: d, own: own, other: other})
		}
	}
	sort.SliceStable(states, func(i, j int) bool {
		if states[i].side != states[j].side {
			return states[i].side < states[j].side // ct before t
		}
		if states[i].own != states[j].own {
			return states[i].own > states[j].own
		}
		return states[i].other > states[j].other
	})
	rows := make([][]string, 0, len(states))
	for _, s := range states {
		rows = append(rows, mdRow(
			mapSideNames[s.side],
			fmt.Sprintf("%d v %d", s.own, s.other),
			m.cell("map_xvy_win_pct", s.side, s.dim),
		))
	}
	return rows
}

// parseXvyDim splits an "<own>v<other>" alive dim.
func parseXvyDim(dim string) (own, other int, ok bool) {
	a, b, found := strings.Cut(dim, "v")
	if !found {
		return 0, 0, false
	}
	if _, err := fmt.Sscanf(a, "%d", &own); err != nil {
		return 0, 0, false
	}
	if _, err := fmt.Sscanf(b, "%d", &other); err != nil {
		return 0, 0, false
	}
	return own, other, true
}

// sortedKeys is a set's keys in sorted order.
func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
