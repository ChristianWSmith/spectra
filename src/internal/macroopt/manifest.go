package macroopt

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// The machine-readable manifest (spec §6): the proposed macro dictionary
// and the proposed expression of every metric — a concrete, reproducible
// target for the integration pass — plus scores, residuals, statistics and
// the reconstruction results. The format is plain JSON with ordered arrays
// (no timestamps, no durations), so identical input and config produce an
// identical file (spec §7).

// Manifest is the machine-readable output document.
type Manifest struct {
	Tool           string              `json:"tool"`
	Corpus         CorpusInfo          `json:"corpus"`
	Config         ConfigSnapshot      `json:"config"`
	Stats          StatsSnapshot       `json:"stats"`
	Representation *RepresentationSnap `json:"representation,omitempty"`
	Validation     ValidationSnap      `json:"validation"`
	Macros         []MacroEntry        `json:"macros"`
	Metrics        []MetricEntry       `json:"metrics"`
	Residuals      []rejectRecord      `json:"residuals"`
}

// CorpusInfo names what was analyzed.
type CorpusInfo struct {
	Metrics       int `json:"metrics"`
	ExpandedBytes int `json:"expandedBytes"`
	SeedExprBytes int `json:"seedExprBytes"`
}

// ConfigSnapshot is the run's configuration (reproduction input).
type ConfigSnapshot struct {
	MinOccurrences   int `json:"minOccurrences"`
	MinFragmentChars int `json:"minFragmentChars"`
	MinFixedTokens   int `json:"minFixedTokens"`
	MinFixedChars    int `json:"minFixedChars"`
	MaxParams        int `json:"maxParams"`
	MaxArgTokens     int `json:"maxArgTokens"`
	WindowSpan       int `json:"windowSpan"`
	MacroPenalty     int `json:"macroPenalty"`
	MinNetSavings    int `json:"minNetSavings"`
	MaxMacros        int `json:"maxMacros"`
	MaxIterations    int `json:"maxIterations"`
}

// StatsSnapshot is the overall optimization statistics (spec §6).
type StatsSnapshot struct {
	OriginalBytes         int     `json:"originalBytes"`
	OptimizedBytes        int     `json:"optimizedBytes"`
	SavingsBytes          int     `json:"savingsBytes"`
	CompressionRatio      float64 `json:"compressionRatio"`
	MacrosDiscovered      int     `json:"macrosDiscovered"`
	ParameterizedMacros   int     `json:"parameterizedMacros"`
	MacroInvocationSites  int     `json:"macroInvocationSites"`
	Iterations            int     `json:"iterations"`
	ResidualsFound        int     `json:"residualsFound"`
	ResidualsReported     int     `json:"residualsReported"`
	SearchBoundsHit       bool    `json:"searchBoundsHit"`
	PatternsRefusedParams int     `json:"patternsRefusedMaxParams"`
	PatternsRefusedSpan   int     `json:"patternsRefusedArgSpan"`
}

// ValidationSnap is the reconstruction validation result (spec §7).
type ValidationSnap struct {
	OK       bool                `json:"ok"`
	Checked  int                 `json:"checked"`
	Failures []ValidationFailure `json:"failures"`
}

// MacroEntry is one provisional macro: its definition, parameters and
// usage (spec §6: provisional macro definitions, parameters, occurrence
// locations, scores).
type MacroEntry struct {
	ID                  string       `json:"id"`
	Kind                string       `json:"kind"` // literal | parameterized
	Definition          string       `json:"definition"`
	Parameters          []ParamEntry `json:"parameters,omitempty"`
	DefinitionBytes     int          `json:"definitionBytes"`
	Occurrences         int          `json:"occurrences"`
	EstimatedNetSavings int          `json:"estimatedNetSavings"`
	DefinitionRefs      int          `json:"definitionReferences"`
	Usage               []UsageEntry `json:"usage"`
}

// ParamEntry describes one parameter of a proposed macro.
type ParamEntry struct {
	Index        int    `json:"index"`
	Placeholder  string `json:"placeholder"`
	MaxArgTokens int    `json:"maxArgTokensObserved"`
}

