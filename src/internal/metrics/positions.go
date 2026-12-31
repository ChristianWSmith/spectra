package metrics

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// A user kind's SQL is a raw statement over fact tables, written by a component and passed
// in its configuration. It is never stored and runs when viewed. It runs in one scope: a
// match, a career (steam id, window, map, side) or a map. Its binds are the scope's own binds
// (the metric machinery's names, the same values the built-in reads of that scope supply) and
// the named params the component supplies with it; a metric() reference is refused. A heatmap
// statement returns the positions shape: match_id, round, x, y and subject_key required
// (subject_key may be NULL, which is the empty subject), z and weight optional. It plots
// records; it is not a statistic.

// PositionRow is one validated record of a positions source. Tick and Seq are the
// optional event columns: a row that names its event (the demo tick it happened at, and the
// event's seq in its match) can open the replay; a row without them is listed without a link.
type PositionRow struct {
	MatchID int64
	Round   int
	X, Y    float64
	Z       *float64
	Subject string
	Weight  float64
	Tick    *int64
	Seq     *int64
	// Cols is every column of the row by name, set only by RunPositionCols (the
	// built-in event lists read their event columns from it). Zero otherwise.
	Cols PositionCols
}

// PositionCols is one row's columns by name: the result's column index (shared by every row of the
// result) and the row's own values, read in place. A column the statement does not return reads as nil.
type PositionCols struct {
	idx  map[string]int
	vals []any
}

// Value is the named column's value (nil when the statement returns no such column, or the value is NULL).
func (c PositionCols) Value(name string) any {
	i, ok := c.idx[name]
	if !ok {
		return nil
	}
	return c.vals[i]
}

// UserScope is the scope a user statement runs in, named the way the built-in reads name
// theirs: a match (the view's match), a career (the profile scope: steam id, window, map and
// side, as ReadProfileScopeMatchIDs takes them) or a map (one official map name). Only the
// fields of its kind are read.
type UserScope struct {
	Kind    string `json:"kind"`
	MatchID int64  `json:"matchId"`
	SteamID string `json:"steamId"`
	Window  string `json:"window"`
	Map     string `json:"map"`
	Side    string `json:"side"`
}

// The scope kinds.
const (
	UserScopeMatch  = "match"
	UserScopeCareer = "career"
	UserScopeMap    = "map"
)

// positionsRequired are the columns every positions statement returns. The optional columns are
// z, weight (the raster's), and tick and seq (the event a row names, for the region drill's replay link).
var positionsRequired = []string{"match_id", "round", "x", "y", "subject_key"}

// userFilterBinds are the view's filter binds a zones statement may read (the zone view's round
// range, player, team and floor). The values are the view's own filter, passed by the read; a bind
// the filter does not set is NULL, so a statement tests it with IS NULL OR. A positions statement
// reads none of them: the raster applies the filter itself.
const (
	rawBindRoundFrom = ":round_from"
	rawBindRoundTo   = ":round_to"
	rawBindSteamID   = ":steam_id"
	rawBindSteamIDs  = ":steam_ids"
	rawBindSideRound = ":side_rounds"
	rawBindZMin      = ":z_min"
	rawBindZMax      = ":z_max"
	// rawBindIncludeUnknownZ is 1 when the view counts a sample with no usable Z inside a band
	// (the default floor), 0 otherwise. It only adds rows a band would drop.
	rawBindIncludeUnknownZ = ":include_unknown_z"
)

var userFilterBinds = []string{rawBindRoundFrom, rawBindRoundTo, rawBindSteamID, rawBindSteamIDs, rawBindSideRound, rawBindZMin, rawBindZMax, rawBindIncludeUnknownZ}

// userScopeBinds are the binds a scope can supply, the metric machinery's names (raw.go).
var userScopeBinds = []string{rawBindMatch, rawBindMatchIDs, rawBindSteam, rawBindWindow, rawBindMap, rawBindSide, rawBindMapName}

// rawBindMatchIDs is the scope's match set as a JSON array of match ids, the same set the
// built-in read of the scope pools. A statement reads it as
// match_id IN (SELECT value FROM json_each(:match_ids)).
const rawBindMatchIDs = ":match_ids"

