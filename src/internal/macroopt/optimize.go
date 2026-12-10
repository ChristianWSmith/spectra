package macroopt

import (
	"fmt"
	"sort"
	"strings"
)

// doc is one metric's working copy during optimization. orig is the ground
// truth (the production expansion) and never changes; text/toks are the
// working representation the greedy loop rewrites. The origLo/origHi arrays
// map every byte of the working text back to the byte range it came from in
// orig, so a proposed occurrence can report its location in the original
// SQL no matter how many earlier extractions shifted things around.
type doc struct {
	name string
	// seedExpr is the metric's macro-bearing expr, carried for the
	// manifest so the integration pass sees both representations.
	seedExpr string
	orig     string
	text     string
	toks     []Token
	// origLo[i], origHi[i]: the half-open range in orig that working byte
	// i belongs to. A byte of original text maps to itself; a byte of an
	// inserted invocation maps into the original range the invocation
	// replaced (partitioned across the invocation, so any length ratio
	// round-trips).
	origLo []int32
	origHi []int32
}

// repl is one replacement in a doc's current text: [start, end) becomes text.
type repl struct {
	start, end int
	text       string
}

func newDoc(m MetricDoc) *doc {
	d := &doc{name: m.Name, seedExpr: m.SeedExpr, orig: m.Expanded, text: m.Expanded}
	d.toks = Tokenize(d.text)
	d.origLo = make([]int32, len(d.text))
	d.origHi = make([]int32, len(d.text))
	for i := range d.origLo {
		d.origLo[i] = int32(i)
		d.origHi[i] = int32(i + 1)
	}
	return d
}

// origRange returns the half-open range in the original SQL that the
// working range [start, end) came from.
func (d *doc) origRange(start, end int) (int, int) {
	if start < 0 || end <= start || end > len(d.text) {
		return 0, 0
	}
	return int(d.origLo[start]), int(d.origHi[end-1])
}

// applyRepls rewrites the doc's text with disjoint replacements (sorted by
// start), refreshes the tokenizer and rewrites the origin map.
func (d *doc) applyRepls(repls []repl) {
	if len(repls) == 0 {
		return
	}
	sort.Slice(repls, func(i, j int) bool { return repls[i].start < repls[j].start })
	var b strings.Builder
	b.Grow(len(d.text))
	newLo := make([]int32, 0, len(d.text))
	newHi := make([]int32, 0, len(d.text))
	copyBytes := func(from, to int) {
		b.WriteString(d.text[from:to])
		newLo = append(newLo, d.origLo[from:to]...)
		newHi = append(newHi, d.origHi[from:to]...)
	}
	pos := 0
	for _, r := range repls {
		if r.start < pos {
			continue // defensive: overlaps were resolved before this point
		}
		copyBytes(pos, r.start)
		os, oe := d.origRange(r.start, r.end)
		for k := 0; k < len(r.text); k++ {
			lo := os + (oe-os)*k/len(r.text)
			hi := os + (oe-os)*(k+1)/len(r.text)
			newLo = append(newLo, int32(lo))
			newHi = append(newHi, int32(hi))
		}
		b.WriteString(r.text)
		pos = r.end
	}
	copyBytes(pos, len(d.text))
	d.text = b.String()
	d.toks = Tokenize(d.text)
	d.origLo = newLo
	d.origHi = newHi
}

// cellText is the exact source text one pattern cell covers in the window
// starting at token start: a fixed cell's bytes are the fragment's bytes
// (including the whitespace before it, except a window's first cell), which
// is what makes fixed-cell equality byte equality — reconstruction never
// depends on reformatting.
func cellText(d *doc, start int, c patCell) string {
	lo := d.toks[start+c.s].Start
	if c.s > 0 {
		lo = d.toks[start+c.s-1].End
	}
	hi := d.toks[start+c.e-1].End
	return d.text[lo:hi]
}

// windowText is the fragment text of a window of L tokens.
func windowText(d *doc, start, L int) string {
	return d.text[d.toks[start].Start:d.toks[start+L-1].End]
}

// Optimizer runs the greedy macro search over a corpus.
type Optimizer struct {
	cfg        Config
	docs       []*doc
	macros     []*proposedMacro
	byID       map[string]*proposedMacro
	netByMacro map[string]int // provisional id → net savings at extraction
	rejects    []rejectRecord
	stats      runStats
}

type runStats struct {
	iterations int
	// patternsRefusedMaxParams and slotsRefusedSpan count parameterized
	// patterns the group builder refused on the bounded search's limits
	// (spec §3) — reported so the bounds' effect is visible.
	patternsRefusedMaxParams int
	slotsRefusedSpan         int
	groupsRefused            int
	seedsUsed                int
	rejectsTotal             int
}

// rejectRecord is a repeated fragment the optimizer saw but did not
// extract, with why — the spec §5 residual report.
type rejectRecord struct {
	Text          string   `json:"text"`
	Occurrences   int      `json:"occurrences"`
	Metrics       []string `json:"metrics"`
	Reason        string   `json:"reason"`
	WouldSave     int      `json:"wouldSaveBytes"`
	Parameterized bool     `json:"parameterized"`
}

// New builds an optimizer over the corpus.
func New(docs []MetricDoc, cfg Config) *Optimizer {
	o := &Optimizer{cfg: cfg, byID: map[string]*proposedMacro{}, netByMacro: map[string]int{}}
	for _, m := range docs {
		o.docs = append(o.docs, newDoc(m))
	}
	return o
}

