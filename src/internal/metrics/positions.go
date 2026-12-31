package metrics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// A user heatmap source is a raw SQL statement over fact tables that returns the
// positions shape: match_id, round, x, y and subject_key required (subject_key may
// be NULL, which is the empty subject), z and weight optional. It passes the same
// metric gate as a metric, but its only bind is :match_id, and it is run when
// viewed, never stored. It plots records; it is not a statistic.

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

// positionsBind is the one bind a positions statement may use.
const positionsBind = ":match_id"

// positionsExpanded gates a positions statement and returns its expanded run form:
// the metric gate, the :match_id-only bind rule, and a run with no rows that reads
// the column names back (a missing required column refuses on save).
func positionsExpanded(ctx context.Context, st *store.Store, expr string) (string, *GateError, error) {
	g, perr, err := CheckRawSave(st, expr)
	if err != nil || perr != nil {
		return "", perr, err
	}
	for _, b := range g.Binds {
		if b != positionsBind {
			return "", gateErr(0, "a positions statement may bind only :match_id, not %s", b), nil
		}
	}
	q := strings.TrimRight(strings.TrimSpace(g.Expanded), "; \t\r\n")
	var args []any
	if len(g.Binds) > 0 {
		args = append(args, sql.Named("match_id", int64(0)))
	}
	res, err := st.QueryMetric(ctx, q, args)
	if err != nil {
		return "", nil, err
	}
	idx := map[string]bool{}
	for _, c := range res.Columns {
		idx[c] = true
	}
	var missing []string
	for _, c := range positionsRequired {
		if !idx[c] {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return "", gateErr(0, "a positions statement must return the columns %s (missing: %s)",
			strings.Join(positionsRequired, ", "), strings.Join(missing, ", ")), nil
	}
	return q, nil, nil
}

// CheckPositionsSave gates a positions statement for a save or the editor's live check.
func CheckPositionsSave(ctx context.Context, st *store.Store, expr string) (*GateError, error) {
	_, perr, err := positionsExpanded(ctx, st, expr)
	return perr, err
}

// RunPositions runs a positions statement over a match set and validates every row.
// A statement that binds :match_id runs once per match; one that does not runs once and
// its rows are kept only for the matches in the set. Rows with a NULL x or y are not
// plotted and are dropped; a non-finite or negative weight, or a non-numeric
// coordinate, refuses the run.
func RunPositions(ctx context.Context, st *store.Store, expr string, matchIDs []int64) ([]PositionRow, error) {
	q, perr, err := positionsExpanded(ctx, st, expr)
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
	// A statement that binds :match_id is run per match; otherwise one run serves the set.
	runs := [][]any{nil}
	if strings.Contains(q, positionsBind) {
		runs = runs[:0]
		for _, id := range matchIDs {
			runs = append(runs, []any{sql.Named("match_id", id)})
		}
	}
	var out []PositionRow
	for _, args := range runs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		res, err := st.QueryMetric(ctx, q, args)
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

// positionRows validates one result: the record the positions shape names, dropping
// rows with no plotted position and rows outside the match set.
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
