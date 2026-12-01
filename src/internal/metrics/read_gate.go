package metrics

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The read gate (LAZY-METRICS-PLAN.md, phase 1). The database is the cache:
// a write only marks values behind, and a value read computes exactly the
// units it asks for that are missing or behind, stores them through the
// same RunRaw the sweep uses, and then serves the fresh rows. The store's
// fresh-value reads call this gate first (store.SetValueReadGate).
//
// Units per grain (the unit is what the read asked for):
//   - match: a match-shaped metric (:match_id) for that ready match.
//   - round: a round-shaped metric (:match_id, :round) for that ready round.
//   - player (steam_id set): a :steam_id metric for that player, and a
//     library-shaped metric's library unit.
//   - player (steam_id empty, the whole bucket): every ready human's
//     :steam_id unit and the library unit.
//   - series: a match-shaped metric for each of that player's ready matches
//     (the series is one value per match).
//
// Held metrics and everything downstream of a held metric are not
// computed, as the sweep leaves them. Disabled metrics are not computed.

// ReadGate computes the missing and behind units a value read needs.
type ReadGate struct {
	st *store.Store
	// run computes one unit. InstallReadGate sets it to RunRaw; tests
	// count or slow the calls through it.
	run func(ctx context.Context, st *store.Store, metricID int64, version, ruleVersion int, expr string, scope store.RawScope) error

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
}

type unitFlight struct {
	done chan struct{}
	err  error
}

// InstallReadGate builds the gate for st and installs it as st's value read
// gate. Call it once per store, before reads are served.
func InstallReadGate(st *store.Store) *ReadGate {
	g := &ReadGate{st: st, run: RunRaw, flights: map[unitFlightKey]*unitFlight{}}
	st.SetValueReadGate(g.Read)
	return g
}

// Read computes every missing or behind unit the request needs. A failed
// compute returns an error naming the metric. Metrics the request names
// explicitly fail the read; metrics it does not name (an all-metrics read)
// that the gate cannot classify are skipped, as the sweep skips them.
func (g *ReadGate) Read(req store.ValueReadRequest) error {
	cfg, err := g.st.GetConfig()
	if err != nil {
		return err
	}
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
		gt, perr, err := GateSQL(m.RunExpr, rawExists(g.st), allRawBinds)
		if err == nil && perr != nil {
			err = errors.New(perr.Message)
		}
		if err == nil {
			err = checkRawShape(gt.Binds)
		}
		if err != nil {
			if explicit[m.ID] {
				return fmt.Errorf("couldn't compute metric %q: %w", m.Name, err)
			}
			continue
		}
		scopes, err := g.scopesFor(req, gt.Binds)
		if err != nil {
			return fmt.Errorf("couldn't compute metric %q: %w", m.Name, err)
		}
		touched := store.StoredTouched(gt.Touched, len(gt.Refs) > 0)
		for _, sc := range scopes {
			if err := g.ensureUnit(m, touched, cfg.RuleVersion, sc); err != nil {
				return fmt.Errorf("couldn't compute metric %q: %w", m.Name, err)
			}
		}
	}
	return nil
}

// scopesFor lists the units of a metric with these binds that the request
// reads. A shape the grain does not read yields none.
func (g *ReadGate) scopesFor(req store.ValueReadRequest, binds []string) ([]store.RawScope, error) {
	used := map[string]bool{}
	for _, b := range binds {
		used[b] = true
	}
	matchShape := used[rawBindMatch] && !used[rawBindRound] && !used[rawBindSteam]
	roundShape := used[rawBindMatch] && used[rawBindRound] && !used[rawBindSteam]
	steamShape := used[rawBindSteam] && !used[rawBindMatch] && !used[rawBindRound]
	libShape := len(used) == 0

	switch req.Grain {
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
			out := make([]store.RawScope, 0, len(ids))
			for _, id := range ids {
				out = append(out, store.RawScope{SteamID: id})
			}
			return out, nil
		case steamShape:
			ids, err := g.st.ReadyMatchIDsForPlayer(req.SteamID)
			if err != nil || len(ids) == 0 {
				return nil, err
			}
			return []store.RawScope{{SteamID: req.SteamID}}, nil
		case libShape:
			ids, err := g.st.ReadyMatchIDs()
			if err != nil || len(ids) == 0 {
				return nil, err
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

// ensureUnit computes one unit of m unless it is fresh. Concurrent callers
// that miss the same unit share one compute: the first is the leader, the
// rest wait for it and take its error. A waiter never holds a budget token.
func (g *ReadGate) ensureUnit(m models.MetricRow, touched []string, ruleVersion int, sc store.RawScope) error {
	fresh, err := g.st.UnitFresh(m.ID, m.Version, touched, ruleVersion, sc)
	if err != nil {
		return err
	}
	if fresh {
		return nil
	}
	key := unitFlightKey{metricID: m.ID, matchID: sc.MatchID, steamID: sc.SteamID, round: sc.Round}
	g.mu.Lock()
	if f, ok := g.flights[key]; ok {
		g.mu.Unlock()
		<-f.done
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
	// check and the flight insert already stored this unit.
	fresh, err = g.st.UnitFresh(m.ID, m.Version, touched, ruleVersion, sc)
	if err != nil {
		f.err = err
		return err
	}
	if fresh {
		return nil
	}
	f.err = g.run(context.Background(), g.st, m.ID, m.Version, ruleVersion, m.RunExpr, sc)
	return f.err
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