// nextID is the id the next extracted macro receives (provisional ids are
// assigned in extraction order — deterministic, spec §7).
func (o *Optimizer) nextID() string {
	return fmt.Sprintf("opt_%03d", len(o.macros)+1)
}

// Optimize runs the greedy loop to its stopping condition: no candidate
// with positive net value under the configured scoring model (spec §4/§5).
// It returns the accumulated rejects from the settled corpus.
func (o *Optimizer) Optimize() []rejectRecord {
	for i := 0; i < o.cfg.MaxIterations; i++ {
		if !o.extractOne() {
			break
		}
		o.stats.iterations++
	}
	// The corpus is settled: run discovery one final time so every
	// repeated fragment still present is reported with its reason
	// (spec §5 — visibility into missed opportunities).
	cands := o.discover()
	ready, rejects := o.finalizeAll(cands)
	o.rejects = append(o.rejects, rejects...)
	sortReady(ready)
	boundHit := len(o.macros) >= o.cfg.MaxMacros || o.stats.iterations >= o.cfg.MaxIterations
	for _, rc := range ready {
		reason := "below-minimum-net-savings"
		if boundHit && rc.net >= o.cfg.MinNetSavings {
			reason = "search-bound-reached"
		}
		o.rejects = append(o.rejects, o.rejectRecord(rc, reason))
	}
	sort.Slice(o.rejects, func(i, j int) bool {
		if o.rejects[i].WouldSave != o.rejects[j].WouldSave {
			return o.rejects[i].WouldSave > o.rejects[j].WouldSave
		}
		return o.rejects[i].Text < o.rejects[j].Text
	})
	o.stats.rejectsTotal = len(o.rejects)
	if len(o.rejects) > o.cfg.MaxResiduals {
		o.rejects = diverseResiduals(o.rejects, o.cfg.MaxResiduals)
	}
	return o.rejects
}

// diverseResiduals caps the residual list while keeping every rejection
// reason visible: the best candidate of each reason is kept first, the
// rest is filled by would-save rank, and the result is re-ranked. A reason
// that only ever appears low in the savings order must not vanish from the
// report (spec §5 — visibility into missed opportunities).
func diverseResiduals(rejects []rejectRecord, cap int) []rejectRecord {
	kept := make([]rejectRecord, 0, cap)
	seen := map[int]bool{}
	// First: the top-ranked occurrence of every reason.
	reasonTaken := map[string]bool{}
	for i, r := range rejects {
		if reasonTaken[r.Reason] {
			continue
		}
		reasonTaken[r.Reason] = true
		seen[i] = true
		kept = append(kept, r)
	}
	// Then fill the remaining slots in would-save order.
	for i, r := range rejects {
		if len(kept) >= cap {
			break
		}
		if seen[i] {
			continue
		}
		kept = append(kept, r)
	}
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].WouldSave != kept[j].WouldSave {
			return kept[i].WouldSave > kept[j].WouldSave
		}
		return kept[i].Text < kept[j].Text
	})
	return kept
}

// extractOne discovers candidates on the current corpus, finalizes and
// scores them, and extracts the best worthwhile one. It reports whether an
// extraction happened.
func (o *Optimizer) extractOne() bool {
	cands := o.discover()
	ready, _ := o.finalizeAll(cands)
	sortReady(ready)
	if len(ready) == 0 {
		return false
	}
	if rc := ready[0]; rc.net < o.cfg.MinNetSavings {
		return false // sorted by net: nothing below the first is worth more
	} else {
		o.extract(rc)
	}
	return true
}

// sortReady orders candidates for selection: net savings first, then the
// canonical pattern key, so ties break identically on every run.
func sortReady(ready []*readyCand) {
	sort.Slice(ready, func(i, j int) bool {
		if ready[i].net != ready[j].net {
			return ready[i].net > ready[j].net
		}
		return ready[i].key < ready[j].key
	})
}

// extract introduces the provisional macro for one finalized candidate and
// rewrites every occurrence in the working corpus.
func (o *Optimizer) extract(rc *readyCand) {
	id := o.nextID()
	byDoc := make([][]repl, len(o.docs))
	for _, occ := range rc.occs {
		d := o.docs[occ.doc]
		lo := d.toks[occ.start].Start
		hi := d.toks[occ.start+rc.c.L-1].End
		args := o.argsFor(rc, occ)
		escaped := make([]string, len(args))
		for i, a := range args {
			escaped[i] = escapeArg(a)
		}
		byDoc[occ.doc] = append(byDoc[occ.doc], repl{lo, hi, invocation(id, escaped)})
	}
	for i, repls := range byDoc {
		o.docs[i].applyRepls(repls)
	}
	m := &proposedMacro{ID: id, Definition: rc.def, Params: rc.params}
	o.macros = append(o.macros, m)
	o.byID[id] = m
	o.netByMacro[id] = rc.net
}

// argsFor returns the raw (unescaped) argument texts of one occurrence,
// in canonical parameter order.
func (o *Optimizer) argsFor(rc *readyCand, occ candOcc) []string {
	if rc.params == 0 {
		return nil
	}
	d := o.docs[occ.doc]
	args := make([]string, rc.params)
	seen := make([]bool, rc.params)
	for _, c := range rc.cells {
		if c.fixed {
			continue
		}
		if !seen[c.col] {
			args[c.col] = cellText(d, occ.start, c)
			seen[c.col] = true
		}
	}
	return args
}
