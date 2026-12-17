package metrics

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The read gate (LAZY-METRICS-PLAN.md, phases 1 and 2). The database is the
// cache: a write only marks values behind, and a value read computes exactly
// the units it asks for that are missing or behind, stores them through the
// same RunRaw the sweep uses, and then serves the fresh rows. The store's
// fresh-value reads call this gate first (store.SetValueReadGate).
//
// Units per grain (the unit is what the read asked for):
//   - match: a match-shaped metric (:match_id) for that ready match.
//   - round: a round-shaped metric (:match_id, :round) for that ready round.
//   - player (steam_id set): a :steam_id metric for that player, and a
//     library-shaped metric's library unit.
//   - player (steam_id empty, the whole bucket): every ready human's
//     :steam_id unit and the library unit, plus every subject the metric
//     already holds rows for (a subject whose own pool emptied still moves
//     to the empty pool's honest answer).
//   - map (name empty, the whole bucket): every official map with ready
//     matches plus every map the metric already holds rows for.
//   - series: a match-shaped metric for each of that player's ready matches
//     (the series is one value per match).
//
// Dependency reads (phase 2). A metric that reads metric('x') needs x fresh
// for the units its own read reads, BEFORE its SQL runs. ensureUnit computes
// the upstream units first (upstreamUnits: the rows a metric('x') reference
// reads under the downstream unit), recursively through the same gate, so a
// dependent never stores values computed from a missing or behind upstream.
// A failed upstream fails the dependent's read with an error that names the
// upstream; nothing is stored for the dependent.
//
// Held metrics and everything downstream of a held metric are not computed,
// as the sweep leaves them. Disabled metrics are not computed. A disabled
// upstream is not computed either: a dependent may read its stored value only
// when that value is fresh for the unit, otherwise the read fails.

// RunScope registers one running metric statement under metricID and
// returns the context the statement runs with plus its release. The app
// installs the run registry (MetricsService.startRun) through
// ReadGate.SetRunScope, so CancelMetric can interrupt a statement the gate
// is running. Unset, a statement runs on a context only its release cancels.
type RunScope func(parent context.Context, metricID int64) (context.Context, context.CancelFunc)

// StageCompute is the one progress stage the read gate reports: a metric's
// units are being computed in the read (see ProgressSink).
const StageCompute = "compute"

// ProgressSink receives the unit-level progress of the reads (the app
// installs it through ReadGate.SetProgressSink; the zero value is a no-op).
// The honest figure is units only: done is the units a metric has settled
// within one Read and total the units that read has planned for it, a unit
// counted once when the read first reaches it. A unit settles fresh (no
// compute), computed, refused or failed; total can grow while the read runs,
// when an upstream metric('...') unit is discovered. Progress is reported only
// for a metric the read actually computes a unit of, so a read that finds
// everything fresh reports nothing.
//
// Progress(metricID, stage, done, total) fires when a metric starts computing
// a unit and after each of its settled units once it has reported. Done fires
// once at the end of every Read that reported any progress, on every exit path
// (success, error or cancel), naming each metric it reported. The sink is
// called on the reading goroutine; the app's sink throttles it.
type ProgressSink struct {
	Progress func(metricID int64, stage string, done, total int)
	Done     func(metricIDs []int64)
}

// ReadGate computes the missing and behind units a value read needs.
type ReadGate struct {
	st *store.Store
	// progress is the sink for unit-level progress (see ProgressSink). The
	// zero value reports nothing.
	progress ProgressSink
	// run computes one unit. InstallReadGate sets it to runRawBack (the
	// rows are stored through a non-waiting write-back op — plan 5.6/5.8);
	// tests count or slow the calls through it, and the eager reference
	// installs RunRaw's synchronous store.
	run func(ctx context.Context, st *store.Store, metricID int64, version int, expr string, scope store.RawScope) error
	// scope registers each statement the gate runs (see RunScope).
	scope RunScope
	// refNames lists the metric() names a statement reads: its dependency
	// edges. InstallReadGate sets it to RefNames. A test replaces it to build
	// a cycle that SaveMetric would refuse.
	refNames func(m models.MetricRow, gt Gate) []string

	mu      sync.Mutex
	flights map[unitFlightKey]*unitFlight
}

// unitFlightKey names one unit for single-flight: a concurrent read that
// misses the same unit waits for the one compute instead of repeating it.
type unitFlightKey struct {
	metricID int64
	matchID  int64
	steamID  string
	round    int
	// The live-scope binds (phase 4): two windows are two units, so they never
	// share a flight.
	window   string
	mapName  string
	side     string
	baseline string
}

