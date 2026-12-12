package report

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// Section is one block of a built-in dump: a heading (Level 1..6, 0 for
// none), an optional summary line (Text), and an optional table (Header and
// Rows). The Go builder assembles the list; the Markdown template ranges over
// it and writes the blocks in order. A table with no rows carries Text
// "No data." so an empty panel still reads as empty, never as missing.
type Section struct {
	Level  int
	Title  string
	Text   string
	Header []string
	Rows   [][]string
}

// headingSec is a heading with nothing under it yet (a tab or a sub-tab).
func headingSec(level int, title string) Section {
	return Section{Level: level, Title: title}
}

// textSec is a heading with one summary line.
func textSec(level int, title, text string) Section {
	return Section{Level: level, Title: title, Text: text}
}

// tableSec is a heading with a table. An empty table says so in its text.
func tableSec(level int, title string, header []string, rows [][]string) Section {
	s := Section{Level: level, Title: title, Header: header, Rows: rows}
	if len(rows) == 0 {
		s.Text = "No data."
	}
	return s
}

// mdCell makes one table cell safe for a Markdown pipe table: a pipe is
// escaped and a line break becomes a space.
func mdCell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	return strings.Join(strings.Fields(s), " ")
}

// mdRow maps a row of cell texts through mdCell.
func mdRow(cells ...string) []string {
	out := make([]string, len(cells))
	for i, c := range cells {
		out[i] = mdCell(c)
	}
	return out
}

// templateFuncs are the helpers the built-in dump templates use. They format
// only; they never read the store.
var templateFuncs = map[string]any{
	"heading": func(level int) string { return strings.Repeat("#", level) },
	"join":    func(cells []string) string { return strings.Join(cells, " | ") },
	"dashes": func(header []string) string {
		parts := make([]string, len(header))
		for i := range parts {
			parts[i] = "---"
		}
		return strings.Join(parts, " | ")
	},
}

// dimKey identifies one stored value inside a subject: the subject's key
// (a SteamID, a team key, or an empty string for an unpartitioned row) and the dim.
type dimKey struct{ subject, dim string }

// metricSet holds the FRESH stored values one dump reads, by metric name.
// A metric the catalog lacks has no definition and reads as the dash; a row
// with a NULL value is absent, never 0 (the same honesty rule as the views).
type metricSet struct {
	defs map[string]models.MetricRow
	vals map[string]map[dimKey]float64
}

// readMetricSet resolves the names to ids and reads their fresh rows with
// read (a store value read: the match grain or the career grain).
func readMetricSet(st *store.Store, names []string, read func(ids []int64) ([]models.MetricValue, error)) (*metricSet, error) {
	m := &metricSet{defs: map[string]models.MetricRow{}, vals: map[string]map[dimKey]float64{}}
	byID := map[int64]string{}
	var ids []int64
	for _, n := range names {
		if _, done := m.defs[n]; done {
			continue
		}
		def, err := st.GetMetricByName(n)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		m.defs[n] = def
		byID[def.ID] = n
		ids = append(ids, def.ID)
	}
	if len(ids) == 0 {
		return m, nil
	}
	values, err := read(ids)
	if err != nil {
		return nil, err
	}
	for _, v := range values {
		n, ok := byID[v.MetricID]
		if !ok || v.Value == nil {
			continue
		}
		if m.vals[n] == nil {
			m.vals[n] = map[dimKey]float64{}
		}
		m.vals[n][dimKey{v.SubjectKey, v.Dim}] = *v.Value
	}
	return m, nil
}

// readMatchMetrics reads names for one match (the match grain).
func readMatchMetrics(st *store.Store, matchID int64, names []string) (*metricSet, error) {
	return readMetricSet(st, names, func(ids []int64) ([]models.MetricValue, error) {
		return st.GetMetricValuesForMatch(matchID, ids)
	})
}

// readPlayerMetrics reads names for one player (the career grain).
func readPlayerMetrics(st *store.Store, steamID string, names []string) (*metricSet, error) {
	return readMetricSet(st, names, func(ids []int64) ([]models.MetricValue, error) {
		return st.GetMetricValuesForPlayer(steamID, ids)
	})
}

