package metrics

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// Metrics are raw SQL.
// Every expr is one SELECT or WITH statement. It is gated by GateSQL (the one
// gate), run on the read-only metric connection with the reserved binds its
// scope supplies, and must return the reserved columns subject_key, dim and
// value (ruling 22). Every other column is stored as opaque JSON. A NULL
// value is stored as NULL (ruling 23).

// rawBindMatch, rawBindSteam, rawBindRound name the reserved binds.
const (
	rawBindMatch = ":match_id"
	rawBindSteam = ":steam_id"
	rawBindRound = ":round"
)

// allRawBinds is what a save gates against: every stored-scope bind is
// nameable, and the shape rule below decides which combinations may run. The
// live-only scope binds (:window, :map, :side, :baseline) are left out,
// so CheckRawSave refuses a statement that uses one: a stored row is not keyed
// by them. Making them storable is a later change.
var allRawBinds = map[string]bool{rawBindMatch: true, rawBindSteam: true, rawBindRound: true}

// The live-scope binds (LAZY-METRICS-PLAN phase 4). A profile statement that
// binds them is a live-scope metric: it is computed on read, one unit per
// (player, window, map, side, baseline), and it is never swept. Only the
// engine's own gate accepts them (engineRawBinds); a save does not (allRawBinds
// stays as it was), so no user metric can become a live-scope metric.
const (
	rawBindWindow   = ":window"
	rawBindMap      = ":map"
	rawBindSide     = ":side"
	rawBindBaseline = ":baseline"
)

// engineRawBinds is what the engine's own paths gate against: the stored
// scope binds plus the live-scope binds. A live bind is accepted only by
// checkRawShape's live rule, and a run supplies it only for a live scope.
var engineRawBinds = map[string]bool{
	rawBindMatch: true, rawBindSteam: true, rawBindRound: true,
	rawBindWindow: true, rawBindMap: true, rawBindSide: true, rawBindBaseline: true,
}

// usesLiveBinds reports whether a statement binds any live-scope bind.
func usesLiveBinds(used map[string]bool) bool {
	return used[rawBindWindow] || used[rawBindMap] || used[rawBindSide] || used[rawBindBaseline]
}

// checkRawShape enforces the scope shapes a raw metric may take: none
// (library-wide), :match_id, :steam_id, or :match_id with :round (round
// grain), and for live scope, :steam_id with the live binds and no match or
// round. Anything else cannot be stored under a scope.
func checkRawShape(binds []string) error {
	used := map[string]bool{}
	for _, b := range binds {
		used[b] = true
	}
	switch {
	case usesLiveBinds(used) && (!used[rawBindSteam] || used[rawBindMatch] || used[rawBindRound]):
		return errors.New("a live metric reads :steam_id with its window binds, and can't also bind :match_id or :round")
	case used[rawBindSteam] && (used[rawBindMatch] || used[rawBindRound]):
		return errors.New("a metric that reads :steam_id is career-scoped and can't also bind :match_id or :round")
	case used[rawBindRound] && !used[rawBindMatch]:
		return errors.New(":round needs :match_id (a round is one round of one match)")
	}
	return nil
}

// rawSuppliedFor is what a run with this scope supplies: the binds it
// carries. A bind outside this set is refused by GateSQL, never NULL. A live
// bind is supplied by its scope value.
func rawSuppliedFor(scope store.RawScope) map[string]bool {
	supplied := map[string]bool{}
	switch {
	case scope.SteamID != "":
		supplied[rawBindSteam] = true
	case scope.Round > 0:
		supplied[rawBindMatch] = true
		supplied[rawBindRound] = true
	case scope.MatchID > 0:
		supplied[rawBindMatch] = true
	}
	// A live bind is supplied when the scope carries its value. A statement
	// reads only the live binds it names, and a unit carries only those.
	if scope.Window != "" {
		supplied[rawBindWindow] = true
	}
	if scope.Map != "" {
		supplied[rawBindMap] = true
	}
	if scope.Side != "" {
		supplied[rawBindSide] = true
	}
	if scope.Baseline != "" {
		supplied[rawBindBaseline] = true
	}
	return supplied
}