type unitFlight struct {
	done chan struct{}
	err  error
	// pending mirrors the leader's refusal (see readRun.pending): a waiter in
	// ANOTHER read shares this flight, and its own readRun must learn that the
	// unit was left behind rather than computed.
	pending bool
}

// unitPlan is what the gate knows about one metric's statement: its binds
// (the shape of its units), the touched set its freshness is judged on, and
// the metric() names it reads.
type unitPlan struct {
	row     models.MetricRow
	binds   []string
	touched []string
	refs    []string
}

// readRun is the state of one Read call: the catalog it works against, the
// statement plans it has built, the units on the current dependency chain
// (the cycle guard), and the units it has already settled (the visited set).
type readRun struct {
	byName  map[string]models.MetricRow
	blocked map[int64]bool
	plans   map[int64]*unitPlan
	stack   map[unitFlightKey]bool
	done    map[unitFlightKey]error
	// pending holds the units this read REFUSED to compute because their
	// match's derivation stamps are not current (store.AnalysisPending)
	// or because one of their metric() inputs was refused the same way. A
	// refused unit settles with no error — it simply stays behind — and this
	// map is how a dependent learns its input is unavailable instead of
	// reading the input's stale rows as NULLs and storing a partial value.
	pending map[unitFlightKey]bool
	// Progress (see ProgressSink): counted marks the units already in some
	// metric's planned total, planned and settled count them per metric, and
	// reported lists the metrics this read has reported progress for, in the
	// order Done names them.
	counted  map[unitFlightKey]bool
	planned  map[int64]int
	settled  map[int64]int
	reported map[int64]bool
	order    []int64
}

// unitKey is one unit's identity for the read's settled/pending bookkeeping.
func unitKey(metricID int64, sc store.RawScope) unitFlightKey {
	return unitFlightKey{metricID: metricID, matchID: sc.MatchID, steamID: sc.SteamID, round: sc.Round,
		window: sc.Window, mapName: sc.Map, side: sc.Side, baseline: sc.Baseline}
}

// InstallReadGate builds the gate for st and installs it as st's value read
// gate. Call it once per store, before reads are served.
func InstallReadGate(st *store.Store) *ReadGate {
	g := &ReadGate{
		st:  st,
		run: runRawBack,
		scope: func(parent context.Context, _ int64) (context.Context, context.CancelFunc) {
			return context.WithCancel(parent)
		},
		refNames: func(_ models.MetricRow, gt Gate) []string { return RefNames(gt) },
		flights:  map[unitFlightKey]*unitFlight{},
	}
	st.SetValueReadGate(g.Read)
	return g
}

// SetRunScope installs the run registry every statement the gate computes
// is registered under. The app calls it once, before reads are served.
func (g *ReadGate) SetRunScope(s RunScope) {
	g.scope = s
}

// SetProgressSink installs the progress sink the reads report through (see
// ProgressSink). Unset, the gate reports nothing.
func (g *ReadGate) SetProgressSink(s ProgressSink) {
	g.progress = s
}

// Read computes every missing or behind unit the request needs, and the
// upstream units each of those reads. A failed compute returns an error
// naming the metric. Metrics the request names explicitly fail the read;
// metrics it does not name (an all-metrics read) that the gate cannot
// classify are skipped, as the sweep skips them.
func (g *ReadGate) Read(req store.ValueReadRequest) error {
	all, err := g.st.ListMetrics()
	if err != nil {
		return err
	}
	edges, err := g.st.ListMetricEdges()
	if err != nil {
		return err
	}
	held, err := g.st.HeldMetricIDs()
	if err != nil {
		return err
	}
	blocked := blockedMetricIDs(all, edges, held)
	rc := &readRun{
		byName:   make(map[string]models.MetricRow, len(all)),
		blocked:  blocked,
		plans:    map[int64]*unitPlan{},
		stack:    map[unitFlightKey]bool{},
		done:     map[unitFlightKey]error{},
		pending:  map[unitFlightKey]bool{},
		counted:  map[unitFlightKey]bool{},
		planned:  map[int64]int{},
		settled:  map[int64]int{},
		reported: map[int64]bool{},
	}
	if g.progress.Done != nil {
		defer func() {
			if len(rc.order) > 0 {
				g.progress.Done(rc.order)
			}
		}()
	}
	for _, m := range all {
		rc.byName[m.Name] = m
	}
	explicit := map[int64]bool{}
	for _, id := range req.MetricIDs {
		explicit[id] = true
	}

	for _, m := range all {
		if !m.Enabled || blocked[m.ID] {
			continue
		}
		if len(explicit) > 0 && !explicit[m.ID] {
			continue
		}
		p, err := g.plan(rc, m)
		if err != nil {
			if explicit[m.ID] {
				return err
			}
			continue
		}
		// A live read (one profile's window, map, side and baseline) cannot
		// read a metric() reference: a stored reference carries no live scope,
		// so it would read another window's or map's value. Refuse it rather
		// than serve it.
		if req.Grain == store.GrainLive && explicit[m.ID] && len(p.refs) > 0 {
			return fmt.Errorf("couldn't read metric %q: a live metric can't read metric(%q); a profile statement must name its own facts", m.Name, p.refs[0])
		}
		scopes, err := g.scopesFor(req, p.binds, m.ID)
		if err != nil {
			return fmt.Errorf("couldn't compute metric %q: %w", m.Name, err)
		}
		for _, sc := range scopes {
			g.planUnit(rc, m.ID, unitKey(m.ID, sc))
		}
		for _, sc := range scopes {
			if err := g.ensureUnit(rc, p, sc); err != nil {
				return err
			}
		}
	}
	return nil
}

