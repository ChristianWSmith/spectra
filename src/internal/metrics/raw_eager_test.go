package metrics

import (
	"context"
	"errors"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// Test-only eager reference: the sweep-era compute of one raw metric, every
// stale unit in order through EnqueueRunRaw. Tests use it to seed values or
// to produce the eager rows the lazy read must equal.

// rawStore is one unit's enqueued store with the metric it belongs to, so
// the batch's single wait can name a failing metric exactly as RunRaw's
// callers do today.
type rawStore struct {
	metric string
	tk     writeback.Ticket
}

// rawRunErr formats an enqueue failure the way a RunRaw caller words it
// (fixtures_test.go's storeMatchMetric: "RunRaw(%s, match %d): %v"), so the
// batch wait surfaces the metric and the unit it failed on.
func rawRunErr(name string, sc store.RawScope, err error) error {
	switch {
	case sc.MatchID != 0 && sc.Round != 0:
		return fmt.Errorf("RunRaw(%s, match %d, round %d): %w", name, sc.MatchID, sc.Round, err)
	case sc.MatchID != 0:
		return fmt.Errorf("RunRaw(%s, match %d): %w", name, sc.MatchID, err)
	case sc.SteamID != "":
		return fmt.Errorf("RunRaw(%s, steam %s): %w", name, sc.SteamID, err)
	default:
		return fmt.Errorf("RunRaw(%s): %w", name, err)
	}
}

// runRawMetric runs every stale unit of one raw metric in order (the
// sweep's compute step without its phase 1), ENQUEUING each unit's store
// instead of waiting for its commit and returning the tickets for one wait
// at the end (the shape eagertest.one takes): a sequential wait would make
// the writer commit — one WAL fsync — per unit, which defeats its
// predictive batching, and only ever batches concurrently enqueued ops. A
// failure partway breaks the loop, so later units are never enqueued — the
// units already enqueued come back with the error and belong to the
// caller's batch wait, keeping the documented semantics: the units already
// stored stay stored and the failed unit is absent.
func runRawMetric(ctx context.Context, st *store.Store, m models.MetricRow) ([]rawStore, error) {
	units, err := SweepUnits(st, m)
	if err != nil {
		return nil, err
	}
	stores := make([]rawStore, 0, len(units))
	for _, sc := range units {
		tk, err := EnqueueRunRaw(ctx, st, m.ID, m.Version, m.RunExpr, sc)
		if err != nil {
			return stores, rawRunErr(m.Name, sc, err)
		}
		stores = append(stores, rawStore{metric: m.Name, tk: tk})
	}
	return stores, nil
}

// finishRawStores ends an eager batch — on EVERY return path, error ones
// included (eagertest.All learned this the hard way: its first version
// returned early on error and broke a test that reads what a failed compute
// stored). It waits every ticket once — a ticket's Wait is what surfaces an
// apply failure, a plain fence cannot — then fences, so when it returns
// every value the batch enqueued is committed and a caller may read it
// back (a Derived op still pending when the store closes is discarded).
// The first store failure wins: it is what the synchronous RunRaw would
// have raised at that unit itself, before any later compute error. The
// fence error is reported only when nothing else failed.
func finishRawStores(ctx context.Context, st *store.Store, stores []rawStore, computeErr error) error {
	var waitErr error
	for _, s := range stores {
		if werr := st.SettleRawMetricValues(ctx, s.tk); werr != nil && waitErr == nil {
			waitErr = fmt.Errorf("RunRaw(%s): couldn't save the metric values: %w", s.metric, werr)
		}
	}
	fenceErr := st.Fence(ctx, writeback.AllTables)
	if waitErr != nil {
		return waitErr
	}
	if computeErr != nil {
		return computeErr
	}
	return fenceErr
}

// eagerAll is the sweep-era full compute for this package's tests: every
// enabled metric's stale units, dependencies first, through runRawMetric (the
// same order eagertest.All uses; that package cannot be imported from here).
// Every unit's store is enqueued as it is computed and the whole batch is
// waited and fenced once at the end, before it RETURNS ON ANY PATH — the
// callers read their rows back after it returns, on the error path too.
func eagerAll(ctx context.Context, st *store.Store) error {
	all, err := st.ListMetrics()
	if err != nil {
		return err
	}
	edges, err := st.ListMetricEdges()
	if err != nil {
		return err
	}
	pending := map[string]models.MetricRow{}
	for _, m := range all {
		if m.Enabled {
			pending[m.Name] = m
		}
	}
	var (
		stores     []rawStore
		computeErr error
	)
	done := map[string]bool{}
	for len(pending) > 0 {
		progressed := false
		for _, m := range all {
			if _, ok := pending[m.Name]; !ok {
				continue
			}
			ready := true
			for _, d := range edges[m.Name] {
				if _, waiting := pending[d]; waiting && !done[d] {
					ready = false
					break
				}
			}
			if !ready {
				continue
			}
			tickets, err := runRawMetric(ctx, st, m)
			stores = append(stores, tickets...)
			if err != nil {
				computeErr = err
				break
			}
			done[m.Name] = true
			delete(pending, m.Name)
			progressed = true
		}
		if computeErr != nil {
			break
		}
		if !progressed {
			computeErr = errors.New("eagerAll: unorderable metric graph (cycle)")
			break
		}
	}
	return finishRawStores(ctx, st, stores, computeErr)
}