// UsageEntry is a macro's per-metric invocation count.
type UsageEntry struct {
	Metric string `json:"metric"`
	Count  int    `json:"count"`
}

// MetricEntry is one metric's original and proposed representation with
// every macro occurrence located in both (spec §6).
type MetricEntry struct {
	Name           string            `json:"name"`
	SeedExpr       string            `json:"seedExpr"`
	OriginalBytes  int               `json:"originalBytes"`
	OptimizedBytes int               `json:"optimizedBytes"`
	Original       string            `json:"original"`
	Optimized      string            `json:"optimized"`
	Occurrences    []OccurrenceEntry `json:"occurrences"`
}

// OccurrenceEntry locates one macro invocation in a metric.
type OccurrenceEntry struct {
	Macro          string   `json:"macro"`
	OriginalStart  int      `json:"originalStart"`
	OriginalEnd    int      `json:"originalEnd"`
	OptimizedStart int      `json:"optimizedStart"`
	OptimizedEnd   int      `json:"optimizedEnd"`
	ReplacedText   string   `json:"replacedText"`
	Invocation     string   `json:"invocation"`
	Args           []string `json:"args,omitempty"`
}

// BuildManifest assembles the manifest from the settled optimizer.
func (o *Optimizer) BuildManifest(fails []ValidationFailure) *Manifest {
	// Per-macro usage from the final expressions: top-level invocation
	// sites, references carried inside arguments, and references from
	// other definitions.
	usage := map[string]map[string]int{}
	bump := func(id, metric string) {
		if usage[id] == nil {
			usage[id] = map[string]int{}
		}
		usage[id][metric]++
	}
	for _, d := range o.docs {
		for _, site := range scanInvocations(d.text, o.byID) {
			bump(site.id, d.name)
			for _, nested := range site.nested {
				bump(nested, d.name)
			}
		}
	}
	for _, m := range o.macros {
		for _, ref := range scanInvocations(m.Definition, o.byID) {
			bump(ref.id, "")
			for _, nested := range ref.nested {
				bump(nested, "")
			}
		}
	}

	originalBytes, optimizedBytes := 0, 0
	seedBytes := 0
	sites := 0
	metrics := make([]MetricEntry, 0, len(o.docs))
	for _, d := range o.docs {
		originalBytes += len(d.orig)
		optimizedBytes += len(d.text)
		seedBytes += len(d.seedExpr)
		var occs []OccurrenceEntry
		for _, site := range scanInvocations(d.text, o.byID) {
			os, oe := d.origRange(site.start, site.end)
			entry := OccurrenceEntry{
				Macro:          site.id,
				OriginalStart:  os,
				OriginalEnd:    oe,
				OptimizedStart: site.start,
				OptimizedEnd:   site.end,
				ReplacedText:   d.orig[os:oe],
				Invocation:     d.text[site.start:site.end],
				Args:           site.args,
			}
			occs = append(occs, entry)
			sites++
		}
		if occs == nil {
			occs = []OccurrenceEntry{}
		}
		metrics = append(metrics, MetricEntry{
			Name:           d.name,
			SeedExpr:       d.seedExpr,
			OriginalBytes:  len(d.orig),
			OptimizedBytes: len(d.text),
			Original:       d.orig,
			Optimized:      d.text,
			Occurrences:    occs,
		})
	}

	macros := make([]MacroEntry, 0, len(o.macros))
	paramCount := 0
	for _, m := range o.macros {
		entry := MacroEntry{
			ID:                  m.ID,
			Kind:                "literal",
			Definition:          m.Definition,
			DefinitionBytes:     len(m.Definition),
			EstimatedNetSavings: o.netByMacro[m.ID],
		}
		if m.Params > 0 {
			entry.Kind = "parameterized"
			paramCount++
			for p := 1; p <= m.Params; p++ {
				entry.Parameters = append(entry.Parameters, ParamEntry{
					Index:       p,
					Placeholder: fmt.Sprintf("{{%d}}", p),
				})
			}
		}
		perMetric := usage[m.ID]
		for metric, n := range perMetric {
			if metric == "" {
				entry.DefinitionRefs += n
				continue
			}
			entry.Usage = append(entry.Usage, UsageEntry{Metric: metric, Count: n})
			entry.Occurrences += n
		}
		sort.Slice(entry.Usage, func(i, j int) bool { return entry.Usage[i].Metric < entry.Usage[j].Metric })
		macros = append(macros, entry)
	}

	ratio := 0.0
	if originalBytes > 0 {
		ratio = float64(originalBytes-optimizedBytes) / float64(originalBytes)
	}
	// The headline comparison: both catalogs priced by the one accounting
	// (cost.go). A capture failure is recorded, never silently skipped —
	// Run refuses to report a comparison it could not compute.
	rep, repErr := o.representation()
	if repErr != nil {
		rep = &RepresentationSnap{CaptureError: repErr.Error()}
	}
	rep.ExpandedSQLBytes = originalBytes
	residuals := o.rejects
	if residuals == nil {
		residuals = []rejectRecord{}
	}
	return &Manifest{
		Tool:   "macroopt",
		Corpus: CorpusInfo{Metrics: len(o.docs), ExpandedBytes: originalBytes, SeedExprBytes: seedBytes},
		Config: ConfigSnapshot{
			MinOccurrences: o.cfg.MinOccurrences, MinFragmentChars: o.cfg.MinFragmentChars,
			MinFixedTokens: o.cfg.MinFixedTokens, MinFixedChars: o.cfg.MinFixedChars,
			MaxParams: o.cfg.MaxParams, MaxArgTokens: o.cfg.MaxArgTokens,
			WindowSpan: o.cfg.WindowSpan, MacroPenalty: o.cfg.MacroPenalty,
			MinNetSavings: o.cfg.MinNetSavings, MaxMacros: o.cfg.MaxMacros,
			MaxIterations: o.cfg.MaxIterations,
		},
		Stats: StatsSnapshot{
			OriginalBytes:         originalBytes,
			OptimizedBytes:        optimizedBytes,
			SavingsBytes:          originalBytes - optimizedBytes,
			CompressionRatio:      ratio,
			MacrosDiscovered:      len(o.macros),
			ParameterizedMacros:   paramCount,
			MacroInvocationSites:  sites,
			Iterations:            o.stats.iterations,
			ResidualsFound:        o.stats.rejectsTotal,
			ResidualsReported:     len(residuals),
			SearchBoundsHit:       len(o.macros) >= o.cfg.MaxMacros || o.stats.iterations >= o.cfg.MaxIterations,
			PatternsRefusedParams: o.stats.patternsRefusedMaxParams,
			PatternsRefusedSpan:   o.stats.slotsRefusedSpan,
		},
		Representation: rep,
		Validation:     ValidationSnap{OK: len(fails) == 0, Checked: len(o.docs), Failures: fails},
		Macros:         macros,
		Metrics:        metrics,
		Residuals:      residuals,
	}
}

// invocationSite is one top-level macro invocation found in a text.
type invocationSite struct {
	id     string
	start  int
	end    int
	args   []string // raw (unescaped) argument texts
	nested []string // macro ids referenced from inside the arguments
}

// scanInvocations walks a text for top-level invocations of known macros,
// collecting each site's raw arguments and any macro ids those arguments
// carry (escaped there, but real references after substitution).
func scanInvocations(text string, macros map[string]*proposedMacro) []invocationSite {
	var out []invocationSite
	for i := 0; i+1 < len(text); i++ {
		if text[i] != '{' || text[i+1] != '{' {
			continue
		}
		name, args, end, ok := parseInvocation(text, i)
		if !ok {
			continue
		}
		_, known := macros[name]
		if !known {
			continue
		}
		site := invocationSite{id: name, start: i, end: end}
		for _, a := range args {
			raw := unescapeArg(a)
			site.args = append(site.args, raw)
			for _, nested := range scanInvocations(raw, macros) {
				site.nested = append(site.nested, nested.id)
			}
		}
		out = append(out, site)
		i = end - 1
	}
	return out
}

// Marshal renders the manifest deterministically.
func (m *Manifest) Marshal() ([]byte, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}