// plan gates one metric's statement and records its binds, touched set and
// metric() names. A statement that fails the gate has no plan.
func (g *ReadGate) plan(rc *readRun, m models.MetricRow) (*unitPlan, error) {
	if p, ok := rc.plans[m.ID]; ok {
		return p, nil
	}
	gt, perr, err := GateSQL(m.RunExpr, rawExists(g.st), engineRawBinds)
	if err == nil && perr != nil {
		err = errors.New(perr.Message)
	}
	if err == nil {
		err = checkRawShape(gt.Binds)
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't compute metric %q: %w", m.Name, err)
	}
	p := &unitPlan{
		row:     m,
		binds:   gt.Binds,
		touched: store.StoredTouched(gt.Touched, len(gt.Refs) > 0),
		refs:    g.refNames(m, gt),
	}
	// A row whose stored touched set is empty (a plugin upsert clears it) reads
	// behind forever; store the gate's set the way SweepUnits does.
	if len(m.Touched) == 0 {
		if err := g.st.SetMetricTouched(m.ID, p.touched); err != nil {
			return nil, err
		}
	}
	rc.plans[m.ID] = p
	return p, nil
}

// scopesFor lists the units of a metric with these binds that the request
// reads. A shape the grain does not read yields none. metricID names the
// metric whose stored rows decide the zero-ready-match cases below (the
// career bucket, the single-subject career arm, the library unit and the
// map bucket all enumerate stored subjects when the ready pool is empty).
func (g *ReadGate) scopesFor(req store.ValueReadRequest, binds []string, metricID int64) ([]store.RawScope, error) {
	used := map[string]bool{}
	for _, b := range binds {
		used[b] = true
	}
	// A live-scope metric (it binds a window bind) has units only on a live
	// read, one per player and window. No other grain reads it, and a live
	// read reads nothing else.
	liveShape := usesLiveBinds(used)
	if req.Grain == store.GrainLive {
		if !liveShape || req.SteamID == "" {
			return nil, nil
		}
		// A live bind the statement reads and the request does not carry is
		// not supplied (rawSuppliedFor), so there is no unit to compute.
		if (used[rawBindWindow] && req.Window == "") || (used[rawBindMap] && req.Map == "") ||
			(used[rawBindSide] && req.Side == "") || (used[rawBindBaseline] && req.Baseline == "") {
			return nil, nil
		}
		// A unit carries only the live binds the statement reads (the scope
		// tags of an unused bind stay ''), so one statement has one unit per
		// value of the binds it reads, not per value of every bind.
		sc := store.RawScope{SteamID: req.SteamID}
		if used[rawBindWindow] {
			sc.Window = req.Window
		}
		if used[rawBindMap] {
			sc.Map = req.Map
		}
		if used[rawBindSide] {
			sc.Side = req.Side
		}
		if used[rawBindBaseline] {
			sc.Baseline = req.Baseline
		}
		return []store.RawScope{sc}, nil
	}
	if liveShape {
		return nil, nil
	}
	matchShape := used[rawBindMatch] && !used[rawBindRound] && !used[rawBindSteam]
	roundShape := used[rawBindMatch] && used[rawBindRound] && !used[rawBindSteam]
	steamShape := used[rawBindSteam] && !used[rawBindMatch] && !used[rawBindRound]
	libShape := len(used) == 0
	mapShape := used[rawBindMapName] && !used[rawBindMatch] && !used[rawBindRound] && !used[rawBindSteam]

	switch req.Grain {
	case store.GrainMap:
		if !mapShape {
			return nil, nil
		}
		return g.mapUnits(req.Map, metricID)
	case store.GrainMatch:
		if !matchShape {
			return nil, nil
		}
		ok, err := g.st.IsReadyMatch(req.MatchID)
		if err != nil || !ok {
			return nil, err
		}
		return []store.RawScope{{MatchID: req.MatchID}}, nil
	case store.GrainRound:
		if !roundShape {
			return nil, nil
		}
		ok, err := g.st.IsReadyMatch(req.MatchID)
		if err != nil || !ok {
			return nil, err
		}
		return []store.RawScope{{MatchID: req.MatchID, Round: int(req.Round)}}, nil
	case store.GrainPlayer:
		switch {
		case steamShape && req.SteamID == "":
			ids, err := g.st.ReadyHumanSteamIDs()
			if err != nil {
				return nil, err
			}
			// The bucket enumerates the READY humans, so a subject whose own
			// pool emptied is absent from it while its stored rows stay —
			// the bucket-level twin of the single-subject case below, whose
			// comment applies verbatim here (and to a subject that never had
			// a ready match but somehow holds rows). Union the subjects this
			// metric already holds rows for, so every stored unit can move to
			// the empty pool's honest answer; a subject with no rows and no
			// ready match gets no unit, as below.
			have, err := g.st.StoredSteamIDs(metricID)
			if err != nil {
				return nil, err
			}
			seen := make(map[string]bool, len(ids)+len(have))
			out := make([]store.RawScope, 0, len(ids)+len(have))
			for _, id := range ids {
				seen[id] = true
				out = append(out, store.RawScope{SteamID: id})
			}
			for _, id := range have {
				if !seen[id] {
					out = append(out, store.RawScope{SteamID: id})
				}
			}
			return out, nil
		case steamShape:
			ids, err := g.st.ReadyMatchIDsForPlayer(req.SteamID)
			if err != nil {
				return nil, err
			}
			if len(ids) == 0 {
				// No ready match to pool: nothing to compute — UNLESS the
				// metric already holds rows for this subject. Those rows
				// were computed while a match was ready, and the status
				// flip that emptied the pool marked them behind; with no
				// unit they would serve the pending state until the
				// player's next ready match. Recompute instead: the
				// statement runs over the empty pool and stores its honest
				// answer (0, or no rows). A subject that never computed
				// gets no unit — there is nothing to move.
				has, err := g.st.HasSteamMetricValues(metricID, req.SteamID)
				if err != nil {
					return nil, err
				}
				if !has {
					return nil, nil
				}
			}
			return []store.RawScope{{SteamID: req.SteamID}}, nil
		case libShape:
			ids, err := g.st.ReadyMatchIDs()
			if err != nil {
				return nil, err
			}
			if len(ids) == 0 {
				// No ready match to pool: nothing to compute — UNLESS the
				// metric already holds rows for its library unit, in which
				// case the status flips that emptied the pool marked them
				// behind and no unit exists to move them (the library-level
				// twin of the career case above, which applies verbatim).
				// Recompute over the empty pool for the honest answer; a
				// metric that never stored a library row gets no unit.
				has, err := g.st.HasLibraryMetricValues(metricID)
				if err != nil {
					return nil, err
				}
				if !has {
					return nil, nil
				}
			}
			return []store.RawScope{{}}, nil
		}
		return nil, nil
	case store.GrainSeries:
		if !matchShape {
			return nil, nil
		}
		ids, err := g.st.ReadyMatchIDsForPlayer(req.SteamID)
		if err != nil {
			return nil, err
		}
		out := make([]store.RawScope, 0, len(ids))
		for _, id := range ids {
			out = append(out, store.RawScope{MatchID: id})
		}
		return out, nil
	}
	return nil, nil
}

