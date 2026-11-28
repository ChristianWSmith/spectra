package metrics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// maxLiveRefDepth bounds how far a live statement's metric() references nest.
const maxLiveRefDepth = 8

// The live-only binds. A filtered scope (window, map, side, mode, baseline) is
// never stored per filter combination: a metric that uses one of these binds is
// evaluated live on the read-only connection by RunLive, and is refused at
// save (allRawBinds excludes them). The grammar of each value is in scope.go.
const (
	liveBindWindow   = ":window"
	liveBindMap      = ":map"
	liveBindSide     = ":side"
	liveBindMode     = ":mode"
	liveBindBaseline = ":baseline"
)

// LiveScope is the scope of one live run. SteamID and MatchID are optional
// (empty / zero means the bind is not supplied). Window, Map, Side, Mode and
// Baseline are always supplied, so each must be set: RunLive refuses a window
// or baseline outside the grammar in scope.go and never invents a default.
//
// Map 'all' means no map filter. RunLive passes the raw string and never
// invents a filter: the statement author decides what 'all' means, for
// example WHERE :map = 'all' OR map = :map.
type LiveScope struct {
	SteamID  string
	MatchID  int64
	Window   string
	Map      string
	Side     string
	Mode     string
	Baseline string
}

// RunLive evaluates one raw statement live for scope and returns its rows.
// It gates the statement with exactly the binds the scope supplies, runs it
// on the read-only metric connection, and parses the reserved columns. It
// never writes metric_values.
func RunLive(ctx context.Context, st *store.Store, expr string, scope LiveScope) ([]store.RawMetricRow, error) {
	if err := checkLiveScopeBinds(scope); err != nil {
		return nil, err
	}
	expanded, err := expandLiveRefs(ctx, st, expr, scope, 0, map[string]bool{})
	if err != nil {
		return nil, err
	}
	// The final statement is gated again, so every table, bind and shape
	// rule applies to the SQL that actually runs.
	g, perr, err := GateSQL(expanded, rawExists(st), liveSupplied(scope))
	if err != nil {
		return nil, err
	}
	if perr != nil {
		return nil, errors.New(perr.Message)
	}
	if len(g.Refs) > 0 {
		return nil, errors.New("a live metric can't use this metric() reference")
	}
	args := make([]any, 0, len(g.Binds))
	for _, b := range g.Binds {
		switch b {
		case rawBindSteam:
			args = append(args, sql.Named("steam_id", scope.SteamID))
		case rawBindMatch:
			args = append(args, sql.Named("match_id", scope.MatchID))
		case liveBindWindow:
			args = append(args, sql.Named("window", scope.Window))
		case liveBindMap:
			args = append(args, sql.Named("map", scope.Map))
		case liveBindSide:
			args = append(args, sql.Named("side", scope.Side))
		case liveBindMode:
			args = append(args, sql.Named("mode", scope.Mode))
		case liveBindBaseline:
			args = append(args, sql.Named("baseline", scope.Baseline))
		}
	}
	res, err := st.QueryMetric(ctx, expanded, args)
	if err != nil {
		return nil, err
	}
	return rawResultRows(res)
}

// liveSupplied is the bind set a live scope supplies.
func liveSupplied(scope LiveScope) map[string]bool {
	supplied := map[string]bool{
		liveBindWindow:   true,
		liveBindMap:      true,
		liveBindSide:     true,
		liveBindMode:     true,
		liveBindBaseline: true,
	}
	if scope.SteamID != "" {
		supplied[rawBindSteam] = true
	}
	if scope.MatchID > 0 {
		supplied[rawBindMatch] = true
	}
	return supplied
}

// expandLiveRefs returns expr with every metric('name') reference replaced by
// the referenced metric's run SQL (metrics.run_expr) wrapped as a derived
// table: `metric('x')` becomes `(<run_expr of x>)`. The nested references of
// that SQL expand the same way, with the same scope and so the same binds.
// Nothing is read from metric_values. seen holds the names on the current
// path (a cycle is refused) and depth bounds the nesting.
//
// Only a plain FROM or JOIN source expands; a metric() call anywhere else
// (a select item, an expression, a comma join) is refused, since the derived
// table would not stand there.
func expandLiveRefs(ctx context.Context, st *store.Store, expr string, scope LiveScope, depth int, seen map[string]bool) (string, error) {
	if depth > maxLiveRefDepth {
		return "", errors.New("metric() nesting is too deep")
	}
	g, perr, err := GateSQL(expr, rawExists(st), liveSupplied(scope))
	if err != nil {
		return "", err
	}
	if perr != nil {
		return "", errors.New(perr.Message)
	}
	out := expr
	// Last reference first, so the earlier byte offsets stay valid.
	for i := len(g.Refs) - 1; i >= 0; i-- {
		r := g.Refs[i]
		if seen[r.Name] {
			return "", fmt.Errorf("a metric can't reference itself: %s", r.Name)
		}
		if err := checkLiveRefPosition(expr, r); err != nil {
			return "", err
		}
		m, err := st.GetMetricByName(r.Name)
		if err != nil {
			return "", fmt.Errorf("couldn't load metric %q: %w", r.Name, err)
		}
		if strings.TrimSpace(m.RunExpr) == "" {
			return "", fmt.Errorf("metric %q has no run form to expand", r.Name)
		}
		next := make(map[string]bool, len(seen)+1)
		for k := range seen {
			next[k] = true
		}
		next[r.Name] = true
		inner, err := expandLiveRefs(ctx, st, m.RunExpr, scope, depth+1, next)
		if err != nil {
			return "", err
		}
		out = out[:r.Start] + "(" + inner + ")" + out[r.End:]
	}
	return out, nil
}

// checkLiveRefPosition refuses a metric() reference that is not a plain FROM
// or JOIN source: the derived table only stands in those positions.
func checkLiveRefPosition(expr string, r store.MetricSQLRef) error {
	before := strings.TrimRight(expr[:r.Start], " \t\r\n")
	refuse := fmt.Errorf("metric(%q) can only expand as a FROM or JOIN source on a live run", r.Name)
	if strings.HasSuffix(before, ",") {
		return refuse
	}
	i := len(before)
	for i > 0 && isWordByte(before[i-1]) {
		i--
	}
	switch strings.ToLower(before[i:]) {
	case "join":
		return nil
	case "from":
		// `a IS DISTINCT FROM metric(…)` compares values; it is not a source.
		prev := strings.TrimRight(before[:i], " \t\r\n")
		j := len(prev)
		for j > 0 && isWordByte(prev[j-1]) {
			j--
		}
		if strings.EqualFold(prev[j:], "distinct") {
			return refuse
		}
		return nil
	}
	return refuse
}

// isWordByte reports whether b can be part of an SQL keyword or name.
func isWordByte(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}
