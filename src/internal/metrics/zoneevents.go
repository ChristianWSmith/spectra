package metrics

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// ZoneEventRow is one validated event of a zones kind's events statement: the row a zone's
// list shows. Dim is the zone the event belongs to (the zones statement's dim spelling).
// Tick, Seq and the position are optional, as on a positions row: a row without them is listed
// without a replay link or a point.
type ZoneEventRow struct {
	MatchID int64
	Round   int
	Subject string
	Dim     string
	Tick    *int64
	Seq     *int64
	X, Y    *float64
}

// zoneEventsRequired are the columns every zones events statement returns.
var zoneEventsRequired = []string{"match_id", "round", "subject_key", "dim"}

// RunUserZoneEvents runs a zones kind's events statement once for its scope, with the view's
// filter binds, and returns the rows of the scope's matches. The statement reads the filter
// itself (the same binds as its zones statement), so the rows are the filtered events.
func RunUserZoneEvents(ctx context.Context, st *store.Store, expr string, sc UserScope, matchIDs []int64, params map[string]any, f UserFilter) ([]ZoneEventRow, error) {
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
	var missing []string
	have := map[string]bool{}
	for _, c := range res.Columns {
		have[c] = true
	}
	for _, c := range zoneEventsRequired {
		if !have[c] {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("a zones events statement must return the columns %s (missing: %s)",
			strings.Join(zoneEventsRequired, ", "), strings.Join(missing, ", "))
	}
	return zoneEventRows(res, matchIDs)
}

// zoneEventRows validates an events result: the required columns, the optional tick, seq and
// position, and the rows of the match set only.
func zoneEventRows(res store.ROResult, matchIDs []int64) ([]ZoneEventRow, error) {
	idx := map[string]int{}
	for i, c := range res.Columns {
		idx[c] = i
	}
	want := make(map[int64]bool, len(matchIDs))
	for _, id := range matchIDs {
		want[id] = true
	}
	out := make([]ZoneEventRow, 0, len(res.Rows))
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
		dim := rawKeyText(r[idx["dim"]])
		if dim == "" {
			return nil, fmt.Errorf("row %d: dim must name the zone", row)
		}
		if !want[matchID] {
			continue
		}
		e := ZoneEventRow{MatchID: matchID, Round: int(round), Dim: dim}
		if s := r[idx["subject_key"]]; s != nil {
			e.Subject = rawKeyText(s)
		}
		if c, has := idx["tick"]; has && r[c] != nil {
			t, ok := asInt(r[c])
			if !ok {
				return nil, fmt.Errorf("row %d: tick must be a whole number", row)
			}
			e.Tick = &t
		}
		if c, has := idx["seq"]; has && r[c] != nil {
			q, ok := asInt(r[c])
			if !ok {
				return nil, fmt.Errorf("row %d: seq must be a whole number", row)
			}
			e.Seq = &q
		}
		if c, has := idx["x"]; has && r[c] != nil {
			x, ok := asFloat(r[c])
			if !ok || !finite(x) {
				return nil, fmt.Errorf("row %d: x must be a finite number", row)
			}
			e.X = &x
		}
		if c, has := idx["y"]; has && r[c] != nil {
			y, ok := asFloat(r[c])
			if !ok || !finite(y) {
				return nil, fmt.Errorf("row %d: y must be a finite number", row)
			}
			e.Y = &y
		}
		out = append(out, e)
	}
	return out, nil
}

// ZoneEventsGate is the events statement's gate: the zones gate (the scope's binds, the filter
// binds, the params, no metric()), then the required columns are checked on the run.
func ZoneEventsGate(expr string, sc UserScope, params map[string]any) (*GateError, error) {
	_, perr, err := GateUserSQL(expr, paramNames(params), sc, false)
	return perr, err
}
