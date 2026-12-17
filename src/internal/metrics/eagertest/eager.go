// Package eagertest is the sweep-era full compute, kept for tests only. It
// computes every stale unit of every enabled metric, dependencies first,
// through metrics.EnqueueRunRaw, so a test can seed every stored value (or
// produce the eager rows a lazy read must equal). Production never imports
// it: the read gate computes values on demand.
package eagertest

import (
	"context"
	"errors"
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/writeback"
)

// All computes every stale unit of every enabled metric, dependencies first.
//
// Each unit's store is ENQUEUED as it is computed (the read gate's shape),
// not waited on: a sequential wait would make the writer commit — one WAL
// fsync — per unit, and its predictive batching only ever batches
// concurrently enqueued ops. The tickets are collected here instead, and
// the batch is committed before All RETURNS ON ANY PATH — a caller reads
// after an error return too (a test asserts what a failed compute stored),
// and a Derived op still pending when the store closes is discarded.
func All(ctx context.Context, st *store.Store) error {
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
		stores     []writeback.Ticket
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
			tickets, err := one(ctx, st, m)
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
			computeErr = errors.New("eagertest: unorderable metric graph (cycle)")
			break
		}
	}
	// THE CONTRACT of this batch, on every path: fence once for every
	// store the loop enqueued (they were all acknowledged before this
	// call, so the fence settles them), then read each ticket's outcome.
	// After All returns, every value it computed is committed and a
	// caller may read it back. A store failure — a dropped apply — is
	// what the synchronous RunRaw would have raised at that unit itself,
	// before any later compute error, so it wins: the fence alone cannot
	// report it (a drop resolved before the fence's scan is out of the
	// queue and invisible to it, while the ticket still reports it), so
	// the outcome comes from Ticket.State — the sanctioned read of a
	// settled op since Ticket.Wait moved to writeback's test binary
	// (plan §7 step 8.1).
	fenceErr := st.Fence(ctx, writeback.AllTables)
	var waitErr error
	for _, tk := range stores {
		var err error
		switch tk.State() {
		case writeback.StateDropped:
			err = writeback.ErrDropped
		case writeback.StateHalted:
			err = writeback.ErrHalted
		}
		if err != nil && waitErr == nil {
			waitErr = fmt.Errorf("eagertest: storing a metric value: %w", err)
		}
	}
	if waitErr != nil {
		return waitErr
	}
	if computeErr != nil {
		return computeErr
	}
	return fenceErr
}

// one runs every stale unit of one metric in order, enqueueing each unit's
// store without waiting for its commit and returning the tickets for All's
// single wait at the end. A compute failure still stops the metric at once,
// but the units already enqueued come back with the error: their tickets
// belong to All's batch wait.
func one(ctx context.Context, st *store.Store, m models.MetricRow) ([]writeback.Ticket, error) {
	units, err := metrics.SweepUnits(st, m)
	if err != nil {
		return nil, err
	}
	tickets := make([]writeback.Ticket, 0, len(units))
	for _, sc := range units {
		tk, err := metrics.EnqueueRunRaw(ctx, st, m.ID, m.Version, m.RunExpr, sc)
		if err != nil {
			return tickets, err
		}
		tickets = append(tickets, tk)
	}
	return tickets, nil
}
