package store

import (
	"regexp"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// metricConstant is one named number that metric SQL may use through `{{CONST:NAME}}`.
type metricConstant struct {
	Value   float64
	Comment string
}

// metricConstants is the table of constants metric SQL substitutes. It is DERIVED from the
// threshold registry (internal/thresholds): every entry whose Consumers.SQL is set, so a value
// is written once, in the registry. An unknown name in `{{CONST:…}}` is an error at save.
//
// A value change reaches only the metric expressions that are seeded fresh: fillRunExprs fills
// run_expr only where it is empty, so an existing database keeps the expression it was seeded
// with until it is wiped. The registry is the source of truth for new databases and for the
// Go and frontend copies; the metric SQL text in an existing database is not rewritten.
var metricConstants = func() map[string]metricConstant {
	m := map[string]metricConstant{}
	for _, e := range thresholds.All {
		if e.Consumers.SQL {
			m[e.Name] = metricConstant{Value: e.Value, Comment: e.Doc}
		}
	}
	return m
}()

// constMacro expands `{{CONST:NAME}}` to the named constant's value. An unknown name is left
// as the macro text, so the expander's unknown-macro check reports it.
var constMacro = regexp.MustCompile(`\{\{CONST:(\w+)\}\}`)

// expandConstMacros applies the constant macro (see metricConstants).
func expandConstMacros(seed string) string {
	return expandMacro(seed, constMacro, func(g []string) string {
		c, ok := metricConstants[g[1]]
		if !ok {
			return g[0]
		}
		return strconv.FormatFloat(c.Value, 'f', -1, 64)
	})
}
