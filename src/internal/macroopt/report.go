package macroopt

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// Report writes the human-readable report (spec §6): what was analyzed,
// what the proposal saves, what each macro is worth, what was left
// unabstracted and why, and the reconstruction verdict.

// Report writes the report for one run.
func (o *Optimizer) Report(w io.Writer, m *Manifest, fails []ValidationFailure, runtime time.Duration) {
	s := m.Stats
	_, _ = fmt.Fprintf(w, "SQL macro optimizer — builtin metric catalog\n")
	_, _ = fmt.Fprintf(w, "=============================================\n\n")

	// The headline: both catalogs priced by the one accounting (cost.go),
	// proposed against today. The expanded-SQL figures follow as an
	// explicitly labelled reference — they cannot change, so they are not
	// a saving.
	if r := m.Representation; r != nil && r.CaptureError == "" {
		t, p := r.Today, r.Proposed
		_, _ = fmt.Fprintf(w, "Catalog representation cost — proposed vs today (identical accounting)\n")
		_, _ = fmt.Fprintf(w, "-----------------------------------------------------------------------\n")
		_, _ = fmt.Fprintf(w, "%-33s %15s %16s\n", "", "today's catalog", "proposed catalog")
		row := func(label string, tv, pv int) {
			_, _ = fmt.Fprintf(w, "  %-31s %15s %16s\n", label, bytes(tv), bytes(pv))
		}
		row("statements", t.Statements, p.Statements)
		row("plain SQL", t.PlainSQL, p.PlainSQL)
		row("invocations", t.Invocations, p.Invocations)
		row("arguments", t.Arguments, p.Arguments)
		row("parameter separators", t.ParamSeparators, p.ParamSeparators)
		row("definitions", t.Definitions, p.Definitions)
		row("parameter slots {{k}}", t.ParamSlots, p.ParamSlots)
		row("TOTAL", t.Total, p.Total)
		_, _ = fmt.Fprintf(w, "\n  savings vs today's catalog:  %s (%+.1f%%)", bytes(r.SavedBytes), r.SavedRatio*100)
		if r.SavedBytes < 0 {
			_, _ = fmt.Fprintf(w, " — the proposal costs more than today's catalog")
		}
		_, _ = fmt.Fprintf(w, "\n  scope: %d statements + %d definitions (today) vs %d statements + %d definitions (proposal)\n",
			t.StatementCount, t.DefinitionCount, p.StatementCount, p.DefinitionCount)
		_, _ = fmt.Fprintf(w, "\nReference — fully expanded SQL (NOT a saving):\n")
		_, _ = fmt.Fprintf(w, "  %s before and after — every metric must reconstruct byte for byte,\n",
			bytes(r.ExpandedSQLBytes))
		_, _ = fmt.Fprintf(w, "  so this figure is identical by construction and cannot move.\n")
	}

	_, _ = fmt.Fprintf(w, "\nMetrics analyzed:            %d\n", m.Corpus.Metrics)
	_, _ = fmt.Fprintf(w, "Macros discovered:           %d (%d parameterized, %d literal)\n",
		s.MacrosDiscovered, s.ParameterizedMacros, s.MacrosDiscovered-s.ParameterizedMacros)
	_, _ = fmt.Fprintf(w, "Invocation sites:            %d\n", s.MacroInvocationSites)
	_, _ = fmt.Fprintf(w, "Iterations:                  %d\n", s.Iterations)
	if s.SearchBoundsHit {
		_, _ = fmt.Fprintf(w, "NOTE: a search bound stopped the loop before the corpus was exhausted.\n")
	}

	if len(m.Macros) > 0 {
		_, _ = fmt.Fprintf(w, "\nMacro usage frequency (most used first)\n")
		_, _ = fmt.Fprintf(w, "---------------------------------------\n")
		byUsage := append([]MacroEntry{}, m.Macros...)
		sort.Slice(byUsage, func(i, j int) bool {
			if byUsage[i].Occurrences != byUsage[j].Occurrences {
				return byUsage[i].Occurrences > byUsage[j].Occurrences
			}
			return byUsage[i].ID < byUsage[j].ID
		})
		n := 15
		if len(byUsage) < n {
			n = len(byUsage)
		}
		for _, e := range byUsage[:n] {
			_, _ = fmt.Fprintf(w, "  %-9s %4d uses   %s\n", e.ID, e.Occurrences, prefix(e.Definition, 60))
		}

		_, _ = fmt.Fprintf(w, "\nLargest individual savings (estimated net bytes)\n")
		_, _ = fmt.Fprintf(w, "-----------------------------------------------\n")
		byNet := append([]MacroEntry{}, m.Macros...)
		sort.Slice(byNet, func(i, j int) bool {
			if byNet[i].EstimatedNetSavings != byNet[j].EstimatedNetSavings {
				return byNet[i].EstimatedNetSavings > byNet[j].EstimatedNetSavings
			}
			return byNet[i].ID < byNet[j].ID
		})
		n = 15
		if len(byNet) < n {
			n = len(byNet)
		}
		for _, e := range byNet[:n] {
			_, _ = fmt.Fprintf(w, "  %-9s %8d bytes over %4d uses  %s\n",
				e.ID, e.EstimatedNetSavings, e.Occurrences, prefix(e.Definition, 52))
		}
	}

	_, _ = fmt.Fprintf(w, "\nRepeated fragments left unabstracted: %d", len(m.Residuals))
	if m.Stats.ResidualsFound > len(m.Residuals) {
		_, _ = fmt.Fprintf(w, " (of %d found; the rest scored lower)", m.Stats.ResidualsFound)
	}
	_, _ = fmt.Fprintf(w, "\n-------------------------------------\n")
	reasons := map[string]int{}
	for _, r := range m.Residuals {
		reasons[r.Reason]++
	}
	reasonNames := make([]string, 0, len(reasons))
	for k := range reasons {
		reasonNames = append(reasonNames, k)
	}
	sort.Strings(reasonNames)
	for _, k := range reasonNames {
		_, _ = fmt.Fprintf(w, "  %-34s %d\n", k, reasons[k])
	}
	n := 12
	if len(m.Residuals) < n {
		n = len(m.Residuals)
	}
	for _, r := range m.Residuals[:n] {
		_, _ = fmt.Fprintf(w, "    %s ×%d in %d metrics — %s (would save %d bytes)\n",
			prefix(r.Text, 72), r.Occurrences, len(r.Metrics), r.Reason, r.WouldSave)
	}
	if m.Stats.ResidualsFound == 0 {
		_, _ = fmt.Fprintf(w, "  none — every repeated fragment cleared the extraction bar\n")
	}

	_, _ = fmt.Fprintf(w, "\nCandidates rejected by the scoring model: %d (full list in the manifest's residuals)\n",
		m.Stats.ResidualsFound)

	_, _ = fmt.Fprintf(w, "\nValidation: ")
	if len(fails) == 0 {
		_, _ = fmt.Fprintf(w, "PASS — all %d metrics reconstruct their original SQL exactly through the production expander\n",
			m.Validation.Checked)
	} else {
		_, _ = fmt.Fprintf(w, "FAIL — %d of %d metrics do not reconstruct:\n", len(fails), m.Validation.Checked)
		for _, f := range fails {
			_, _ = fmt.Fprintf(w, "  %s: %s\n", f.Metric, f.Reason)
		}
	}
	_, _ = fmt.Fprintf(w, "Runtime: %s\n", runtime.Round(time.Millisecond))

	// The run's effective configuration, as the flags that reproduce it.
	// Values only — no timestamps, no environment — so the section is as
	// deterministic as the manifest, and it comes from configFlags, the
	// same table the command line registers.
	_, _ = fmt.Fprintf(w, "\nEffective configuration (reproduce a run with these flags)\n")
	_, _ = fmt.Fprintf(w, "---------------------------------------------------------\n")
	for _, cf := range configFlags {
		_, _ = fmt.Fprintf(w, "  -%-24s %d\n", cf.name, *cf.field(&o.cfg))
	}

	// The same configuration against analogs derived from today's
	// shipped catalog (the capture the headline prices): each option's
	// run value beside the count, min, max or sum over today's macros
	// that corresponds to it, or the reason the catalog records no such
	// number. A failed catalog measurement degrades only this section —
	// the manifest and validation above are already settled.
	rows, err := o.analogRowsFor()
	if err != nil {
		rows = make([]analogRow, 0, len(configAnalogs))
		for _, rule := range configAnalogs {
			reason := rule.reason
			if rule.derive != nil {
				reason = err.Error()
			}
			rows = append(rows, analogRow{flag: rule.flag, value: configValue(o.cfg, rule.flag), reason: reason})
		}
	}
	writeConfigAnalogs(w, rows)
}