// upstreamUnits lists the units of an upstream metric whose stored rows a
// metric('x') reference reads when the downstream statement runs under sc.
// The reference's read is refScopeSQL's predicate, and this follows it:
//   - a steam downstream reads the upstream's :steam_id unit for that player,
//     and for a match-shaped upstream every ready match the player is in
//     (their per-match rows);
//   - a round downstream reads the upstream's match unit and its round unit;
//   - a match downstream reads the upstream's match unit;
//   - a map downstream reads the upstream's map unit of the same map, and for
//     a match-shaped upstream every ready match played on that map (the pool
//     the map statement sums);
//   - a library downstream reads the upstream's library unit.
//
// The pairing decision is store.RefPairReads — the ONE rule the save-side
// invalidation consults too — so the read gate and the cascade can never
// disagree about which pairings read upstream rows; the switches below only
// enumerate the units a readable pairing names. Any other pairing reads no
// upstream rows, so it needs no unit.
func (g *ReadGate) upstreamUnits(up *unitPlan, sc store.RawScope) ([]store.RawScope, error) {
	upShape := store.RefShapeOfBinds(up.binds)
	down := store.ScopeShape(sc)
	if !store.RefPairReads(down, upShape) {
		return nil, nil
	}
	switch down {
	case store.RefShapeSteam:
		switch upShape {
		case store.RefShapeSteam:
			return []store.RawScope{{SteamID: sc.SteamID}}, nil
		case store.RefShapeMatch:
			ids, err := g.st.ReadyMatchIDsForPlayer(sc.SteamID)
			if err != nil {
				return nil, err
			}
			out := make([]store.RawScope, 0, len(ids))
			for _, id := range ids {
				out = append(out, store.RawScope{MatchID: id})
			}
			return out, nil
		}
	case store.RefShapeRound:
		switch upShape {
		case store.RefShapeMatch:
			return []store.RawScope{{MatchID: sc.MatchID}}, nil
		case store.RefShapeRound:
			return []store.RawScope{{MatchID: sc.MatchID, Round: sc.Round}}, nil
		}
	case store.RefShapeMatch:
		if upShape == store.RefShapeMatch {
			return []store.RawScope{{MatchID: sc.MatchID}}, nil
		}
	case store.RefShapeMap:
		// A map downstream reads the upstream's map unit of the same map, and
		// for a match-shaped upstream the match units of every match the map
		// pools — the rows its metric('…') reference sums.
		switch upShape {
		case store.RefShapeMap:
			return []store.RawScope{{Map: sc.Map}}, nil
		case store.RefShapeMatch:
			ids, err := g.st.ReadyMatchIDsForMap(sc.Map)
			if err != nil {
				return nil, err
			}
			out := make([]store.RawScope, 0, len(ids))
			for _, id := range ids {
				out = append(out, store.RawScope{MatchID: id})
			}
			return out, nil
		}
	case store.RefShapeLibrary:
		if upShape == store.RefShapeLibrary {
			return []store.RawScope{{}}, nil
		}
	}
	return nil, nil
}

