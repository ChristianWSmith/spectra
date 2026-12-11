package macroopt

import (
	"sort"
	"strconv"
)

// Candidate scoring and selection (spec §4): every candidate is scored on
// actual net representation savings — bytes of fragment text replaced,
// minus every invocation and argument it costs, minus the definition
// itself, minus the macro-count penalty — and the best net wins. The
// three cost buckets are separately weighted (DefWeight, InvWeight,
// ArgWeight; the default 1 is exact byte identity), the penalty is flat
// and unweighted, and the savings floor is a gate rather than a term. A
// ready candidate carries everything extraction needs, or a rejection
// reason when it must not be extracted (keyword-only, too short, too
// generic, inconsistent text).

// readyCand is a finalized, scored candidate.
type readyCand struct {
	c        *candidate
	key      string
	cells    []patCell // canonical cells (literal: one fixed cell)
	params   int       // parameter count; 0 for literal macros
	def      string    // definition text: fragments with {{k}} placeholders
	defLen   int
	refDoc   int
	refStart int
	occs     []candOcc // validated, non-overlapping occurrences
	fragLen  []int     // fragment bytes per occurrence
	net      int       // weighted net savings (bytes at the default weights, before the selection floor)
	reject   string    // structural rejection reason; "" when viable
}

// finalizeAll finalizes and scores every discovered candidate, routing
// structural rejections to their own list with their reason.
func (o *Optimizer) finalizeAll(cands []*candidate) ([]*readyCand, []rejectRecord) {
	ready := make([]*readyCand, 0, len(cands))
	var rejects []rejectRecord
	for _, c := range cands {
		rc := o.finalize(c)
		if rc.reject != "" {
			rejects = append(rejects, o.rejectRecord(rc, rc.reject))
			continue
		}
		ready = append(ready, rc)
	}
	return ready, rejects
}

// finalize turns one discovered candidate into a scored ready candidate.
func (o *Optimizer) finalize(c *candidate) *readyCand {
	occs := make([]candOcc, len(c.occs))
	copy(occs, c.occs)
	sort.Slice(occs, func(i, j int) bool {
		if occs[i].doc != occs[j].doc {
			return occs[i].doc < occs[j].doc
		}
		return occs[i].start < occs[j].start
	})
	ref := occs[0]
	rc := &readyCand{
		c: c, key: c.key, cells: c.cells, refDoc: ref.doc, refStart: ref.start,
	}
	for _, cell := range c.cells {
		if !cell.fixed && cell.col+1 > rc.params {
			rc.params = cell.col + 1
		}
	}
	// The definition comes from the reference occurrence: fixed cells are
	// byte-equal across occurrences by construction, slots become {{k}}.
	refDoc := o.docs[ref.doc]
	var def []byte
	for _, cell := range c.cells {
		if cell.fixed {
			def = append(def, cellText(refDoc, ref.start, cell)...)
		} else {
			def = append(def, '{', '{')
			def = append(def, strconv.Itoa(cell.col+1)...)
			def = append(def, '}', '}')
		}
	}
	rc.def = string(def)
	rc.defLen = len(rc.def)

	// Validate: every occurrence's fixed cells must be byte-equal to the
	// reference (literal candidates can differ in whitespace between
	// token-identical occurrences — such text cannot be one macro).
	valid := make([]candOcc, 0, len(occs))
	for _, occ := range occs {
		d := o.docs[occ.doc]
		ok := true
		for _, cell := range c.cells {
			if cell.fixed && cellText(d, occ.start, cell) != cellText(refDoc, ref.start, cell) {
				ok = false
				break
			}
		}
		if ok {
			valid = append(valid, occ)
		}
	}
	if len(valid) < o.cfg.MinOccurrences {
		if len(valid) < len(occs) {
			rc.reject = "fragment-text-varies"
		} else {
			rc.reject = "self-overlapping-occurrences"
		}
		rc.occs = occs
		rc.fragLen = o.fragLens(rc, occs)
		rc.net = o.netScore(rc, occs)
		return rc
	}
	// Self-overlap resolution: occurrences of one candidate may overlap
	// each other; keep the leftmost non-overlapping set so shared bytes are
	// never counted twice (spec §9: overlapping candidate fragments).
	kept := resolveSelfOverlap(valid, c.L)
	rc.occs = kept
	rc.fragLen = o.fragLens(rc, kept)
	rc.net = o.netScore(rc, kept)

	// Structural filters (spec §4: avoid pathological extraction).
	if keywordOnly(Tokenize(rc.def)) {
		rc.reject = "keyword-only"
		return rc
	}
	if c.literal {
		if rc.defLen < o.cfg.MinFragmentChars {
			rc.reject = "too-short"
		}
		return rc
	}
	fixedTokens, fixedChars := 0, 0
	for _, cell := range c.cells {
		if cell.fixed {
			fixedTokens += cell.e - cell.s
			fixedChars += len(cellText(refDoc, ref.start, cell))
		}
	}
	if fixedTokens < o.cfg.MinFixedTokens || fixedChars < o.cfg.MinFixedChars {
		rc.reject = "insufficient-fixed-structure"
	}
	return rc
}

