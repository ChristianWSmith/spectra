package macroopt

import (
	"sort"
	"strconv"
	"strings"
)

// Candidate discovery (spec §3): SQL-aware tokenization plus repeated
// contiguous token-sequence discovery for literal macros, and bounded
// anti-unification of seed windows for parameterized ones. Everything is
// ordered deterministically — metric name, then token position, then
// canonical pattern key — so discovery order and provisional ids are
// reproducible (spec §7).

// patCell is one cell of a pattern: a token range within the candidate
// window. Fixed cells span exactly one token and their text is byte-equal
// across every occurrence; slot cells span one or more tokens and carry the
// column (parameter) index they generalize.
type patCell struct {
	s, e  int // token offsets in the window, [s, e)
	fixed bool
	col   int // parameter column (0-based) when !fixed
}

// candOcc locates one occurrence: the window's first token in the doc's
// token stream.
type candOcc struct {
	doc   int
	start int
}

// candidate is a discovered macro opportunity: a pattern (cells tiling
// [0, L)) and the windows it matches in the current corpus.
type candidate struct {
	literal bool
	key     string
	cells   []patCell
	L       int
	occs    []candOcc
}

// maxSeedTokens is the longest sequence the parameterized search uses as a
// seed anchor: beyond a few tokens the seed already is the structure, and
// window generalization adds nothing a literal candidate does not cover.
const maxSeedTokens = 8

// discover returns every candidate on the current corpus: literal first
// (they seed the parameterized search), then parameterized, deduplicated
// by canonical pattern key.
func (o *Optimizer) discover() []*candidate {
	lit, seeds := o.growLiteral()
	param := o.growParam(seeds)
	return append(lit, param...)
}

// litNode is one frequent token sequence during the literal search.
type litNode struct {
	toks      []string
	key       string
	occs      []candOcc
	dominated bool // a longer sequence covers the same occurrences
}

// gramKey joins token texts into a map key.
func gramKey(texts []string) string { return strings.Join(texts, "\x00") }