// ensureUnit makes one unit of p fresh, computing its upstream units first.
// A unit already settled in this read returns its recorded result; a unit on
// the current dependency chain is a cycle.
func (g *ReadGate) ensureUnit(rc *readRun, p *unitPlan, sc store.RawScope) error {
	key := unitKey(p.row.ID, sc)
	if err, ok := rc.done[key]; ok {
		return err
	}
	if rc.stack[key] {
		return fmt.Errorf("couldn't compute metric %q: its metric() references form a cycle", p.row.Name)
	}
	g.planUnit(rc, p.row.ID, key)
	err := g.computeUnit(rc, p, sc, key)
	rc.done[key] = err
	rc.settled[p.row.ID]++
	if rc.reported[p.row.ID] {
		g.reportProgress(rc, p.row.ID)
	}
	return err
}

// planUnit counts one unit into its metric's planned total, once per read.
// A total that grows after the metric has reported is re-reported.
func (g *ReadGate) planUnit(rc *readRun, metricID int64, key unitFlightKey) {
	if rc.counted[key] {
		return
	}
	rc.counted[key] = true
	rc.planned[metricID]++
	if rc.reported[metricID] {
		g.reportProgress(rc, metricID)
	}
}

// reportProgress sends the metric's current settled/planned figure to the
// sink, and records the metric for the read's Done. A nil sink is a no-op.
func (g *ReadGate) reportProgress(rc *readRun, metricID int64) {
	if g.progress.Progress == nil {
		return
	}
	if !rc.reported[metricID] {
		rc.reported[metricID] = true
		rc.order = append(rc.order, metricID)
	}
	g.progress.Progress(metricID, StageCompute, rc.settled[metricID], rc.planned[metricID])
}