// resolveSelfOverlap keeps the leftmost non-overlapping occurrences of one
// candidate (token-aligned; a later occurrence starting before the previous
// one's end would double-count the shared bytes).
func resolveSelfOverlap(occs []candOcc, L int) []candOcc {
	kept := make([]candOcc, 0, len(occs))
	lastEnd := -1
	lastDocIdx := -1
	for _, occ := range occs {
		if occ.doc == lastDocIdx && occ.start < lastEnd {
			continue
		}
		kept = append(kept, occ)
		lastDocIdx = occ.doc
		lastEnd = occ.start + L
	}
	return kept
}

// fragLens is each occurrence's fragment size in bytes.
func (o *Optimizer) fragLens(rc *readyCand, occs []candOcc) []int {
	out := make([]int, len(occs))
	for i, occ := range occs {
		d := o.docs[occ.doc]
		out[i] = len(windowText(d, occ.start, rc.c.L))
	}
	return out
}

// netScore is the candidate's net savings (spec §4's conceptual model):
// original representation cost minus optimized representation cost, where
// the optimized side pays one invocation per occurrence (identifier and
// separators), its argument texts, the definition once, and the
// macro-count penalty. The three cost buckets are multiplied by
// DefWeight, InvWeight and ArgWeight; every weight at its default 1
// reproduces the plain byte arithmetic exactly
// (TestCostWeightsAreIdentityAtDefault), and away from 1 the result is
// weighted points rather than bytes — the report's estimated-net figures
// then read as points, while the headline accounting (cost.go's Measure,
// the adoption decision) is never weighted.
func (o *Optimizer) netScore(rc *readyCand, occs []candOcc) int {
	idLen := len(o.nextID()) + 4 // "{{" + id + "}}"
	savings, invBytes, argBytes := 0, 0, 0
	for i, occ := range occs {
		inv := idLen
		if rc.params > 0 {
			d := o.docs[occ.doc]
			args := argsAt(d, occ.start, rc.cells, rc.params)
			inv += 1 + (rc.params - 1) // colon after name, colons between args
			for _, a := range args {
				argBytes += len(escapeArg(a))
			}
		}
		invBytes += inv
		savings += rc.fragLen[i]
	}
	return savings - o.cfg.InvWeight*invBytes - o.cfg.ArgWeight*argBytes -
		o.cfg.DefWeight*rc.defLen - o.cfg.MacroPenalty
}

// argsAt collects the raw argument texts of one window in canonical order.
func argsAt(d *doc, start int, cells []patCell, params int) []string {
	args := make([]string, params)
	seen := make([]bool, params)
	for _, c := range cells {
		if c.fixed || seen[c.col] {
			continue
		}
		args[c.col] = cellText(d, start, c)
		seen[c.col] = true
	}
	return args
}

// rejectRecord shapes a rejected candidate for the residual report.
func (o *Optimizer) rejectRecord(rc *readyCand, reason string) rejectRecord {
	metricSet := map[string]bool{}
	for _, occ := range rc.occs {
		metricSet[o.docs[occ.doc].name] = true
	}
	metrics := make([]string, 0, len(metricSet))
	for m := range metricSet {
		metrics = append(metrics, m)
	}
	sort.Strings(metrics)
	return rejectRecord{
		Text:          rc.def,
		Occurrences:   len(rc.occs),
		Metrics:       metrics,
		Reason:        reason,
		WouldSave:     rc.net,
		Parameterized: !rc.c.literal,
	}
}
