// Package eagertest is the sweep-era full compute, kept for tests only. It
// computes every stale unit of every enabled metric, dependencies first,
// through metrics.RunRaw, so a test can seed every stored value (or produce
// the eager rows a lazy read must equal). Production never imports it: the
// read gate computes values on demand.
package eagertest

import (
	"context"
	"errors"

	"github.com/ChristianWSmith/spectra/internal/metrics"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// All computes every stale unit of every enabled metric, dependencies first.
func All(ctx context.Context, st *store.Store) error {
	cfg, err := st.GetConfig()
	if err != nil {
		return err
	}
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
			if err := one(ctx, st, m, cfg.RuleVersion); err != nil {
				return err
			}
			done[m.Name] = true
			delete(pending, m.Name)
			progressed = true
		}
		if !progressed {
			return errors.New("eagertest: unorderable metric graph (cycle)")
		}
	}
	return nil
}

// one runs every stale unit of one metric in order.
func one(ctx context.Context, st *store.Store, m models.MetricRow, ruleVersion int) error {
	units, err := metrics.SweepUnits(st, m, ruleVersion)
	if err != nil {
		return err
	}
	for _, sc := range units {
		if err := metrics.RunRaw(ctx, st, m.ID, m.Version, ruleVersion, m.RunExpr, sc); err != nil {
			return err
		}
	}
	return nil
}