// computeUnit computes one unit of p unless it is fresh. Concurrent callers
// that miss the same unit share one compute: the first is the leader, the
// rest wait for it and take its error. A waiter never holds a budget token.
// The leader computes the upstream units before its own SQL runs.
//
// A unit can also be REFUSED rather than computed: when its match's analysis
// is still at an older rule version (store.AnalysisPending), or when one of
// its metric() inputs was refused, computing it would store numbers derived
// from old-rule analysis and stamp them fresh at the live rule. A refusal
// settles the unit with no error and records it in readRun.pending, so the
// cell keeps the honest behind state and a dependent never reads the refused
// input's stale rows as NULLs (which would store a partial value). The WORD
// the cell shows for that pending record is the state read's, not this
// gate's: a refusal of a match whose analysis FAILED is terminal, so the
// coverage read words it `failed` with the reprocess reason instead
// (store.UnitCoverage.AnalysisFailed, metriccompute.go).
func (g *ReadGate) computeUnit(rc *readRun, p *unitPlan, sc store.RawScope, key unitFlightKey) error {
	fresh, err := g.st.UnitFresh(p.row.ID, p.row.Version, p.touched, sc)
	if err != nil {
		return err
	}
	if fresh {
		return nil
	}
	pending, err := g.st.AnalysisPending(p.touched, sc)
	if err != nil {
		return err
	}
	if pending {
		rc.pending[key] = true
		return nil
	}
	// A store of this unit that FAILED settles it failed with that error
	// (plan 5.10), before the overlay and before any compute starts: the
	// record stands while its mark seq still matches, so the loop is
	// bounded to one attempt per change, and a mark move (or the next
	// successful store) clears it.
	if err := g.st.MetricStoreFailure(p.row.ID, sc); err != nil {
		return fmt.Errorf("couldn't compute metric %q: %w", p.row.Name, err)
	}
	// The overlay hit (plan 5.6): a valid entry — the rows a still-pending
	// store op will persist — settles the unit fresh without waiting for
	// the commit, which is the whole point of the overlay (plan §5.1
	// item 5: the flight ends when the entry exists).
	hit, err := g.overlayFresh(p, sc)
	if err != nil {
		return err
	}
	if hit {
		return nil
	}
	g.mu.Lock()
	if f, ok := g.flights[key]; ok {
		g.mu.Unlock()
		<-f.done
		if f.pending {
			rc.pending[key] = true
		}
		return f.err
	}
	f := &unitFlight{done: make(chan struct{})}
	g.flights[key] = f
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.flights, key)
		g.mu.Unlock()
		close(f.done)
	}()
	// Re-check under the flight: a leader that finished between the first
	// check and the flight insert already stored this unit — from the DB
	// or, while its op is still queued, from the overlay it put.
	fresh, err = g.st.UnitFresh(p.row.ID, p.row.Version, p.touched, sc)
	if err != nil {
		f.err = err
		return err
	}
	if fresh {
		return nil
	}
	hit, err = g.overlayFresh(p, sc)
	if err != nil {
		f.err = err
		return err
	}
	if hit {
		return nil
	}
	rc.stack[key] = true
	defer delete(rc.stack, key)
	blocked, binds, err := g.ensureInputs(rc, p, sc)
	if err != nil {
		f.err = err
		return err
	}
	if blocked {
		f.pending, rc.pending[key] = true, true
		return nil
	}
	// Stamp the unit just before its statement runs: from here to the store
	// the statement runs on the read-only connection, so writes commit
	// freely, and the store skips the write when this stamp has moved (a
	// mark that landed would otherwise be overwritten by the store) — the
	// moved check runs inside the store's own transaction.
	stamp, err := g.st.StampUnit(p.row.ID, sc)
	if err != nil {
		f.err = err
		return err
	}
	// Settle the bound upstream rows now that the stamp has taken its
	// place in the writer's queue (plan 9.1): the upstream's store op was
	// enqueued before it, so by the time the stamp applied that op has
	// resolved — its rows are either in metric_values (bind dropped, the
	// persisted arm reads them), still represented by a newer overlay
	// entry (re-bound, the replacement's rows), or DROPPED with a store
	// failure recorded (the §4.4 chaining rule: the dependent fails with
	// the upstream named, exactly as FenceMetricUnits made it fail).
	binds, err = g.settleRefBinds(binds)
	if err != nil {
		f.err = fmt.Errorf("couldn't compute metric %q: %w", p.row.Name, err)
		return f.err
	}
	ctx, release := g.scope(context.Background(), p.row.ID)
	defer release()
	ctx = withUnitStamp(ctx, stamp)
	ctx = withRefBinds(ctx, binds)
	// The metric starts computing: report it (its first report is its stage
	// change, and the read's Done will name it).
	if !rc.reported[p.row.ID] {
		g.reportProgress(rc, p.row.ID)
	}
	if err := g.run(ctx, g.st, p.row.ID, p.row.Version, p.row.RunExpr, sc); err != nil {
		if ctx.Err() != nil {
			// The user cancelled this run: the statement wrote nothing, and
			// the metric reads as failed with the cancel reason.
			f.err = fmt.Errorf("couldn't compute metric %q: %s", p.row.Name, CancelledReason)
		} else {
			f.err = fmt.Errorf("couldn't compute metric %q: %w", p.row.Name, err)
		}
	}
	return f.err
}

