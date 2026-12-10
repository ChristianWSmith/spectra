package macroopt

import (
	"fmt"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// ValidationFailure records one metric whose proposed expression does not
// reconstruct its original SQL exactly.
type ValidationFailure struct {
	Metric string `json:"metric"`
	Reason string `json:"reason"`
}

// Validate proves the spec §7 reconstruction guarantee for every metric:
//
//	expand(optimized_expression, proposed_macros) === original_expanded_sql
//
// as EXACT string equality, using the production expansion implementation
// (store.ExpandMetricMacros) as the expander of record: the proposed
// macros are substituted first (raw text insertion — the same semantics
// production's expandMacro applies), and the result is then run through
// the production pipeline, which both rejects any macro syntax we failed
// to account for and must return the metric's original expansion
// unchanged. Any failure is reported as a failure — never presented as a
// valid result.
func (o *Optimizer) Validate() []ValidationFailure {
	var fails []ValidationFailure
	for _, d := range o.docs {
		substituted, err := expandProposed(d.text, o.byID)
		if err != nil {
			fails = append(fails, ValidationFailure{d.name, err.Error()})
			continue
		}
		rebuilt, err := store.ExpandMetricMacros(substituted)
		if err != nil {
			fails = append(fails, ValidationFailure{d.name, fmt.Sprintf("production expander rejected the reconstruction: %v", err)})
			continue
		}
		if rebuilt != d.orig {
			fails = append(fails, ValidationFailure{
				Metric: d.name,
				Reason: fmt.Sprintf("reconstruction differs from the original expansion at byte %s", firstDiff(rebuilt, d.orig)),
			})
		}
	}
	return fails
}

// ValidateMacros checks each proposed definition's own structure: every
// `{{…}}` inside a definition must be a parameter placeholder the macro
// declares or a reference to a macro proposed before it (definitions only
// ever reference older macros, which is what makes expansion acyclic).
func (o *Optimizer) ValidateMacros() []ValidationFailure {
	var fails []ValidationFailure
	for _, m := range o.macros {
		for i := 0; i+1 < len(m.Definition); i++ {
			if m.Definition[i] != '{' || m.Definition[i+1] != '{' {
				continue
			}
			name, _, end, ok := parseInvocation(m.Definition, i)
			if !ok {
				fails = append(fails, ValidationFailure{m.ID, "definition contains an unparseable macro invocation"})
				continue
			}
			if isAllDigits(name) {
				n := 0
				for _, c := range name {
					n = n*10 + int(c-'0')
				}
				if n < 1 || n > m.Params {
					fails = append(fails, ValidationFailure{m.ID, fmt.Sprintf("definition references undeclared parameter {{%s}}", name)})
				}
				i = end - 1
				continue
			}
			older, known := o.byID[name]
			if !known {
				fails = append(fails, ValidationFailure{m.ID, fmt.Sprintf("definition references unknown macro {{%s}}", name)})
				continue
			}
			if older.ID >= m.ID {
				fails = append(fails, ValidationFailure{m.ID, fmt.Sprintf("definition references macro %s proposed later (cycle)", name)})
			}
			i = end - 1
		}
	}
	return fails
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// firstDiff describes where two strings diverge, for failure reporting.
func firstDiff(a, b string) string {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return fmt.Sprintf("%d (rebuilt %q, original %q)", i, clip(a, i), clip(b, i))
}

func clip(s string, at int) string {
	start := at - 20
	if start < 0 {
		start = 0
	}
	end := at + 20
	if end > len(s) {
		end = len(s)
	}
	if start > end {
		start = end
	}
	return strings.TrimSpace(s[start:end])
}
