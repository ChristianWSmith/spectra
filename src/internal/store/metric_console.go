package store

import (
	"errors"
	"fmt"
	"strings"
)

// The SQL console's metric('name') expansion (LAZY-METRICS-PLAN, console
// changes). A console statement may read a metric's values only through
// metric('name'); the statement's text names no stored table. The expansion
// is the same subquery a metric reference is rewritten to (MetricRefSQL,
// freshValueSQL's scopeRef read), so the console reads through the same fresh
// path a metric does: the read gate computes the named metric's missing or
// behind units first, and a stale row reads as NULL, never as a value.
//
// A console statement has no binds, so each reference reads the whole career
// bucket (match_id 0, every subject), the rows GetMetricValuesForPlayer serves
// for steamID "". That is freshValueSQL's scopePlayer read, not MetricRefSQL's
// scopeRef: a career-grain metric stores its rows under each player's own
// scope tag, which scopeRef's library scope never matches. Nothing here
// changes what the read path returns.

// consoleMetricRef is one metric('name') construct in a console statement:
// the name and the half-open byte span of the whole construct.
type consoleMetricRef struct {
	name       string
	start, end int
}

// consoleMetricRefs collects the metric('name') constructs of a statement
// from its tokens. A `metric` identifier not followed by "(" is a column or
// alias and is left alone. A call whose argument is not one quoted name is
// refused with the component gate's wording.
func consoleMetricRefs(toks []sqlTok) ([]consoleMetricRef, error) {
	var refs []consoleMetricRef
	for i, t := range toks {
		if t.kind != 'i' || strings.ToLower(t.text) != "metric" {
			continue
		}
		if i+1 >= len(toks) || toks[i+1].text != "(" {
			continue
		}
		if i+3 >= len(toks) || toks[i+2].kind != 's' || toks[i+3].text != ")" {
			return nil, errors.New("metric() takes one quoted metric name, like metric('match_kills')")
		}
		lit := toks[i+2].text
		refs = append(refs, consoleMetricRef{
			name:  strings.ReplaceAll(lit[1:len(lit)-1], "''", "'"),
			start: t.pos,
			end:   toks[i+3].pos + len(")"),
		})
	}
	return refs, nil
}

// expandConsoleMetrics rewrites every metric('name') construct in a console
// statement to its fresh-value subquery. The named metrics pass the read gate
// first (their whole career bucket, so a missing or behind unit computes and
// stores before the rows are served). A statement with no reference is
// returned unchanged.
func (s *Store) expandConsoleMetrics(q string) (string, error) {
	toks, err := lexSQL(q)
	if err != nil {
		return "", err
	}
	refs, err := consoleMetricRefs(toks)
	if err != nil {
		return "", err
	}
	if len(refs) == 0 {
		return q, nil
	}
	refIDs := make([]int64, len(refs))
	var ids []int64
	seen := map[int64]bool{}
	for i, r := range refs {
		m, err := s.GetMetricByName(r.name)
		if errors.Is(err, ErrNotFound) {
			return "", fmt.Errorf("no metric named %q", r.name)
		}
		if err != nil {
			return "", fmt.Errorf("couldn't read the metric %q: %w", r.name, err)
		}
		refIDs[i] = m.ID
		if !seen[m.ID] {
			seen[m.ID] = true
			ids = append(ids, m.ID)
		}
	}
	if err := s.gateValueRead(ValueReadRequest{Grain: GrainPlayer, MetricIDs: ids}); err != nil {
		return "", err
	}
	cfg, err := s.GetConfig()
	if err != nil {
		return "", err
	}
	out := q
	for i := len(refs) - 1; i >= 0; i-- {
		r := refs[i]
		out = out[:r.start] + consoleMetricSQL(refIDs[i], cfg.RuleVersion) + out[r.end:]
	}
	return out, nil
}

// consoleMetricSQL is the subquery a console metric('name') becomes: the
// career bucket's fresh rows of one metric (freshValueSQL's scopePlayer with
// no steam bind), projected to subject_key, dim and value. The metric id is
// written as an integer literal, so the statement carries no arguments.
func consoleMetricSQL(id int64, ruleVersion int) string {
	q, _ := freshValueSQL(freshRead{
		scope: scopePlayer,
		rule:  literalVal(fmt.Sprint(ruleVersion)),
	})
	return "(SELECT subject_key, dim, value FROM (" + q + ") WHERE metric_id = " + fmt.Sprint(id) + ")"
}