// userParamRe is the shape of a param name a component supplies (a SQL bind without its colon).
var userParamRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// binds lists the scope binds a statement may read in this scope. A match scope binds
// :match_id; a career binds :steam_id, :window, :map and :side (the live binds of its profile
// scope); a map binds :map_name (the stored map unit's bind). :match_id is also offered to a
// positions statement in a career or map scope: it runs once per match of the scope. A zones
// statement runs once for its whole scope and never binds :match_id there.
func (sc UserScope) binds(positions bool) map[string]bool {
	out := map[string]bool{}
	switch sc.Kind {
	case UserScopeCareer:
		out[rawBindSteam] = true
		out[rawBindWindow] = true
		out[rawBindMap] = true
		out[rawBindSide] = true
	case UserScopeMap:
		out[rawBindMapName] = true
	default:
		out[rawBindMatch] = true
	}
	if positions {
		out[rawBindMatch] = true
	}
	out[rawBindMatchIDs] = true
	return out
}

// bindsText names the binds a scope offers a statement of the kind, for a refusal.
func (sc UserScope) bindsText(positions bool) string {
	names := make([]string, 0, 4)
	for b := range sc.binds(positions) {
		names = append(names, b)
	}
	sort.Strings(names)
	return fmt.Sprintf("a %s view binds %s", sc.Kind, strings.Join(names, ", "))
}

// value is the value of one scope bind: matchID is the match a per-match run reads (the match
// scope's own match is passed in as it).
func (sc UserScope) value(bind string, matchID int64, matchIDs []int64) any {
	switch bind {
	case rawBindMatch:
		return matchID
	case rawBindMatchIDs:
		b, _ := json.Marshal(matchIDs)
		return string(b)
	case rawBindSteam:
		return sc.SteamID
	case rawBindWindow:
		return sc.Window
	case rawBindMap, rawBindMapName:
		return sc.Map
	case rawBindSide:
		return sc.Side
	}
	return nil
}

// GateUserSQL gates a component's statement in a scope: the table gate (store.AnalyzeMetricSQL)
// over the macro-expanded statement, the bind rule (the scope's binds, or a declared param), and
// no metric() reference. A param may not take a scope bind's name. The returned Gate's Expanded
// is the statement to run.
func GateUserSQL(expr string, params []string, sc UserScope, positions bool) (Gate, *GateError, error) {
	for _, p := range params {
		if !userParamRe.MatchString(p) {
			return Gate{}, gateErr(0, "a param's name is lower-case letters, digits and _, starting with a letter (not %q)", p), nil
		}
		if slices.Contains(userScopeBinds, ":"+p) || slices.Contains(userFilterBinds, ":"+p) {
			return Gate{}, gateErr(0, "param %s is a bind the view supplies; pick another name", p), nil
		}
	}
	expanded, err := store.ExpandMetricMacros(expr)
	if err != nil {
		return Gate{}, gateErr(0, "%s", err.Error()), nil
	}
	st, gerr := store.AnalyzeMetricSQL(expanded, nil)
	if gerr != nil {
		return Gate{}, &GateError{Message: gerr.Message, Pos: gerr.Pos}, nil
	}
	allowed := sc.binds(positions)
	if !positions {
		for _, b := range userFilterBinds {
			allowed[b] = true
		}
	}
	for _, p := range params {
		allowed[":"+p] = true
	}
	for _, b := range st.Binds {
		if allowed[b] {
			continue
		}
		if slices.Contains(userFilterBinds, b) {
			return Gate{}, gateErr(0, "bind %s is a filter of a zones view; a positions statement is filtered by the raster", b), nil
		}
		if b == rawBindMatch {
			return Gate{}, gateErr(0, "bind :match_id isn't available to a zones kind in a %s view: a zones statement runs once for its whole scope, so select the scope's matches with :match_ids", sc.Kind), nil
		}
		if slices.Contains(userScopeBinds, b) {
			return Gate{}, gateErr(0, "bind %s isn't available in a %s view (%s)", b, sc.Kind, sc.bindsText(positions)), nil
		}
		return Gate{}, gateErr(0, "bind %s isn't available here (the binds are the scope's and the params the component supplies)", b), nil
	}
	if len(st.Refs) > 0 {
		return Gate{}, gateErr(st.Refs[0].Pos, "a user statement can't use metric(); it reads facts"), nil
	}
	return Gate{Touched: st.Touched, Binds: st.Binds, Expanded: expanded}, nil, nil
}

