package metrics

import (
	"errors"
	"fmt"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// withTable returns the sorted, distinct set of tables plus table.
func withTable(tables []string, table string) []string {
	set := map[string]bool{table: true}
	for _, t := range tables {
		set[t] = true
	}
	out := make([]string, 0, len(set))
	for t := range set {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// The metric gate — THE one validation every metric statement passes
// serving the Builder's live check, save
// and the sweep. Every expression is one raw SQL statement; the gate:
//
//  1. one statement, read-only (SELECT or WITH lead), no write verb, so
//     no CREATE and no CREATE VIEW — the console's ValidateReadOnlySQL;
//  2. every table read resolves to the metric-readable allowlist
//     (store.AnalyzeMetricSQL), through comma joins, CTEs, subqueries and
//     quoted names; an unresolvable read refuses, it is never skipped;
//  3. the reserved binds are the only binds, and the run supplies each
//     one the statement uses;
//  4. the touched set (the physical tables read) is derived and returned.
//
// A refusal is a *GateError (the ExprError contract), positioned at the
// offending token where the gate knows one.

// reservedBinds are the only bind names an author statement may use; the
// engine supplies each one when the metric runs (GateSQL's supplied set).
// The live-only binds (:window, :map, :side, :baseline) are reserved names too,
// but only a live read (the profile read gate, GrainLive) supplies them; a stored save gates against
// allRawBinds, which excludes them. :map_name is the map-scope bind (one unit
// per official map); it is distinct from the live :map.
var reservedBinds = map[string]bool{
	":match_id": true, ":steam_id": true, ":round": true, ":map_name": true,
	":window": true, ":map": true, ":side": true, ":baseline": true,
}

// GateError is a gate refusal: a user-facing message plus the byte offset
// it points at (0 = the statement as a whole).
type GateError struct {
	Message string
	Pos     int
}

func (e *GateError) Error() string { return e.Message }

// gateErr builds a positioned refusal.
func gateErr(pos int, format string, args ...any) *GateError {
	return &GateError{Message: fmt.Sprintf(format, args...), Pos: pos}
}

// Gate is what an accepted statement yields.
type Gate struct {
	// Touched is the physical tables read: lower-case, sorted, distinct.
	// Empty (non-nil) when the statement reads none.
	Touched []string
	// Refs is every metric('…') reference in textual order (Pos is the
	// quoted literal's offset).
	Refs []store.MetricSQLRef
	// Binds is every reserved bind the statement uses, in textual order.
	Binds []string
	// Expanded is the statement with its macros expanded (store.ExpandMetricMacros): the plain
	// SQL the gate read and the one every run executes. Set by CheckRawSave.
	Expanded string
}

// RefLookup reports whether a metric with this name exists (any origin). A lookup may refuse a
// reference with its own *GateError (its message is used verbatim, positioned at the reference).
type RefLookup func(name string) (bool, error)

// GateSQL gates one statement. supplied names the binds the engine
// provides for this run (a subset of the reserved binds). Returns
// (*GateError, nil) for a refusal and (nil, err) for a lookup failure.
//
// Bind rule: a statement may carry only the reserved binds (:match_id,
// :steam_id, :round, :window, :map, :side, :baseline). Positional `?` and any other name are refused,
// and a reserved bind the engine does not supply is refused.
func GateSQL(sql string, exists RefLookup, supplied map[string]bool) (Gate, *GateError, error) {
	st, gerr := store.AnalyzeMetricSQL(sql, nil)
	if gerr != nil {
		return Gate{}, &GateError{Message: gerr.Message, Pos: gerr.Pos}, nil
	}
	for _, b := range st.Binds {
		if !reservedBinds[b] {
			return Gate{}, gateErr(0, "bind %s isn't available in a metric (the bind names are :match_id, :steam_id, :round, :map_name, :window, :map, :side and :baseline)", b), nil
		}
		if !supplied[b] {
			return Gate{}, gateErr(0, "bind %s isn't supplied by this metric's run", b), nil
		}
	}
	g := Gate{Touched: st.Touched, Binds: st.Binds}
	for _, r := range st.Refs {
		ok, err := exists(r.Name)
		var ge *GateError
		if errors.As(err, &ge) {
			// A lookup that refuses the reference with its own message (the bundle lookup).
			return Gate{}, gateErr(r.Pos, "%s", ge.Message), nil
		}
		if err != nil {
			return Gate{}, nil, err
		}
		if !ok {
			return Gate{}, gateErr(r.Pos, "unknown metric reference %q: no metric has that name; save that metric first", r.Name), nil
		}
		g.Refs = append(g.Refs, r)
	}
	if len(g.Refs) > 0 {
		// A metric() reference reads stored values (its rewrite in RunRaw
		// reads metric_values), so the statement's touched set holds that
		// table. Only freshness uses it: the author still cannot read the
		// table, and the allowlist keeps metric_values denied.
		// DATA-BOUNDARY-EXCEPTION-2 — the save gate's expression compiler reads metric_values itself, under the alias it generated for an already-resolved metric('…') reference; any other alias (or no alias set) refuses like every denied table; declared in PRODUCT.md Constitution·Power surfaces.
		g.Touched = withTable(g.Touched, "metric_values")
	}
	return g, nil, nil
}