// readMapMetrics reads names for one official map (the map grain).
func readMapMetrics(st *store.Store, mapName string, names []string) (*metricSet, error) {
	return readMetricSet(st, names, func(ids []int64) ([]models.MetricValue, error) {
		return st.GetMetricValuesForMap(mapName, ids)
	})
}

// value is one stored value, false when the metric or the row is absent.
func (m *metricSet) value(name, subject, dim string) (float64, bool) {
	v, ok := m.vals[name][dimKey{subject, dim}]
	return v, ok
}

// cell is one value formatted in its metric's own format, or the dash.
func (m *metricSet) cell(name, subject, dim string) string {
	return m.cellAs(name, subject, dim, m.format(name))
}

// cellAs is one value in the given display format (a view's column format
// overrides the metric's own), or the dash.
func (m *metricSet) cellAs(name, subject, dim, format string) string {
	v, ok := m.value(name, subject, dim)
	if !ok {
		return reportCellDash
	}
	if format == "signed" {
		s := reportCell(v, "int")
		if v > 0 {
			s = "+" + s
		}
		return s
	}
	return reportCell(v, format)
}

// format is the metric's display format (empty when the metric is unknown).
func (m *metricSet) format(name string) string {
	return m.defs[name].Format
}

// title is the metric's catalog title, its name when it has none or the
// catalog lacks it.
func (m *metricSet) title(name string) string {
	if d, ok := m.defs[name]; ok && d.Title != "" {
		return d.Title
	}
	return name
}

// dims lists the distinct dims the names carry for any subject, sorted.
func (m *metricSet) dims(names ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range names {
		for k := range m.vals[n] {
			if !seen[k.dim] {
				seen[k.dim] = true
				out = append(out, k.dim)
			}
		}
	}
	sort.Strings(out)
	return out
}

// weaponDims is dims(names...) without the World pseudo-weapon: a statistic
// partitioned by weapon never surfaces World (the metric seeds' NOT_WORLD
// exclusion, spelled by models.WorldWeapon). Event sections of a dump keep
// their World rows — they record what happened.
func (m *metricSet) weaponDims(names ...string) []string {
	all := m.dims(names...)
	out := all[:0]
	for _, d := range all {
		if d == models.WorldWeapon {
			continue
		}
		out = append(out, d)
	}
	return out
}

// hasDim reports whether any of the names carries a value for dim.
func (m *metricSet) hasDim(dim string, names ...string) bool {
	for _, n := range names {
		for k := range m.vals[n] {
			if k.dim == dim {
				return true
			}
		}
	}
	return false
}

// statRows is a two-column "Stat | Value" table body for a list of names,
// each shown in its catalog title with its own format. A metric with no
// stored value, or one the catalog lacks, shows the dash: every name gets its row.
func (m *metricSet) statRows(subject string, names ...string) [][]string {
	rows := make([][]string, 0, len(names))
	for _, n := range names {
		rows = append(rows, mdRow(m.title(n), m.cell(n, subject, "")))
	}
	return rows
}

// rankIndexes returns the indexes 0..n-1 ordered by the keys, the first key
// primary. A row with no number sorts after the rows that have one; ties keep
// their input order.
func rankIndexes(n int, keys []rankKey) []int {
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(x, y int) bool {
		a, b := idx[x], idx[y]
		for _, k := range keys {
			if k.str != nil {
				as, bs := k.str(a), k.str(b)
				if as == bs {
					continue
				}
				if k.desc {
					return as > bs
				}
				return as < bs
			}
			av, aok := k.num(a)
			bv, bok := k.num(b)
			if !aok || !bok {
				if aok == bok {
					continue
				}
				return aok // a value sorts before a missing one
			}
			if av == bv {
				continue
			}
			if k.desc {
				return av > bv
			}
			return av < bv
		}
		return false
	})
	return idx
}

// rankKey is one ordering key: a number per row (num, ok=false when missing)
// or a string per row (str); desc flips the direction.
type rankKey struct {
	desc bool
	num  func(i int) (float64, bool)
	str  func(i int) string
}

// fmtInt is a plain integer for a table count cell.
func fmtInt(n int) string { return strconv.Itoa(n) }
