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

// PositionRow is one validated record of a positions source.
type PositionRow struct {
	MatchID int64
	Round   int
	X, Y    float64
	Z       *float64
	Subject string
	Weight  float64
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

// positionsRequired are the columns every positions statement returns.
var positionsRequired = []string{"match_id", "round", "x", "y", "subject_key"}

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
		if slices.Contains(userScopeBinds, ":"+p) {
			return Gate{}, gateErr(0, "param %s is a bind the view's scope supplies; pick another name", p), nil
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
	for _, p := range params {
		allowed[":"+p] = true
	}
	for _, b := range st.Binds {
		if allowed[b] {
			continue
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
// :match_id), and every other bind is the param of that name. A param must be text, a number or
// a flag.
func userArgs(g Gate, sc UserScope, matchID int64, matchIDs []int64, params map[string]any) ([]any, error) {
	seen := map[string]bool{}
	var args []any
	for _, b := range g.Binds {
		if seen[b] {
			continue
		}
		seen[b] = true
		if slices.Contains(userScopeBinds, b) {
			args = append(args, sql.Named(strings.TrimPrefix(b, ":"), sc.value(b, matchID, matchIDs)))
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

// positionsExpanded gates a positions statement and returns its run form: the user gate, and a
// run with no rows that reads the column names back (a missing required column refuses on save).
func positionsExpanded(ctx context.Context, st *store.Store, expr string, sc UserScope, matchIDs []int64, params map[string]any) (Gate, *GateError, error) {
	g, perr, err := GateUserSQL(expr, paramNames(params), sc, true)
	if err != nil || perr != nil {
		return Gate{}, perr, err
	}
	args, err := userArgs(g, sc, 0, matchIDs, params)
	if err != nil {
		return Gate{}, gateErr(0, "%s", err.Error()), nil
	}
	res, err := st.QueryMetric(ctx, g.Expanded, args)
	if err != nil {
		return Gate{}, nil, err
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
		return Gate{}, gateErr(0, "a positions statement must return the columns %s (missing: %s)",
			strings.Join(positionsRequired, ", "), strings.Join(missing, ", ")), nil
	}
	return g, nil, nil
}

// CheckPositionsSave gates a positions statement in its scope with the params it will run under.
func CheckPositionsSave(ctx context.Context, st *store.Store, expr string, sc UserScope, matchIDs []int64, params map[string]any) (*GateError, error) {
	_, perr, err := positionsExpanded(ctx, st, expr, sc, matchIDs, params)
	return perr, err
}

// CheckUserZones gates a zones statement in its scope with the params it will run under.
func CheckUserZones(expr string, sc UserScope, params map[string]any) (*GateError, error) {
	_, perr, err := GateUserSQL(expr, paramNames(params), sc, false)
	return perr, err
}

// RunPositions runs a positions statement over a scope's match set and validates every row. A
// statement that binds :match_id runs once per match of the set; one that does not runs once
// over the scope's binds, and its rows are kept only for the matches in the set (the row's own
// match_id is the test). Rows with a NULL x or y are not plotted and are dropped; a non-finite
// or negative weight, or a non-numeric coordinate, refuses the run.
func RunPositions(ctx context.Context, st *store.Store, expr string, sc UserScope, matchIDs []int64, params map[string]any) ([]PositionRow, error) {
	g, perr, err := positionsExpanded(ctx, st, expr, sc, matchIDs, params)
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
		args, err := userArgs(g, sc, id, matchIDs, params)
		if err != nil {
			return nil, err
		}
		res, err := st.QueryMetric(ctx, g.Expanded, args)
		if err != nil {
			return nil, err
		}
		rows, err := positionRows(res, want)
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
func RunUserZones(ctx context.Context, st *store.Store, expr string, sc UserScope, matchIDs []int64, params map[string]any) ([]store.RawMetricRow, error) {
	g, perr, err := GateUserSQL(expr, paramNames(params), sc, false)
	if err != nil {
		return nil, err
	}
	if perr != nil {
		return nil, errors.New(perr.Message)
	}
	args, err := userArgs(g, sc, sc.MatchID, matchIDs, params)
	if err != nil {
		return nil, err
	}
	res, err := st.QueryMetric(ctx, g.Expanded, args)
	if err != nil {
		return nil, err
	}
	return rawResultRows(res)
}

// positionRows validates one result: the record the positions shape names, dropping rows with no
// plotted position and rows outside the match set.
func positionRows(res store.ROResult, want map[int64]bool) ([]PositionRow, error) {
	idx := map[string]int{}
	for i, c := range res.Columns {
		idx[c] = i
	}
	zc, hasZ := idx["z"]
	wc, hasW := idx["weight"]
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