// growLiteral counts token n-grams, then grows every frequent sequence
// left and right while it stays frequent (bounded by the config's search
// caps). A sequence whose extension keeps every occurrence is dominated by
// that extension — extracting the longer fragment is strictly better — so
// only maximal-for-their-occurrence-set sequences survive as candidates.
// The frequent 2-grams double as parameterized seeds.
func (o *Optimizer) growLiteral() ([]*candidate, []*seedSeq) {
	cfg := o.cfg
	base := cfg.MinSeedTokens
	if base < 2 {
		base = 2
	}
	// Count 2-grams (parameterized seeds) and base-grams (literal search).
	n2 := map[string][]candOcc{}
	var nBase map[string][]candOcc
	if base == 2 {
		nBase = n2
	} else {
		nBase = map[string][]candOcc{}
	}
	for di, d := range o.docs {
		toks := d.toks
		for i := 0; i < len(toks); i++ {
			if i+1 < len(toks) && toks[i].Kind != TokComment && toks[i+1].Kind != TokComment {
				k := gramKey([]string{toks[i].text(d.text), toks[i+1].text(d.text)})
				n2[k] = append(n2[k], candOcc{doc: di, start: i})
			}
			if base > 2 && i+base <= len(toks) && windowFreeOfComments(toks, i, base) {
				texts := make([]string, base)
				for j := 0; j < base; j++ {
					texts[j] = toks[i+j].text(d.text)
				}
				k := gramKey(texts)
				nBase[k] = append(nBase[k], candOcc{doc: di, start: i})
			}
		}
	}

	var nodes []*litNode
	seen := map[string]bool{}
	totalOcc := 0
	oom := false
	record := func(n *litNode) {
		nodes = append(nodes, n)
		totalOcc += len(n.occs)
		if len(nodes) >= cfg.MaxCandidates || totalOcc >= cfg.MaxTotalOccurrences {
			oom = true
		}
	}
	var queue []*litNode
	for _, k := range frequentKeys(nBase, cfg.MinOccurrences) {
		if oom {
			break
		}
		n := &litNode{toks: strings.Split(k, "\x00"), key: k, occs: nBase[k]}
		seen[k] = true
		record(n)
		queue = append(queue, n)
	}

	for qi := 0; qi < len(queue) && !oom; qi++ {
		p := queue[qi]
		if len(p.toks) >= cfg.MaxTokens {
			continue
		}
		// Right extensions: same window start, one more token.
		right := map[string][]candOcc{}
		for _, occ := range p.occs {
			d := o.docs[occ.doc]
			next := occ.start + len(p.toks)
			if next < len(d.toks) && d.toks[next].Kind != TokComment {
				txt := d.toks[next].text(d.text)
				right[txt] = append(right[txt], occ)
			}
		}
		for _, txt := range sortedKeys(right) {
			if oom {
				break
			}
			childOccs := right[txt]
			if len(childOccs) < cfg.MinOccurrences {
				continue
			}
			childKey := p.key + "\x00" + txt
			if seen[childKey] {
				continue
			}
			seen[childKey] = true
			child := &litNode{
				toks: append(append([]string{}, p.toks...), txt),
				key:  childKey,
				occs: childOccs,
			}
			if len(childOccs) == len(p.occs) {
				p.dominated = true // the extension kept every occurrence
			}
			record(child)
			queue = append(queue, child)
		}
		// Left extensions: one more token in front, occurrence start shifts.
		left := map[string][]candOcc{}
		for _, occ := range p.occs {
			d := o.docs[occ.doc]
			if occ.start > 0 && d.toks[occ.start-1].Kind != TokComment {
				txt := d.toks[occ.start-1].text(d.text)
				left[txt] = append(left[txt], candOcc{doc: occ.doc, start: occ.start - 1})
			}
		}
		for _, txt := range sortedKeys(left) {
			if oom {
				break
			}
			childOccs := left[txt]
			if len(childOccs) < cfg.MinOccurrences {
				continue
			}
			childKey := txt + "\x00" + p.key
			if seen[childKey] {
				continue
			}
			seen[childKey] = true
			child := &litNode{
				toks: append([]string{txt}, p.toks...),
				key:  childKey,
				occs: childOccs,
			}
			if len(childOccs) == len(p.occs) {
				p.dominated = true
			}
			record(child)
			queue = append(queue, child)
		}
	}

	var out []*candidate
	seedMap := map[string]*seedSeq{}
	for _, k := range frequentKeys(n2, cfg.MinOccurrences) {
		seedMap[k] = &seedSeq{toks: strings.Split(k, "\x00"), key: k, occs: n2[k]}
	}
	for _, n := range nodes {
		if n.dominated {
			continue
		}
		out = append(out, &candidate{
			literal: true,
			key:     n.key,
			cells:   []patCell{{s: 0, e: len(n.toks), fixed: true, col: -1}},
			L:       len(n.toks),
			occs:    n.occs,
		})
		if len(n.toks) <= maxSeedTokens {
			if _, ok := seedMap[n.key]; !ok {
				seedMap[n.key] = &seedSeq{toks: n.toks, key: n.key, occs: n.occs}
			}
		}
	}
	return out, rankedSeeds(seedMap, o.cfg)
}

func windowFreeOfComments(toks []Token, start, n int) bool {
	for i := start; i < start+n; i++ {
		if toks[i].Kind == TokComment {
			return false
		}
	}
	return true
}

// seedSeq is a frequent sequence used as a parameterized-search anchor.
type seedSeq struct {
	toks []string
	key  string
	occs []candOcc
}

// rankedSeeds orders seeds by occurrence-weighted length (best prospects
// first), ties broken by key, capped at MaxSeeds.
func rankedSeeds(m map[string]*seedSeq, cfg Config) []*seedSeq {
	out := make([]*seedSeq, 0, len(m))
	for _, s := range m {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		si, sj := len(out[i].occs)*len(out[i].toks), len(out[j].occs)*len(out[j].toks)
		if si != sj {
			return si > sj
		}
		return out[i].key < out[j].key
	})
	if len(out) > cfg.MaxSeeds {
		out = out[:cfg.MaxSeeds]
	}
	return out
}