// overlayFresh reports whether the unit's just-computed rows are waiting
// in the store's overlay and still answer it (plan 5.6): the entry is
// fetched first — a miss costs nothing — and only a hit runs the
// single-snapshot OverlayFresh predicate (a stale hit drops the entry by
// its own seq, so the unit reads behind and recomputes).
func (g *ReadGate) overlayFresh(p *unitPlan, sc store.RawScope) (bool, error) {
	e, ok := g.st.OverlayGet(p.row.ID, sc)
	if !ok {
		return false, nil
	}
	return g.st.OverlayFresh(e, p.touched)
}

// ensureInputs makes fresh every upstream unit that p's metric() references
// read under sc, and collects the overlay rows of those units whose store
// op is still pending (plan 9.1) — the dependent's statement binds them
// through json_each instead of waiting for their commit, which is what the
// FenceMetricUnits call here used to do. What provides that wait's
// ordering guarantee now: the upstream's store op is enqueued before the
// dependent's StampUnit, the writer applies in queue order and the stamp
// waits for its own apply, so the statement only ever runs once the
// upstream's op has resolved; the §4.4 drop detection the fence also
// carried is settleRefBinds', after the stamp.
// A failure names both metrics: the dependent is not computed,
// so nothing is stored for it. It reports blocked=true (no error) when an
// upstream unit was REFUSED for its analysis — the dependent must not run
// either, or it would read that unit's stale rows as NULLs and store a
// partial value stamped fresh.
func (g *ReadGate) ensureInputs(rc *readRun, p *unitPlan, sc store.RawScope) (bool, map[string][]store.RefBind, error) {
	var pending map[string][]store.RefBind
	for _, name := range p.refs {
		up, ok := rc.byName[name]
		if !ok {
			return false, nil, fmt.Errorf("couldn't compute metric %q: it reads %q, which is not a metric", p.row.Name, name)
		}
		if rc.blocked[up.ID] {
			return false, nil, fmt.Errorf("couldn't compute metric %q: it reads %q, which is held", p.row.Name, name)
		}
		upPlan, err := g.plan(rc, up)
		if err != nil {
			return false, nil, fmt.Errorf("couldn't compute metric %q: it reads %q: %w", p.row.Name, name, err)
		}
		units, err := g.upstreamUnits(upPlan, sc)
		if err != nil {
			return false, nil, fmt.Errorf("couldn't compute metric %q: it reads %q: %w", p.row.Name, name, err)
		}
		for _, usc := range units {
			if up.Enabled {
				err = g.ensureUnit(rc, upPlan, usc)
			} else {
				err = g.requireFresh(rc, upPlan, usc)
			}
			if errors.Is(err, errUnitPending) {
				return true, nil, nil
			}
			if err != nil {
				return false, nil, fmt.Errorf("couldn't compute metric %q: it reads %q: %w", p.row.Name, name, err)
			}
			if rc.pending[unitKey(upPlan.row.ID, usc)] {
				return true, nil, nil
			}
			// Bind the unit's rows when a store op for it is still
			// pending (plan 9.1): the reference reads them from the
			// bound JSON arm rather than waiting for the commit. A unit
			// with no entry needs no bind — its rows are already in
			// metric_values (or it was never computed, and the
			// persisted arm yields no row, as before).
			if b, ok := g.st.RefBindFor(up.ID, usc, up.Touched); ok {
				if pending == nil {
					pending = map[string][]store.RefBind{}
				}
				pending[name] = append(pending[name], b)
			}
		}
	}
	return false, pending, nil
}