// writeConfigAnalogs renders the configuration-analog section: every
// option's value beside its catalog analog (or the reason none exists),
// with the derivation spelled out so a reader can reproduce the number
// by hand. Rows arrive in configFlags' order; no timestamps, no map
// order — the section is as deterministic as the manifest.
func writeConfigAnalogs(w io.Writer, rows []analogRow) {
	_, _ = fmt.Fprintf(w, "\nConfiguration options vs today's catalog\n")
	_, _ = fmt.Fprintf(w, "----------------------------------------\n")
	_, _ = fmt.Fprintf(w, "Each analog is a count, min, max or sum over today's shipped macros and\n")
	_, _ = fmt.Fprintf(w, "definitions — the same capture the headline prices; \"not derivable\" states\n")
	_, _ = fmt.Fprintf(w, "what the catalog does not record. Value is this run's configuration.\n\n")
	_, _ = fmt.Fprintf(w, "  %-23s %9s %15s  %-9s  %s\n",
		"option", "value", "analog", "vs analog", "derivation")
	for _, r := range rows {
		if r.derived {
			_, _ = fmt.Fprintf(w, "  %-23s %9d %15d  %-9s  %s\n",
				"-"+r.flag, r.value, r.analog, r.compare, r.derivation)
			continue
		}
		_, _ = fmt.Fprintf(w, "  %-23s %9d %15s  %-9s  %s\n",
			"-"+r.flag, r.value, "not derivable", "", r.reason)
	}
}

// prefix shows the first n bytes of a fragment, elided with an ellipsis.
func prefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// bytes formats a byte count with thousands separators.
func bytes(n int) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s + " B"
	}
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String() + " B"
}