// rawExists resolves a metric() reference against the stored catalog.
func rawExists(st *store.Store) RefLookup {
	return func(name string) (bool, error) {
		_, err := st.GetMetricByName(name)
		if err == nil {
			return true, nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
}

// CheckRawSave gates a raw statement at save and at the Builder's live
// check: the gate's statement rules, the scope shape, and every metric()
// reference resolving to an existing metric. It returns the gate result
// (touched tables, binds and references) on success. The cycle check needs
// the saved metric's own name, so the save path runs it separately.
func CheckRawSave(st *store.Store, expr string) (Gate, *GateError, error) {
	// The macros expand first: the gate reads the statement that will run, so a macro can
	// add nothing the gate would not check. Positions in a gate error are offsets into the
	// expanded statement.
	expanded, err := store.ExpandMetricMacros(expr)
	if err != nil {
		return Gate{}, gateErr(0, "%s", err.Error()), nil
	}
	g, perr, err := GateSQL(expanded, rawExists(st), allRawBinds)
	if err != nil || perr != nil {
		return Gate{}, perr, err
	}
	g.Expanded = expanded
	if err := checkRawShape(g.Binds); err != nil {
		return Gate{}, gateErr(0, "%s", err.Error()), nil
	}
	return g, nil, nil
}

// RefNames returns the distinct metric names a gate result references, in
// textual order: the dependency edges a saved statement carries.
func RefNames(g Gate) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range g.Refs {
		if !seen[r.Name] {
			seen[r.Name] = true
			out = append(out, r.Name)
		}
	}
	return out
}

// rewriteRawRefs replaces every metric('name') construct in expr with the
// subquery that reads the stored value for the statement's scope (see
// store.MetricRefSQL). It works from the gate's byte spans, last first, so
// earlier offsets stay valid.
func rewriteRawRefs(expr string, g Gate, ruleVersion int) string {
	out := expr
	for i := len(g.Refs) - 1; i >= 0; i-- {
		r := g.Refs[i]
		out = out[:r.Start] + store.MetricRefSQL(r.Name, g.Binds, ruleVersion) + out[r.End:]
	}
	return out
}

// Validate gates an expression without a catalog (a plugin manifest is
// checked at install, before any metric row exists): the statement rules
// and the bind rule. A metric() reference is refused here because there is
// no catalog to resolve it against, so the install path never needs one.
func Validate(expr string) *GateError {
	g, perr, err := GateSQL(expr, func(string) (bool, error) { return false, nil }, allRawBinds)
	if err != nil {
		return gateErr(0, "%s", err.Error())
	}
	if perr != nil {
		return perr
	}
	if len(g.Refs) > 0 {
		return gateErr(g.Refs[0].Pos, "a plugin's metric() references can't be checked at install; read the tables directly")
	}
	return nil
}

// RawScopes enumerates the runs a raw statement needs for one sweep, from
// the engine's own fact tables: one library-wide run when no bind is used,
// one per ready match for :match_id, one per human player for :steam_id,
// and one per round for :match_id with :round.
func RawScopes(st *store.Store, binds []string) ([]store.RawScope, error) {
	used := map[string]bool{}
	for _, b := range binds {
		used[b] = true
	}
	// A live-scope metric has no swept units: its units are the windows a
	// read asks for, so it must not fall through to the library-wide unit.
	if usesLiveBinds(used) {
		return nil, nil
	}
	switch {
	case used[rawBindSteam]:
		ids, err := st.ReadyHumanSteamIDs()
		if err != nil {
			return nil, err
		}
		out := make([]store.RawScope, 0, len(ids))
		for _, id := range ids {
			out = append(out, store.RawScope{SteamID: id})
		}
		return out, nil
	case used[rawBindRound]:
		keys, err := st.ReadyRounds()
		if err != nil {
			return nil, err
		}
		out := make([]store.RawScope, 0, len(keys))
		for _, k := range keys {
			out = append(out, store.RawScope{MatchID: k.MatchID, Round: k.Round})
		}
		return out, nil
	case used[rawBindMatch]:
		ids, err := st.ReadyMatchIDs()
		if err != nil {
			return nil, err
		}
		out := make([]store.RawScope, 0, len(ids))
		for _, id := range ids {
			out = append(out, store.RawScope{MatchID: id})
		}
		return out, nil
	}
	return []store.RawScope{{}}, nil
}

// RunRaw executes one raw statement for one scope and replaces that scope's
// stored rows. The statement is re-gated with exactly the binds this scope
// supplies, so a bind it cannot supply is refused before anything runs. A
// cancelled ctx or any error writes nothing for this scope.
func RunRaw(ctx context.Context, st *store.Store, metricID int64, version, ruleVersion int, expr string, scope store.RawScope) error {
	supplied := rawSuppliedFor(scope)
	g, perr, err := GateSQL(expr, rawExists(st), supplied)
	if err != nil {
		return err
	}
	if perr != nil {
		return errors.New(perr.Message)
	}
	if err := checkRawShape(g.Binds); err != nil {
		return err
	}
	args := make([]any, 0, len(g.Binds))
	for _, b := range g.Binds {
		switch b {
		case rawBindMatch:
			args = append(args, sql.Named("match_id", scope.MatchID))
		case rawBindSteam:
			args = append(args, sql.Named("steam_id", scope.SteamID))
		case rawBindRound:
			args = append(args, sql.Named("round", int64(scope.Round)))
		case rawBindWindow:
			args = append(args, sql.Named("window", scope.Window))
		case rawBindMap:
			args = append(args, sql.Named("map", scope.Map))
		case rawBindSide:
			args = append(args, sql.Named("side", scope.Side))
		case rawBindBaseline:
			args = append(args, sql.Named("baseline", scope.Baseline))
		}
	}
	res, err := st.QueryMetric(ctx, rewriteRawRefs(expr, g, ruleVersion), args)
	if err != nil {
		return err
	}
	rows, err := rawResultRows(res)
	if err != nil {
		return err
	}
	return st.ReplaceRawMetricValues(metricID, version, ruleVersion, scope, rows)
}

// rawResultRows reads the reserved columns of a raw result by name and
// encodes everything else as opaque JSON.
func rawResultRows(res store.ROResult) ([]store.RawMetricRow, error) {
	idx := map[string]int{}
	for i, c := range res.Columns {
		idx[c] = i
	}
	var missing []string
	for _, c := range []string{"subject_key", "dim", "value"} {
		if _, ok := idx[c]; !ok {
			missing = append(missing, c)
		}
	}
	// The identity column: idkey (the metric definitions' name) or value_key. Optional.
	keyCol := ""
	for _, c := range []string{"value_key", "idkey"} {
		if _, ok := idx[c]; ok && keyCol == "" {
			keyCol = c
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("the statement must return the columns subject_key, dim and value (missing: %s)", strings.Join(missing, ", "))
	}
	seen := make(map[[2]string]bool, len(res.Rows))
	out := make([]store.RawMetricRow, 0, len(res.Rows))
	for n, r := range res.Rows {
		var row store.RawMetricRow
		row.SubjectKey = rawKeyText(r[idx["subject_key"]])
		row.Dim = rawKeyText(r[idx["dim"]])
		switch v := r[idx["value"]].(type) {
		case nil:
			// NULL stays NULL (ruling 23).
		case int64:
			x := float64(v)
			row.Value = &x
		case float64:
			row.Value = &v
		default:
			return nil, fmt.Errorf("row %d: value must be a number or NULL, not %T", n+1, v)
		}
		if keyCol != "" {
			row.ValueKey = rawKeyText(r[idx[keyCol]])
		}
		key := [2]string{row.SubjectKey, row.Dim}
		if seen[key] {
			return nil, fmt.Errorf("row %d repeats subject_key %q and dim %q; each subject and dim may appear once per run", n+1, row.SubjectKey, row.Dim)
		}
		seen[key] = true
		extra := map[string]any{}
		for c, i := range idx {
			if c == "subject_key" || c == "dim" || c == "value" {
				continue
			}
			extra[c] = r[i]
		}
		if len(extra) > 0 {
			b, err := json.Marshal(extra)
			if err != nil {
				return nil, fmt.Errorf("row %d: couldn't encode its extra columns: %w", n+1, err)
			}
			row.RowJSON = string(b)
		}
		out = append(out, row)
	}
	return out, nil
}

// rawKeyText is a key column's text: NULL is the empty key (” is the
// unpartitioned / match-subject key), other values are their text.
func rawKeyText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	}
	return fmt.Sprint(v)
}