// settleRefBinds re-reads the collected overlay entries once the
// dependent unit's stamp has taken its place in the writer's queue
// (plan 9.1). By then the upstream's store op — enqueued before the
// stamp — has resolved, so each entry is in one of three states:
//
//   - still present, or replaced by a newer compute's entry: bind the
//     CURRENT rows, so a supersede hands the statement the replacement's
//     rows — but only while RefBindFresh (the canonical single-snapshot
//     predicate, stamps axis included) still answers them; a stale
//     entry drops the bind and the unit reads from metric_values;
//   - gone with a recorded store failure: the op DROPPED and its rows
//     will never be persisted — the §4.4 chaining rule fails the
//     dependent with the upstream named, which is exactly what
//     FenceMetricUnits's ErrDropped did, now carrying the store's own
//     error instead of only the fact of the drop;
//   - gone without a failure: the op APPLIED. The bind stays (the
//     statement's guard decides at its own snapshot whether the bound
//     rows still answer; when they do not, the persisted arm reads the
//     committed rows), so the bound form is exercised on the same rows
//     the persisted path serves either way.
//
// A drop that leaves no record (a discard at shutdown) reads like an
// apply; the dependent's own store is refused by the closing writer
// there anyway.
func (g *ReadGate) settleRefBinds(pending map[string][]store.RefBind) (map[string][]store.RefBind, error) {
	if len(pending) == 0 {
		return nil, nil
	}
	out := make(map[string][]store.RefBind, len(pending))
	for name, list := range pending {
		for _, b := range list {
			cur, ok := g.st.RefBindRefresh(b)
			if !ok {
				// The entry is gone: its op resolved. A recorded store
				// failure means it DROPPED — §4.4: the dependent fails
				// with the upstream named, as FenceMetricUnits's
				// ErrDropped did, carrying the store's own error. No
				// record means it APPLIED: the rows are in
				// metric_values, and the bind simply stands (the
				// statement's guard arbitrates at its own snapshot).
				if err := g.st.MetricStoreFailure(b.MetricID, b.Scope); err != nil {
					return nil, fmt.Errorf("it reads %q: %w", name, err)
				}
				out[name] = append(out[name], b)
				continue
			}
			b = cur
			// The full single-snapshot freshness check, stamps axis
			// included (RefBindFresh's doc): a bind whose entry a mark,
			// a version bump or a stamp move invalidated during the
			// enqueue window is dropped, so the unit reads from
			// metric_values — the fence path's answer.
			fresh, err := g.st.RefBindFresh(b)
			if err != nil {
				return nil, fmt.Errorf("it reads %q: %w", name, err)
			}
			if !fresh {
				continue
			}
			out[name] = append(out[name], b)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// errUnitPending marks the one refusal requireFresh can return instead of an
// error: the disabled upstream's unit is waiting for its analysis, which is
// the gate's own refusal (ensureInputs turns it into "do not compute"), not a
// failure to report to the reader.
var errUnitPending = errors.New("unit is waiting for its analysis")

// requireFresh is the upstream check for a disabled upstream: it is not
// computed, so its stored unit must already be fresh. A unit that is merely
// pending its analysis is refused the same way an enabled one is — never
// reported as a failure.
func (g *ReadGate) requireFresh(rc *readRun, up *unitPlan, sc store.RawScope) error {
	fresh, err := g.st.UnitFresh(up.row.ID, up.row.Version, up.touched, sc)
	if err != nil {
		return err
	}
	if fresh {
		return nil
	}
	pending, err := g.st.AnalysisPending(up.touched, sc)
	if err != nil {
		return err
	}
	if pending {
		rc.pending[unitKey(up.row.ID, sc)] = true
		return errUnitPending
	}
	return fmt.Errorf("metric %q is disabled and has no fresh value for this unit", up.row.Name)
}

// blockedMetricIDs is the held metrics and everything downstream of them,
// the same closure the sweep leaves out of its work list.
func blockedMetricIDs(all []models.MetricRow, edges map[string][]string, held map[int64]bool) map[int64]bool {
	byName := make(map[string]int64, len(all))
	for _, m := range all {
		byName[m.Name] = m.ID
	}
	blocked := map[int64]bool{}
	for id := range held {
		blocked[id] = true
	}
	for changed := true; changed; {
		changed = false
		for _, m := range all {
			if blocked[m.ID] {
				continue
			}
			for _, dep := range edges[m.Name] {
				if id, ok := byName[dep]; ok && blocked[id] {
					blocked[m.ID] = true
					changed = true
					break
				}
			}
		}
	}
	return blocked
}

// mapUnits lists the map units a map-scoped read asks for: the named official
// map when name is set (no unit for a non-official name), else every official
// map with ready matches (RawScopes' enumeration) UNION the maps this metric
// already holds rows for. The union is the map-level twin of the career
// case in scopesFor (its comment applies verbatim): a map whose ready pool
// emptied is absent from ReadyMapNames while its stored rows stay marked
// behind, so without the unit the cell would serve the pending state until
// another match on that map is imported. A stored map that is not an
// official defuse map is never a map unit (PRODUCT.md), as for the ready
// list.
func (g *ReadGate) mapUnits(name string, metricID int64) ([]store.RawScope, error) {
	if name != "" {
		if !mappack.IsMapName(name) {
			return nil, nil
		}
		return []store.RawScope{{Map: name}}, nil
	}
	out, err := RawScopes(g.st, []string{rawBindMapName})
	if err != nil {
		return nil, err
	}
	have, err := g.st.StoredMapNames(metricID)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(out)+len(have))
	for _, sc := range out {
		seen[sc.Map] = true
	}
	for _, n := range have {
		if !seen[n] && mappack.IsMapName(n) {
			out = append(out, store.RawScope{Map: n})
		}
	}
	return out, nil
}