// userArgs supplies a gated statement's binds: a scope bind takes the scope's value (matchID for
// :match_id), a filter bind takes the view's filter value (filt; nil when the view does not set it),
// and every other bind is the param of that name. A param must be text, a number or a flag.
func userArgs(g Gate, sc UserScope, matchID int64, matchIDs []int64, params map[string]any, filt map[string]any) ([]any, error) {
	seen := map[string]bool{}
	var args []any
	own := sc.binds(true)
	for _, b := range g.Binds {
		if seen[b] {
			continue
		}
		seen[b] = true
		if own[b] && slices.Contains(userScopeBinds, b) {
			args = append(args, sql.Named(strings.TrimPrefix(b, ":"), sc.value(b, matchID, matchIDs)))
			continue
		}
		if slices.Contains(userFilterBinds, b) {
			args = append(args, sql.Named(strings.TrimPrefix(b, ":"), filt[b]))
			continue
		}
		name := strings.TrimPrefix(b, ":")
		v, ok := params[name]
		if !ok {
			return nil, fmt.Errorf("bind %s isn't supplied", b)
		}
		switch t := v.(type) {
		case nil, string, bool:
		case float64:
			if !finite(t) {
				return nil, fmt.Errorf("param %s must be a finite number", name)
			}
		default:
			return nil, fmt.Errorf("param %s must be text, a number or a flag", name)
		}
		args = append(args, sql.Named(name, v))
	}
	return args, nil
}

