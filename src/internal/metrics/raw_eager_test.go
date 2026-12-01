package metrics

import (
	"context"
	"errors"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// Test-only eager reference: the sweep-era compute of one raw metric, every
// stale unit in order through RunRaw. Tests use it to seed values or to
// produce the eager rows the lazy read must equal.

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

// eagerAll is the sweep-era full compute for this package's tests: every
// enabled metric's stale units, dependencies first, through runRawMetric (the
// same order eagertest.All uses; that package cannot be imported from here).
func eagerAll(ctx context.Context, st *store.Store) error {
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
			if err := runRawMetric(ctx, st, m, cfg.RuleVersion); err != nil {
				return err
			}
			done[m.Name] = true
			delete(pending, m.Name)
			progressed = true
		}
		if !progressed {
			return errors.New("eagerAll: unorderable metric graph (cycle)")
		}
	}
	return nil
}