// frequentKeys returns the keys of grams with at least min occurrences, in
// sorted order (deterministic discovery).
func frequentKeys(grams map[string][]candOcc, min int) []string {
	keys := make([]string, 0, len(grams))
	for k, occs := range grams {
		if len(occs) >= min {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// pgroup is one anti-unification group: a pattern generalizing the windows
// of one seed that merged into it, anchored on its first member.
type pgroup struct {
	cells []patCell
	mems  []candOcc // member windows, in insertion order
	ref   candOcc   // the anchor member: fixed-cell text comes from it
}

// growParam is the parameterized search (spec §2B): for each seed, take a
// bounded window around every occurrence, merge windows into groups by
// anti-unification (differing runs of fixed tokens become parameter slots),
// and emit each sufficiently-occurring, sufficiently-structured group as a
// candidate. Groups form first-fit in occurrence order, so the result is
// deterministic.
func (o *Optimizer) growParam(seeds []*seedSeq) []*candidate {
	cfg := o.cfg
	o.stats.seedsUsed = len(seeds)
	var out []*candidate
	seen := map[string]bool{}
	for _, s := range seeds {
		W := cfg.WindowSpan
		L := 2*W + len(s.toks)
		// Valid windows: fully inside the doc, no comment inside (comments
		// are barriers — spec §3, never candidate content), capped for the
		// bounded search.
		var wins []candOcc
		for _, occ := range s.occs {
			if len(wins) >= cfg.MaxSeedOccurrences {
				break
			}
			d := o.docs[occ.doc]
			start := occ.start - W
			if start < 0 || start+L > len(d.toks) {
				continue
			}
			if !windowFreeOfComments(d.toks, start, L) {
				continue
			}
			wins = append(wins, candOcc{doc: occ.doc, start: start})
		}
		if len(wins) < cfg.MinOccurrences {
			continue
		}
		var groups []*pgroup
		for _, w := range wins {
			placed := false
			for _, g := range groups {
				if g.compatible(o, w) {
					g.mems = append(g.mems, w)
					placed = true
					break
				}
				if g.generalize(o, w, cfg) {
					g.mems = append(g.mems, w)
					placed = true
					break
				}
			}
			if placed {
				continue
			}
			if len(groups) >= cfg.MaxGroupsPerSeed {
				o.stats.groupsRefused++
				continue
			}
			cells := make([]patCell, L)
			for i := range cells {
				cells[i] = patCell{s: i, e: i + 1, fixed: true, col: -1}
			}
			groups = append(groups, &pgroup{cells: cells, mems: []candOcc{w}, ref: w})
		}
		for _, g := range groups {
			if len(g.mems) < cfg.MinOccurrences || g.slotCount() == 0 {
				continue // a pure literal pattern is the literal search's job
			}
			// Occurrences: every valid window of this seed compatible with
			// the group's pattern (windows that joined another group, or
			// were refused one, may still match).
			var occs []candOcc
			for _, w := range wins {
				if g.compatible(o, w) {
					occs = append(occs, w)
				}
			}
			if len(occs) < cfg.MinOccurrences {
				continue
			}
			cells, key := canonicalCells(g.cells, occs, o, g.ref)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, &candidate{key: key, cells: cells, L: L, occs: occs})
		}
	}
	return out
}

// compatible reports whether a window fits the pattern: fixed cells must be
// byte-identical to the anchor's, slots accept anything.
func (g *pgroup) compatible(o *Optimizer, w candOcc) bool {
	refDoc, wndDoc := o.docs[g.ref.doc], o.docs[w.doc]
	for _, c := range g.cells {
		if !c.fixed {
			continue
		}
		if cellText(wndDoc, w.start, c) != cellText(refDoc, g.ref.start, c) {
			return false
		}
	}
	return true
}

// generalize converts the fixed cells where the window differs from the
// anchor into new parameter slots (each contiguous differing run becomes
// one multi-token slot), within the configured bounds. It mutates the group
// only when the whole generalization fits.
func (g *pgroup) generalize(o *Optimizer, w candOcc, cfg Config) bool {
	refDoc, wndDoc := o.docs[g.ref.doc], o.docs[w.doc]
	var marked []bool
	anyMarked := false
	for _, c := range g.cells {
		m := c.fixed && cellText(wndDoc, w.start, c) != cellText(refDoc, g.ref.start, c)
		marked = append(marked, m)
		anyMarked = anyMarked || m
	}
	if !anyMarked {
		return false // compatible() would have accepted it
	}
	// Contiguous runs of marked fixed cells become one slot each.
	type run struct{ from, to int }
	var runs []run
	for i := 0; i < len(marked); i++ {
		if !marked[i] {
			continue
		}
		j := i
		for j+1 < len(marked) && marked[j+1] {
			j++
		}
		runs = append(runs, run{from: i, to: j})
		i = j
	}
	newCols := g.slotCount()
	cells := make([]patCell, 0, len(g.cells)-len(runs)+1)
	ri := 0
	for i := 0; i < len(g.cells); i++ {
		if ri < len(runs) && i == runs[ri].from {
			span := 0
			for k := runs[ri].from; k <= runs[ri].to; k++ {
				span += g.cells[k].e - g.cells[k].s
			}
			switch {
			case span > cfg.MaxArgTokens:
				o.stats.slotsRefusedSpan++
				return false
			case newCols+1 > cfg.MaxParams:
				o.stats.patternsRefusedMaxParams++
				return false
			}
			cells = append(cells, patCell{
				s: g.cells[runs[ri].from].s, e: g.cells[runs[ri].to].e,
				fixed: false, col: newCols,
			})
			newCols++
			i = runs[ri].to
			ri++
			continue
		}
		cells = append(cells, g.cells[i])
	}
	g.cells = cells
	return true
}

func (g *pgroup) slotCount() int {
	n := 0
	for _, c := range g.cells {
		if !c.fixed {
			n++
		}
	}
	return n
}

// canonicalCells renumbers parameter columns in left-to-right position
// order (so two groups with the same structure produce the same key and
// the same argument order) and merges columns whose arguments are
// byte-identical in EVERY occurrence — the repeated-parameter-identity
// optimization (spec §3): one parameter referenced twice stays one
// parameter, while independent arguments stay independent. It returns the
// cells and the canonical candidate key.
func canonicalCells(cells []patCell, occs []candOcc, o *Optimizer, ref candOcc) ([]patCell, string) {
	out := make([]patCell, len(cells))
	copy(out, cells)
	// Position-order renumbering.
	next := map[int]int{}
	order := []int{}
	for i := range out {
		if out[i].fixed {
			continue
		}
		if _, ok := next[out[i].col]; !ok {
			next[out[i].col] = len(order)
			order = append(order, out[i].col)
		}
	}
	for i := range out {
		if !out[i].fixed {
			out[i].col = next[out[i].col]
		}
	}
	// Identity merge: columns i < j merge when every occurrence's text at
	// i equals its text at j. Before merging, one cell holds each column,
	// so the first cell of a column is the column.
	params := len(order)
	parent := make([]int, params)
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	firstCellOf := func(col int) (patCell, bool) {
		for _, c := range out {
			if !c.fixed && c.col == col {
				return c, true
			}
		}
		return patCell{}, false
	}
	for i := 0; i < params; i++ {
		ci, oki := firstCellOf(i)
		if !oki {
			continue
		}
		for j := i + 1; j < params; j++ {
			cj, okj := firstCellOf(j)
			if !okj {
				continue
			}
			equal := true
			for _, occ := range occs {
				if cellText(o.docs[occ.doc], occ.start, ci) != cellText(o.docs[occ.doc], occ.start, cj) {
					equal = false
					break
				}
			}
			if equal {
				parent[find(j)] = find(i)
			}
		}
	}
	for i := range out {
		if !out[i].fixed {
			out[i].col = find(out[i].col)
		}
	}
	// Dense column numbering in position order, and the canonical key.
	dense := map[int]int{}
	var b strings.Builder
	for i, c := range out {
		if c.fixed {
			b.WriteString("F")
			b.WriteString(cellText(o.docs[ref.doc], ref.start, c))
			b.WriteString("\x01")
			continue
		}
		root, ok := dense[c.col]
		if !ok {
			root = len(dense)
			dense[c.col] = root
		}
		out[i].col = root
		b.WriteString("S")
		b.WriteString(strconv.Itoa(c.e - c.s))
		b.WriteString(":")
		b.WriteString(strconv.Itoa(root))
		b.WriteString("\x01")
	}
	return out, b.String()
}