// paramNames lists a params map's names, sorted, for the gate.
func paramNames(params map[string]any) []string {
	out := make([]string, 0, len(params))
	for k := range params {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// positionsExpanded gates a positions statement and returns its run form: the user gate, and the
// result of its run with the scope's binds (the run with no matches reads the column names back: a
// missing required column refuses on save). The result is the statement's own run when the statement
// does not bind :match_id, so a caller that runs it once per scope reuses it rather than running it twice.
func positionsExpanded(ctx context.Context, st *store.Store, expr string, sc UserScope, matchIDs []int64, params map[string]any) (Gate, store.ROResult, *GateError, error) {
	g, perr, err := GateUserSQL(expr, paramNames(params), sc, true)
	if err != nil || perr != nil {
		return Gate{}, store.ROResult{}, perr, err
	}
	args, err := userArgs(g, sc, 0, matchIDs, params, nil)
	if err != nil {
		return Gate{}, store.ROResult{}, gateErr(0, "%s", err.Error()), nil
	}
	res, err := st.QueryMetric(ctx, g.Expanded, args)
	if err != nil {
		return Gate{}, store.ROResult{}, nil, err
	}
	have := map[string]bool{}
	for _, c := range res.Columns {
		have[c] = true
	}
	var missing []string
	for _, c := range positionsRequired {
		if !have[c] {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return Gate{}, store.ROResult{}, gateErr(0, "a positions statement must return the columns %s (missing: %s)",
			strings.Join(positionsRequired, ", "), strings.Join(missing, ", ")), nil
	}
	return g, res, nil, nil
}

// CheckPositionsSave gates a positions statement in its scope with the params it will run under.
func CheckPositionsSave(ctx context.Context, st *store.Store, expr string, sc UserScope, matchIDs []int64, params map[string]any) (*GateError, error) {
	_, _, perr, err := positionsExpanded(ctx, st, expr, sc, matchIDs, params)
	return perr, err
}

// CheckUserZones gates a zones statement in its scope with the params it will run under.
func CheckUserZones(expr string, sc UserScope, params map[string]any) (*GateError, error) {
	_, perr, err := GateUserSQL(expr, paramNames(params), sc, false)
	return perr, err
}

// UserFilter is a zone view's filter as the filter binds of a zones statement take it. A nil field
// is NULL: the view does not set that filter, and the statement tests it with IS NULL OR.
// SideRounds is the player-rounds on the chosen side (the team filter at the round), nil when
// the view has no side filter.
type UserFilter struct {
	RoundFrom, RoundTo *int64
	SteamID            *string
	SteamIDs           []string
	SideRounds         []RoundPlayer
	ZMin, ZMax         *float64
	// IncludeUnknownZ admits a row with no usable Z when a band is set (the view's flag).
	IncludeUnknownZ bool
}

// RoundPlayer is one player's side in one round of one match.
type RoundPlayer struct {
	MatchID int64
	Round   int
	SteamID string
}

// binds is the filter as the statement's bind values: the list binds are JSON arrays of text (the
// match-id list's shape), and a side list is an array of [match_id, round, steam_id].
func (u UserFilter) binds() (map[string]any, error) {
	out := map[string]any{}
	if u.RoundFrom != nil {
		out[rawBindRoundFrom] = *u.RoundFrom
	}
	if u.RoundTo != nil {
		out[rawBindRoundTo] = *u.RoundTo
	}
	if u.SteamID != nil {
		out[rawBindSteamID] = *u.SteamID
	}
	if u.SteamIDs != nil {
		b, err := json.Marshal(u.SteamIDs)
		if err != nil {
			return nil, err
		}
		out[rawBindSteamIDs] = string(b)
	}
	if u.SideRounds != nil {
		triples := make([][]any, 0, len(u.SideRounds))
		for _, p := range u.SideRounds {
			triples = append(triples, []any{p.MatchID, p.Round, p.SteamID})
		}
		b, err := json.Marshal(triples)
		if err != nil {
			return nil, err
		}
		out[rawBindSideRound] = string(b)
	}
	if u.ZMin != nil {
		out[rawBindZMin] = *u.ZMin
	}
	if u.ZMax != nil {
		out[rawBindZMax] = *u.ZMax
	}
	out[rawBindIncludeUnknownZ] = int64(0)
	if u.IncludeUnknownZ {
		out[rawBindIncludeUnknownZ] = int64(1)
	}
	return out, nil
}

// RunPositions runs a positions statement over a scope's match set and validates every row. A
// statement that binds :match_id runs once per match of the set; one that does not runs once
// over the scope's binds, and its rows are kept only for the matches in the set (the row's own
// match_id is the test). Rows with a NULL x or y are not plotted and are dropped; a non-finite
// or negative weight, or a non-numeric coordinate, refuses the run.
func RunPositions(ctx context.Context, st *store.Store, expr string, sc UserScope, matchIDs []int64, params map[string]any) ([]PositionRow, error) {
	return runPositions(ctx, st, expr, sc, matchIDs, params, false)
}

// RunPositionCols is RunPositions with every column of each kept row carried in PositionRow.Cols.
func RunPositionCols(ctx context.Context, st *store.Store, expr string, sc UserScope, matchIDs []int64, params map[string]any) ([]PositionRow, error) {
	return runPositions(ctx, st, expr, sc, matchIDs, params, true)
}

func runPositions(ctx context.Context, st *store.Store, expr string, sc UserScope, matchIDs []int64, params map[string]any, keepCols bool) ([]PositionRow, error) {
	g, first, perr, err := positionsExpanded(ctx, st, expr, sc, matchIDs, params)
	if err != nil {
		return nil, err
	}
	if perr != nil {
		return nil, errors.New(perr.Message)
	}
	want := make(map[int64]bool, len(matchIDs))
	for _, id := range matchIDs {
		want[id] = true
	}
	perMatch := slices.Contains(g.Binds, rawBindMatch)
	ids := []int64{0}
	if perMatch {
		ids = matchIDs
	}
	var out []PositionRow
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// A statement that runs once per scope has its rows already: the gate's run used the same binds.
		res := first
		if perMatch {
			args, err := userArgs(g, sc, id, matchIDs, params, nil)
			if err != nil {
				return nil, err
			}
			if res, err = st.QueryMetric(ctx, g.Expanded, args); err != nil {
				return nil, err
			}
		}
		rows, err := positionRows(res, want, keepCols)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// RunUserZones runs a zones statement once for its scope and returns its rows as a metric's rows
// (subject_key, dim, value), validated the way a metric run validates them. The rows are the
// statement's own: a zones statement is never run per match, so nothing is summed or averaged.
func RunUserZones(ctx context.Context, st *store.Store, expr string, sc UserScope, matchIDs []int64, params map[string]any, f UserFilter) ([]store.RawMetricRow, error) {
	g, perr, err := GateUserSQL(expr, paramNames(params), sc, false)
	if err != nil {
		return nil, err
	}
	if perr != nil {
		return nil, errors.New(perr.Message)
	}
	filt, err := f.binds()
	if err != nil {
		return nil, err
	}
	args, err := userArgs(g, sc, sc.MatchID, matchIDs, params, filt)
	if err != nil {
		return nil, err
	}
	res, err := st.QueryMetric(ctx, g.Expanded, args)
	if err != nil {
		return nil, err
	}
	return rawResultRows(res)
}

// ZoneFilterBinds lists the view's filter binds (userFilterBinds) a zones statement reads, sorted,
// so the view offers only the filters the statement honours. It gates the statement's text alone:
// the scope and the params are the run's concern.
func ZoneFilterBinds(expr string) ([]string, *GateError, error) {
	expanded, err := store.ExpandMetricMacros(expr)
	if err != nil {
		return nil, gateErr(0, "%s", err.Error()), nil
	}
	st, gerr := store.AnalyzeMetricSQL(expanded, nil)
	if gerr != nil {
		return nil, &GateError{Message: gerr.Message, Pos: gerr.Pos}, nil
	}
	var out []string
	for _, b := range st.Binds {
		if slices.Contains(userFilterBinds, b) {
			out = append(out, b)
		}
	}
	sort.Strings(out)
	return out, nil, nil
}

// positionRows validates one result: the record the positions shape names, dropping rows with no
// plotted position and rows outside the match set.
func positionRows(res store.ROResult, want map[int64]bool, keepCols bool) ([]PositionRow, error) {
	idx := map[string]int{}
	for i, c := range res.Columns {
		idx[c] = i
	}
	zc, hasZ := idx["z"]
	wc, hasW := idx["weight"]
	tc, hasTick := idx["tick"]
	qc, hasSeq := idx["seq"]
	out := make([]PositionRow, 0, len(res.Rows))
	for n, r := range res.Rows {
		row := n + 1
		matchID, ok := asInt(r[idx["match_id"]])
		if !ok {
			return nil, fmt.Errorf("row %d: match_id must be a whole number", row)
		}
		round, ok := asInt(r[idx["round"]])
		if !ok {
			return nil, fmt.Errorf("row %d: round must be a whole number", row)
		}
		if r[idx["x"]] == nil || r[idx["y"]] == nil {
			continue
		}
		x, ok := asFloat(r[idx["x"]])
		if !ok || !finite(x) {
			return nil, fmt.Errorf("row %d: x must be a finite number", row)
		}
		y, ok := asFloat(r[idx["y"]])
		if !ok || !finite(y) {
			return nil, fmt.Errorf("row %d: y must be a finite number", row)
		}
		if !want[matchID] {
			continue
		}
		p := PositionRow{MatchID: matchID, Round: int(round), X: x, Y: y, Weight: 1}
		if s := r[idx["subject_key"]]; s != nil {
			p.Subject = rawKeyText(s)
		}
		if hasZ && r[zc] != nil {
			if z, ok := asFloat(r[zc]); ok && finite(z) {
				p.Z = &z
			}
		}
		if hasW && r[wc] != nil {
			w, ok := asFloat(r[wc])
			if !ok || !finite(w) || w < 0 {
				return nil, fmt.Errorf("row %d: weight must be a finite number, not negative", row)
			}
			p.Weight = w
		}
		if hasTick && r[tc] != nil {
			t, ok := asInt(r[tc])
			if !ok {
				return nil, fmt.Errorf("row %d: tick must be a whole number", row)
			}
			p.Tick = &t
		}
		if hasSeq && r[qc] != nil {
			q, ok := asInt(r[qc])
			if !ok {
				return nil, fmt.Errorf("row %d: seq must be a whole number", row)
			}
			p.Seq = &q
		}
		if keepCols {
			p.Cols = PositionCols{idx: idx, vals: r}
		}
		out = append(out, p)
	}
	return out, nil
}

func asInt(v any) (int64, bool) {
	switch t := v.(type) {
	case int64:
		return t, true
	case float64:
		if finite(t) && t == math.Trunc(t) {
			return int64(t), true
		}
	}
	return 0, false
}

func asFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case int64:
		return float64(t), true
	case float64:
		return t, true
	}
	return 0, false
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
