package metrics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// A user kind's SQL is a raw statement over fact tables, written by a component and passed
// in its configuration. It is never stored and runs when viewed. Its binds are :match_id
// (the match being viewed) and the named params the component supplies with it; a metric()
// reference is refused. A heatmap statement returns the positions shape: match_id, round,
// x, y and subject_key required (subject_key may be NULL, which is the empty subject), z and
// weight optional. It plots records; it is not a statistic.

// PositionRow is one validated record of a positions source.
type PositionRow struct {
	MatchID int64
	Round   int
	X, Y    float64
	Z       *float64
	Subject string
	Weight  float64
}

// positionsRequired are the columns every positions statement returns.
var positionsRequired = []string{"match_id", "round", "x", "y", "subject_key"}

// positionsBind is the bind a user statement always has: the match being viewed.
const positionsBind = ":match_id"

// userParamRe is the shape of a param name a component supplies (a SQL bind without its colon).
var userParamRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// GateUserSQL gates a component's statement: the table gate (store.AnalyzeMetricSQL) over the
// macro-expanded statement, the bind rule (:match_id, or a declared param), and no metric()
// reference. The returned Gate's Expanded is the statement to run.
func GateUserSQL(expr string, params []string) (Gate, *GateError, error) {
	for _, p := range params {
		if !userParamRe.MatchString(p) {
			return Gate{}, gateErr(0, "a param's name is lower-case letters, digits and _, starting with a letter (not %q)", p), nil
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
	allowed := map[string]bool{positionsBind: true}
	for _, p := range params {
		allowed[":"+p] = true
	}
	for _, b := range st.Binds {
		if !allowed[b] {
			return Gate{}, gateErr(0, "bind %s isn't available here (the binds are :match_id and the params the component supplies)", b), nil
		}
	}
	if len(st.Refs) > 0 {
		return Gate{}, gateErr(st.Refs[0].Pos, "a user statement can't use metric(); it reads facts"), nil
	}
	return Gate{Touched: st.Touched, Binds: st.Binds, Expanded: expanded}, nil, nil
}

// userArgs supplies a gated statement's binds: :match_id is the match, and every other bind
// is the param of that name. A param must be text, a number or a flag.
func userArgs(g Gate, matchID int64, params map[string]any) ([]any, error) {
	seen := map[string]bool{}
	var args []any
	for _, b := range g.Binds {
		if seen[b] {
			continue
		}
		seen[b] = true
		if b == positionsBind {
			args = append(args, sql.Named("match_id", matchID))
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
func positionsExpanded(ctx context.Context, st *store.Store, expr string, params map[string]any) (Gate, *GateError, error) {
	g, perr, err := GateUserSQL(expr, paramNames(params))
	if err != nil || perr != nil {
		return Gate{}, perr, err
	}
	args, err := userArgs(g, 0, params)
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

// CheckPositionsSave gates a positions statement with the params it will run under.
func CheckPositionsSave(ctx context.Context, st *store.Store, expr string, params map[string]any) (*GateError, error) {
	_, perr, err := positionsExpanded(ctx, st, expr, params)
	return perr, err
}

// CheckUserZones gates a zones statement with the params it will run under.
func CheckUserZones(expr string, params map[string]any) (*GateError, error) {
	_, perr, err := GateUserSQL(expr, paramNames(params))
	return perr, err
}

// RunPositions runs a positions statement over a match set and validates every row. A
// statement that binds :match_id runs once per match; one that does not runs once and its rows
// are kept only for the matches in the set. Rows with a NULL x or y are not plotted and are
// dropped; a non-finite or negative weight, or a non-numeric coordinate, refuses the run.
func RunPositions(ctx context.Context, st *store.Store, expr string, matchIDs []int64, params map[string]any) ([]PositionRow, error) {
	g, perr, err := positionsExpanded(ctx, st, expr, params)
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
	perMatch := false
	for _, b := range g.Binds {
		if b == positionsBind {
			perMatch = true
		}
	}
	ids := []int64{0}
	if perMatch {
		ids = matchIDs
	}
	var out []PositionRow
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		args, err := userArgs(g, id, params)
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

// RunUserZones runs a zones statement for one match and returns its rows as a metric's rows
// (subject_key, dim, value), validated the way a metric run validates them.
func RunUserZones(ctx context.Context, st *store.Store, expr string, matchID int64, params map[string]any) ([]store.RawMetricRow, error) {
	g, perr, err := GateUserSQL(expr, paramNames(params))
	if err != nil {
		return nil, err
	}
	if perr != nil {
		return nil, errors.New(perr.Message)
	}
	args, err := userArgs(g, matchID, params)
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
