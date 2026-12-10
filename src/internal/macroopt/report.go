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
	_, _ = fmt.Fprintf(w, "Metrics analyzed:            %d\n", m.Corpus.Metrics)
	_, _ = fmt.Fprintf(w, "Original total SQL size:     %s\n", bytes(s.OriginalBytes))
	_, _ = fmt.Fprintf(w, "Optimized total SQL size:    %s\n", bytes(s.OptimizedBytes))
	_, _ = fmt.Fprintf(w, "Compression:                 %.1f%% smaller (%s saved)\n",
		s.CompressionRatio*100, bytes(s.SavingsBytes))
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
