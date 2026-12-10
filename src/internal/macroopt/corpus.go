package macroopt

import (
	"fmt"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// MetricDoc is one builtin metric's fully expanded SQL — the corpus the
// optimizer works on — plus the definitions around it: the macro-bearing
// seed expr the editor shows (reported so the integration pass can map a
// proposal back onto the seed) and the metric name.
type MetricDoc struct {
	Name string
	// SeedExpr is the metric's macro form (metrics.expr): what the editor
	// shows. The optimizer never searches it — it is reported for
	// reference only (spec §1: analyze fully expanded SQL).
	SeedExpr string
	// Expanded is the ground truth: the production expansion of SeedExpr
	// (store.ExpandMetricMacros), byte for byte what metrics.run_expr holds.
	Expanded string
}

// LoadBuiltinCorpus renders every builtin metric through the production
// pipeline: a private in-memory database (never the user's library — spec
// §1 forbids depending on an initialized user database) applies the
// embedded baseline schema, which seeds the builtin definitions and
// expands each one's run form with ExpandMetricMacros. Nothing persisted
// is read or written; the store is closed on the way out.
//
// It returns the docs sorted by metric name (ListMetrics' canonical order)
// so discovery, ids and output are deterministic.
func LoadBuiltinCorpus() ([]MetricDoc, error) {
	s, err := store.Open(":memory:")
	if err != nil {
		return nil, fmt.Errorf("open metric store: %w", err)
	}
	defer func() { _ = s.Close() }()
	rows, err := s.ListMetrics()
	if err != nil {
		return nil, fmt.Errorf("list metrics: %w", err)
	}
	var docs []MetricDoc
	for _, m := range rows {
		if m.Origin != "builtin" {
			continue
		}
		// The ground truth is the production expansion of the seed expr,
		// not the stored run form: the validator must reconstruct what the
		// expansion pipeline actually produces. The two are written by the
		// same call at seed time, so a disagreement is an inconsistency to
		// report, never to paper over.
		expanded, err := store.ExpandMetricMacros(m.Expr)
		if err != nil {
			return nil, fmt.Errorf("metric %s: expand its macro form: %w", m.Name, err)
		}
		if expanded != m.RunExpr {
			return nil, fmt.Errorf("metric %s: stored run_expr differs from a fresh expansion", m.Name)
		}
		docs = append(docs, MetricDoc{Name: m.Name, SeedExpr: m.Expr, Expanded: expanded})
	}
	return docs, nil
}