// SweepUnits is the units one sweep recomputes for a raw metric: every unit
// its binds select (RawScopes), minus the units that already hold a fresh run
// record. A fresh unit keeps its rows and is not re-run (ruling 20: a run
// replaces only its own unit's rows). A gate or scope-read error means the
// metric cannot run at all, so the caller fails it as a whole.
func SweepUnits(st *store.Store, m models.MetricRow, ruleVersion int) ([]store.RawScope, error) {
	g, perr, err := GateSQL(m.RunExpr, rawExists(st), engineRawBinds)
	if err != nil {
		return nil, err
	}
	if perr != nil {
		return nil, errors.New(perr.Message)
	}
	// First gate pass for a raw row whose touched set is unknown (a plugin
	// upsert clears it): store the gate's set before the units are read.
	touched := store.StoredTouched(g.Touched, len(g.Refs) > 0)
	if len(m.Touched) == 0 {
		if err := st.SetMetricTouched(m.ID, touched); err != nil {
			return nil, err
		}
	}
	all, err := RawScopes(st, g.Binds)
	if err != nil {
		return nil, err
	}
	out := make([]store.RawScope, 0, len(all))
	for _, sc := range all {
		fresh, err := st.UnitFresh(m.ID, m.Version, touched, ruleVersion, sc)
		if err != nil {
			return nil, err
		}
		if !fresh {
			out = append(out, sc)
		}
	}
	return out, nil
}

// runRawMetric runs every stale unit of one raw metric in order (the
// sweep's compute step without its phase 1). Each unit commits on its own,
// so a failure partway keeps the units already committed and leaves the
// failed unit absent.
func runRawMetric(ctx context.Context, st *store.Store, m models.MetricRow, ruleVersion int) error {
	units, err := SweepUnits(st, m, ruleVersion)
	if err != nil {
		return err
	}
	for _, sc := range units {
		if err := RunRaw(ctx, st, m.ID, m.Version, ruleVersion, m.RunExpr, sc); err != nil {
			return err
		}
	}
	return nil
}
