package metrics

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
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
	// rawBindMapName is the map-scope bind: a statement that reads it is
	// map-scoped, one unit per official map with ready matches (store scope_map).
	// It is distinct from the live-scope :map bind.
	rawBindMapName = ":map_name"
)

// allRawBinds is what a save gates against: every stored-scope bind is
// nameable, and the shape rule below decides which combinations may run. The
// live-only scope binds (:window, :map, :side, :baseline) are left out,
// so CheckRawSave refuses a statement that uses one: a stored row is not keyed
// by them. Making them storable is a later change.
var allRawBinds = map[string]bool{rawBindMatch: true, rawBindSteam: true, rawBindRound: true, rawBindMapName: true}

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
	rawBindMapName: true,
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
	case used[rawBindMapName] && (used[rawBindSteam] || used[rawBindMatch] || used[rawBindRound] || usesLiveBinds(used)):
		return errors.New("a map metric reads :map_name, is map-scoped, and can't also bind :steam_id, :match_id, :round or a live bind")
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
	case scope.Map != "":
		// A map unit carries no steam id, round or match: it supplies :map_name only.
		supplied[rawBindMapName] = true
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
	if scope.Map != "" && scope.SteamID != "" {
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

// CheckStatement is THE metric gate: every path that accepts a raw statement (a save, the
// Builder's live check, a plugin bundle, a plugin install or enable) runs it, so the four
// cannot disagree. The macros expand first: the gate reads the statement that will run, so a
// macro can add nothing the gate would not check. Then GateSQL (statement, binds, and every
// metric() reference through exists), then the scope shape. Positions in a gate error are
// offsets into the expanded statement. The returned Gate carries Expanded (the run form).
func CheckStatement(expr string, exists RefLookup) (Gate, *GateError, error) {
	expanded, err := store.ExpandMetricMacros(expr)
	if err != nil {
		return Gate{}, gateErr(0, "%s", err.Error()), nil
	}
	g, perr, err := GateSQL(expanded, exists, allRawBinds)
	if err != nil || perr != nil {
		return Gate{}, perr, err
	}
	g.Expanded = expanded
	if err := checkRawShape(g.Binds); err != nil {
		return Gate{}, gateErr(0, "%s", err.Error()), nil
	}
	return g, nil, nil
}

// BuiltinLookup resolves a metric() reference to a built-in metric only. A plugin installs on
// another machine, where the built-ins ship with the app, so a bundle may read them; a user
// metric does not travel with the plugin and is refused.
func BuiltinLookup(st *store.Store) RefLookup {
	return func(name string) (bool, error) {
		row, err := st.GetMetricByName(name)
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return row.Origin == "builtin", nil
	}
}

// CheckRawSave gates a statement against the stored catalog: a save and the Builder's live
// check call it. It is CheckStatement with the catalog as the reference lookup.
func CheckRawSave(st *store.Store, expr string) (Gate, *GateError, error) {
	return CheckStatement(expr, rawExists(st))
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

// maxRefBindUnits caps how many pending upstream units ONE statement
// binds (plan 9.1). Each bound unit adds a json_each arm, a
// NOT-exclusion and three or four scalar subqueries, and SQLite refuses
// a statement past its subquery-nesting limit (measured while building
// this: a dependent with a heavy base statement fails above roughly two
// hundred subqueries) and its expression depth. Beyond the cap the
// reference keeps the plain read: the statement's own fence (QueryMetric)
// resolves the unbound pending ops before it runs, so those units read
// from metric_values exactly as the unbound path does — the cap changes
// how much of the wait the binding removes, never which value is read.
const maxRefBindUnits = 16

// rewriteRawRefsBound replaces every metric('name') construct in expr
// with the subquery that reads the stored value for the statement's
// scope (see store.MetricRefSQL). It works from the gate's byte spans,
// last first, so earlier offsets stay valid. pending (plan 9.1) carries,
// per referenced metric name, the overlay units to bind: a name with
// pending rows takes the bound form (store.MetricRefSQLBound) and its
// JSON parameters ride back out beside the statement's own. A nil
// pending map (the sweep, the preview, the tests) is the plain unbound
// rewrite. The named parameters are one per reference occurrence and
// pending unit, so each appears exactly once in the text.
func rewriteRawRefsBound(expr string, g Gate, pending map[string][]store.RefBind) (string, []any, error) {
	out := expr
	var args []any
	budget := maxRefBindUnits
	// Last first, so earlier offsets stay valid. The occurrence index is
	// the ref's position in the gate's list — stable per statement — and
	// makes each JSON parameter name unique.
	for i := len(g.Refs) - 1; i >= 0; i-- {
		r := g.Refs[i]
		repl := store.MetricRefSQL(r.Name, g.Binds)
		if binds := pending[r.Name]; len(binds) > 0 && budget > 0 {
			if len(binds) > budget {
				binds = binds[:budget]
			}
			budget -= len(binds)
			s, named, err := store.MetricRefSQLBound(r.Name, g.Binds, binds, i)
			if err != nil {
				return "", nil, err
			}
			repl, args = s, append(named, args...)
		}
		out = out[:r.Start] + repl + out[r.End:]
	}
	return out, args, nil
}

// refBindsKey carries the read gate's collected upstream overlay rows
// into ComputeRaw (plan 9.1), the way unitStampKey carries the stamp:
// the run seam passes a context and nothing else.
type refBindsKey struct{}

// withRefBinds attaches the pending upstream units' overlay rows to ctx
// so the reference rewrite binds them.
func withRefBinds(ctx context.Context, pending map[string][]store.RefBind) context.Context {
	if len(pending) == 0 {
		return ctx
	}
	return context.WithValue(ctx, refBindsKey{}, pending)
}

// refBindsFrom reads the bound upstream units off ctx (nil when the read
// took none — the sweep, the preview and every unbound run keep the
// plain reference read).
func refBindsFrom(ctx context.Context) map[string][]store.RefBind {
	pending, _ := ctx.Value(refBindsKey{}).(map[string][]store.RefBind)
	return pending
}

// MetricNamePattern is the one rule for a metric's name. A plugin manifest, a user save and
// a built-in seed all pass it: names are column keys, so snake_case-like with a 64-char ceiling.
const MetricNamePattern = `^[a-z0-9][a-z0-9_-]{0,63}$`

var metricNameRe = regexp.MustCompile(MetricNamePattern)

// ValidMetricName reports whether name satisfies MetricNamePattern.
func ValidMetricName(name string) bool { return metricNameRe.MatchString(name) }

// BundleMetric is one metric of a plugin bundle, as the bundle gate reads it.
type BundleMetric struct {
	Name string
	Expr string
}

// BundleCheck is one bundled metric's gate result: the run form the store keeps (the expanded
// statement) and the metric names it reads (its dependency edges).
type BundleCheck struct {
	RunExpr string
	Deps    []string
}

// CheckBundle gates every metric of a plugin bundle with CheckStatement. A bundle is installed on
// its own, so a metric() reference resolves against the bundle's own metric names, or against
// the built-in metrics (builtin, see BuiltinLookup). Any other reference is refused with the
// message to include that metric in the bundle. Duplicate names and cycles among the bundled
// metrics are refused too. The result is in input order.
func CheckBundle(ms []BundleMetric, builtin RefLookup) ([]BundleCheck, error) {
	names := make(map[string]bool, len(ms))
	for _, m := range ms {
		if !ValidMetricName(m.Name) {
			return nil, fmt.Errorf("metric %q: name must match %s", m.Name, MetricNamePattern)
		}
		if names[m.Name] {
			return nil, fmt.Errorf("metric %q is listed twice", m.Name)
		}
		names[m.Name] = true
	}
	lookup := func(name string) (bool, error) {
		if names[name] {
			return true, nil
		}
		ok, err := builtin(name)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
		return false, gateErr(0, "reads metric %q, which isn't in this plugin: include that metric in the plugin too (a plugin reads its own metrics and the built-in ones)", name)
	}
	out := make([]BundleCheck, len(ms))
	edges := make(map[string][]string, len(ms))
	for i, m := range ms {
		g, perr, err := CheckStatement(m.Expr, lookup)
		if err != nil {
			return nil, fmt.Errorf("metric %q: %w", m.Name, err)
		}
		if perr != nil {
			return nil, fmt.Errorf("metric %q: %s", m.Name, perr.Message)
		}
		out[i] = BundleCheck{RunExpr: g.Expanded, Deps: RefNames(g)}
		edges[m.Name] = out[i].Deps
	}
	for _, m := range ms {
		if cycle := store.FindCycle(m.Name, edges); cycle != nil {
			return nil, fmt.Errorf("metric %q would reference itself through a cycle (%s); remove one of the references", m.Name, strings.Join(cycle, " -> "))
		}
	}
	return out, nil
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
	case used[rawBindMapName]:
		names, err := st.ReadyMapNames()
		if err != nil {
			return nil, err
		}
		out := make([]store.RawScope, 0, len(names))
		for _, name := range names {
			// Only official defuse maps are a map unit (PRODUCT.md): a workshop
			// or other map is never folded into one.
			if mappack.IsMapName(name) {
				out = append(out, store.RawScope{Map: name})
			}
		}
		return out, nil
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

// unitStampKey carries the read gate's observation of a unit into RunRaw.
// The run seam (ReadGate.run) passes a context and nothing else, so the
// stamp rides the context: the gate takes it after the unit's inputs are
// fresh and just before the statement runs, and the store re-reads it inside
// its own transaction (the stamped apply of EnqueueRawMetricValues) before
// it writes. A
// RunRaw called without it (the eager test reference) simply stores as it
// always did.
type unitStampKey struct{}

func withUnitStamp(ctx context.Context, stamp store.UnitStamp) context.Context {
	return context.WithValue(ctx, unitStampKey{}, stamp)
}

func unitStampFrom(ctx context.Context) (store.UnitStamp, bool) {
	stamp, ok := ctx.Value(unitStampKey{}).(store.UnitStamp)
	return stamp, ok
}

// ComputeRaw executes one raw statement for one scope and returns its rows
// without storing them (plan 5.1): the statement is re-gated with exactly
// the binds this scope supplies, so a bind it cannot supply is refused
// before anything runs, and a cancelled ctx returns the cancel error
// (nothing may be stored for this scope). The read gate's own run path
// stores the rows through StoreRawMetricValuesBack; RunRaw keeps the
// synchronous store for the sweep and the eager test reference.
func ComputeRaw(ctx context.Context, st *store.Store, metricID int64, version int, expr string, scope store.RawScope) ([]store.RawMetricRow, error) {
	// §4.4's career chain: a statement that reads the career rollup
	// builds on rebuildCareer's write. Fence it before anything runs —
	// a pending rebuild must commit first (read-your-writes, which the
	// synchronous path used to give for free), and a rebuild that was
	// LOST stops the compute with ErrDropped instead of letting the
	// statement store values fresh over rows it never refreshed. The
	// fence is table-driven from the statement, so a metric that does
	// not read the rollup pays only the memoized extraction.
	if err := st.FenceCareerRollup(ctx, expr); err != nil {
		return nil, fmt.Errorf("the career rollup: %w", err)
	}
	supplied := rawSuppliedFor(scope)
	g, perr, err := GateSQL(expr, rawExists(st), supplied)
	if err != nil {
		return nil, err
	}
	if perr != nil {
		return nil, errors.New(perr.Message)
	}
	if err := checkRawShape(g.Binds); err != nil {
		return nil, err
	}
	// A statement that reads the zone-event linkages reads the stored rows only.
	// A zone-set edit marked the affected matches' ZoneLinks stamps stale, so
	// their metric units read behind until the recompute batch re-links them;
	// this run never writes a linkage.
	args := make([]any, 0, len(g.Binds))
	for _, b := range g.Binds {
		switch b {
		case rawBindMatch:
			args = append(args, sql.Named("match_id", scope.MatchID))
		case rawBindSteam:
			args = append(args, sql.Named("steam_id", scope.SteamID))
		case rawBindMapName:
			args = append(args, sql.Named("map_name", scope.Map))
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
	q, refArgs, err := rewriteRawRefsBound(expr, g, refBindsFrom(ctx))
	if err != nil {
		return nil, err
	}
	args = append(args, refArgs...)
	res, err := st.QueryMetric(ctx, q, args)
	if err != nil {
		return nil, err
	}
	rows, err := rawResultRows(res)
	if err != nil {
		return nil, err
	}
	// A run cancelled after its rows came back writes nothing.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return rows, nil
}

// RunRaw executes one raw statement for one scope and replaces that scope's
// stored rows: EnqueueRunRaw's compute-and-enqueue, then the settle that
// makes it synchronous. A stamp that has moved since the read gate took it also
// writes nothing: the write that moved it (a mark behind, a match joining the
// unit's pool) has already invalidated this result, so the unit stays behind
// for its next read. The moved check runs inside the store's own transaction,
// so no write can slip between the check and the store.
//
// The settle is SettleRawMetricValues — a fence on the store's write
// tables plus the ticket's outcome, never a ticket wait (plan §7 step
// 8.1) — so the rows are committed when this returns and a dropped store
// still comes back as the error it always was.
//
// The sweep and the gate's tests keep calling this synchronous form
// (plan 5.1); the read gate's own run path (plan 5.6/5.8) stores through
// StoreRawMetricValuesBack instead and does not wait for the commit, and
// the eager test reference takes EnqueueRunRaw and settles its tickets in
// one place at the end.
func RunRaw(ctx context.Context, st *store.Store, metricID int64, version int, expr string, scope store.RawScope) error {
	tk, err := EnqueueRunRaw(ctx, st, metricID, version, expr, scope)
	if err != nil {
		return err
	}
	if werr := st.SettleRawMetricValues(ctx, tk); werr != nil {
		return fmt.Errorf("couldn't save the metric values: %w", werr)
	}
	return nil
}

// EnqueueRunRaw is RunRaw with the settle factored out (the shared
// non-waiting path the two take): ComputeRaw's rows, then the store
// enqueued as a Derived op and returned as its ticket. RunRaw settles
// that ticket (SettleRawMetricValues), so its store precedes its return;
// a caller that stores a metric's units in a row (the eager test
// reference) collects the tickets and settles them once at the end,
// which lets the writer batch their commits instead of paying one WAL
// fsync per unit. Nothing else is split: the compute — gate,
// career-rollup fence, statement, moved check — is the same call, and
// the settle returns the store failure with the same wording RunRaw
// returns, so a deferred settle loses no error.
func EnqueueRunRaw(ctx context.Context, st *store.Store, metricID int64, version int, expr string, scope store.RawScope) (writeback.Ticket, error) {
	rows, err := ComputeRaw(ctx, st, metricID, version, expr, scope)
	if err != nil {
		return writeback.Ticket{}, err
	}
	if stamp, ok := unitStampFrom(ctx); ok {
		// The moved check runs INSIDE the store's transaction (the
		// stamp field of replaceRawValuesPayload): a write that landed while the
		// statement ran has already invalidated this result, so nothing is
		// stored and the unit reads behind for its next read.
		return st.EnqueueRawMetricValues(metricID, version, scope, rows, &stamp)
	}
	return st.EnqueueRawMetricValues(metricID, version, scope, rows, nil)
}

// runRawBack is the read gate's DEFAULT run (plan 5.6 and 5.8): the rows
// are computed and their store is enqueued as a Derived op WITHOUT
// waiting for the commit — the overlay (StoreRawMetricValuesBack's put,
// validated by OverlayFresh) serves them until the writer applies it, so
// the flight ends when the entry exists and spectra:metric-done fires
// before the commit (plan §5.1 item 5). The stamp the gate took rides
// the context, so the apply still skips the store when a mark moved
// while the statement ran. A caller that took no stamp (only the eager
// reference runs that way) keeps the synchronous store, which never
// returns before the rows are durable.
func runRawBack(ctx context.Context, st *store.Store, metricID int64, version int, expr string, scope store.RawScope) error {
	rows, err := ComputeRaw(ctx, st, metricID, version, expr, scope)
	if err != nil {
		return err
	}
	if stamp, ok := unitStampFrom(ctx); ok {
		return st.StoreRawMetricValuesBack(metricID, version, scope, rows, stamp)
	}
	return st.ReplaceRawMetricValues(metricID, version, scope, rows)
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

// SweepUnits is the units a full eager compute of one raw metric would run:
// every unit its binds select (RawScopes), minus the units that already hold
// a fresh run record. Production reads compute units on demand (the read
// gate); this is the eager reference the equivalence tests compare against. A fresh unit keeps its rows and is not re-run (ruling 20: a run
// replaces only its own unit's rows). A gate or scope-read error means the
// metric cannot run at all, so the caller fails it as a whole.
func SweepUnits(st *store.Store, m models.MetricRow) ([]store.RawScope, error) {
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
		fresh, err := st.UnitFresh(m.ID, m.Version, touched, sc)
		if err != nil {
			return nil, err
		}
		if !fresh {
			out = append(out, sc)
		}
	}
	return out, nil
}
