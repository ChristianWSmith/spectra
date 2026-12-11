package macroopt

import (
	"fmt"
	"strconv"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The configuration-analog section: every config option paired with a
// number derived from TODAY's shipped catalog where the catalog records
// one, and with an explicit "not derivable" reason where it does not.
// The point is calibration — an operator reading 19 knobs can see whether
// each default sits at, above or below what the shipped catalog actually
// does. A number that cannot be derived from the catalog is never
// invented: the row says so and says why.
//
// The catalog side comes from the same capture the headline prices and
// the baseline pins (captureToday over the stored expressions), so there
// is one source of truth. Everything here is deterministic: definitions
// arrive sorted by name, extrema tie-break on the first name in that
// order, and no map iteration order reaches the output.

// todayFacts are the measurable facts about today's catalog that the
// analog rows are computed from. They are pure data over the captured
// definitions and the stored statements — no production calls.
type todayFacts struct {
	defs       []Definition   // captured definitions, sorted by name
	defBytes   map[string]int // definition byte length
	defTokens  map[string]int // definition token count (Tokenize)
	slotMax    map[string]int // highest {{k}} index in the definition (0 = none)
	slotBytes  map[string]int // {{k}} placeholder bytes in the definition
	slots      map[string]int // {{k}} placeholder occurrences in the definition
	occ        map[string]int // top-level invocation sites per macro (statements)
	arity      map[string]int // most arguments at one site, per macro
	sites      int            // top-level invocation sites across all statements
	args       int            // arguments across all sites
	maxArgTok  int            // most tokens in any one argument
	maxArgText string         // the first argument holding that maximum
	literal    []string       // macro names: arity 0 and no slots, sorted
	param      []string       // macro names carrying {{k}} slots, sorted
}

// measureFacts derives the pure facts from a catalog capture: the
// definitions captureToday produced and the stored statements they are
// invoked from (the metric's seed exprs, in corpus order).
func measureFacts(defs []Definition, stmts []string) todayFacts {
	f := todayFacts{
		defs:      defs,
		defBytes:  map[string]int{},
		defTokens: map[string]int{},
		slotMax:   map[string]int{},
		slotBytes: map[string]int{},
		slots:     map[string]int{},
		occ:       map[string]int{},
		arity:     map[string]int{},
	}
	for _, d := range defs {
		f.defBytes[d.Name] = len(d.Text)
		f.defTokens[d.Name] = len(Tokenize(d.Text))
		// Slots are found by the raw scan, not by tokenization: a
		// {{k}} inside a string literal (metric('{{2}}'), a class name)
		// is still a parameter the expander substitutes.
		n, b, hi := scanSlots(d.Text)
		f.slots[d.Name] = n
		f.slotBytes[d.Name] = b
		f.slotMax[d.Name] = hi
	}
	for _, s := range stmts {
		for i := 0; i+1 < len(s); i++ {
			if s[i] != '{' || s[i+1] != '{' {
				continue
			}
			name, as, end, ok := parseInvocation(s, i)
			if !ok {
				continue
			}
			f.occ[name]++
			f.sites++
			if len(as) > f.arity[name] {
				f.arity[name] = len(as)
			}
			for _, a := range as {
				f.args++
				if n := len(Tokenize(unescapeArg(a))); n > f.maxArgTok {
					f.maxArgTok, f.maxArgText = n, unescapeArg(a)
				}
			}
			i = end - 1
		}
	}
	for _, d := range defs {
		switch {
		case f.slots[d.Name] > 0:
			f.param = append(f.param, d.Name)
		case f.arity[d.Name] == 0:
			f.literal = append(f.literal, d.Name)
		}
	}
	return f
}

// scanSlots walks a definition for `{{k}}` placeholders and returns how
// many there are, their total byte length, and the highest k. It is the
// same scan paramSlotBytes (cost.go) prices placeholders with — kept
// beside the analog derivations so the accounting itself stays
// untouched — and unlike tokenization it sees a slot written inside a
// string literal (metric('{{2}}')), which is still a parameter.
func scanSlots(s string) (count, byteLen, maxK int) {
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '{' || s[i+1] != '{' {
			continue
		}
		j := i + 2
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j > i+2 && j+1 < len(s) && s[j] == '}' && s[j+1] == '}' {
			count++
			byteLen += j + 2 - i
			if k, err := strconv.Atoi(s[i+2 : j]); err == nil && k > maxK {
				maxK = k
			}
			i = j + 1
		}
	}
	return count, byteLen, maxK
}

// netSavings computes each macro's net savings under the report's
// accounting: for every statement site of the macro, the bytes of the
// site's inlined body (the production expansion of that one invocation)
// minus the site's own invocation bytes, summed over the sites, minus
// the macro's definition bytes. The sum over all macros equals the
// catalog's saving against fully expanded SQL — the identity
// TestNetSavingsSumToCatalogSaving pins on the real catalog.
func netSavings(defs []Definition, stmts []string, expand func(string) (string, error)) (map[string]int, error) {
	net := map[string]int{}
	inlined := map[string]string{} // identical sites expand identically
	for _, s := range stmts {
		for i := 0; i+1 < len(s); i++ {
			if s[i] != '{' || s[i+1] != '{' {
				continue
			}
			name, _, end, ok := parseInvocation(s, i)
			if !ok {
				continue
			}
			site := s[i:end]
			out, seen := inlined[site]
			if !seen {
				var err error
				if out, err = expand(site); err != nil {
					return nil, fmt.Errorf("expand %s: %w", site, err)
				}
				inlined[site] = out
			}
			net[name] += len(out) - len(site)
			i = end - 1
		}
	}
	for _, d := range defs {
		net[d.Name] -= len(d.Text)
	}
	return net, nil
}

// analogRule binds one config flag to its catalog analog: derive returns
// the value and the derivation when the catalog records one, or ok=false
// when it does not (an empty catalog); a non-empty reason marks an option
// the catalog can never answer, reported as "not derivable" with that
// reason. The list is in configFlags' order (DefaultConfig's), and
// TestConfigAnalogsCoverEveryFlag pins it against configFlags.
type analogRule struct {
	flag   string
	derive func(f todayFacts, net map[string]int) (value int, derivation string, ok bool)
	reason string
}

// configAnalogs is THE analog registration list — one row per Config
// option. An option with no honest catalog analog declares its reason
// here, so the not-derivable set is pinned and nobody can quietly invent
// (or quietly delete) a derivation later.
var configAnalogs = []analogRule{
	{"min-occ", deriveMinOccurrences, ""},
	{"min-chars", deriveMinFragmentChars, ""},
	{"min-seed-tokens", deriveMinSeedTokens, ""},
	{"max-tokens", deriveMaxTokens, ""},
	{"min-fixed-tokens", deriveMinFixedTokens, ""},
	{"min-fixed-chars", deriveMinFixedChars, ""},
	{"max-params", deriveMaxParams, ""},
	{"max-arg-tokens", deriveMaxArgTokens, ""},
	{"window-span", nil,
		"the context window the search scans around a seed; the catalog records no measure of context around a fragment"},
	{"penalty", deriveMacroPenalty, ""},
	{"min-net", deriveMinNetSavings, ""},
	{"def-weight", nil,
		"weights multiply byte costs inside the scoring model; the catalog records no weighting of its own"},
	{"inv-weight", nil,
		"weights multiply byte costs inside the scoring model; the catalog records no weighting of its own"},
	{"arg-weight", nil,
		"weights multiply byte costs inside the scoring model; the catalog records no weighting of its own"},
	{"max-macros", deriveMacroCount, ""},
	{"max-iterations", deriveIterationCount, ""},
	{"max-candidates", nil,
		"candidate fragments are a discovery-round intermediate; the catalog keeps only the macros that were extracted"},
	{"max-total-occurrences", deriveTotalSites, ""},
	{"max-seeds", nil,
		"parameterized seeds are discovery-round candidates; the catalog keeps no seed inventory"},
	{"max-seed-occurrences", deriveMaxOccurrences, ""},
	{"max-groups-per-seed", nil,
		"anti-unification groups are formed during discovery; the catalog records no grouping data"},
	{"max-residuals", nil,
		"the catalog records what was abstracted, not the repeated fragments left unabstracted"},
}

// analogRow is one option's rendered line: the run's value beside its
// catalog analog, how they compare, and either the derivation or the
// not-derivable reason.
type analogRow struct {
	flag       string
	value      int
	derived    bool
	analog     int
	compare    string // above | at | below
	derivation string
	reason     string
}

// analogRows builds every option's row for one catalog capture. The
// values are the run's configuration (the defaults on an unflagged run).
func analogRows(cfg Config, f todayFacts, net map[string]int) []analogRow {
	rows := make([]analogRow, 0, len(configAnalogs))
	for _, rule := range configAnalogs {
		row := analogRow{flag: rule.flag, value: configValue(cfg, rule.flag)}
		if rule.derive == nil {
			row.reason = rule.reason
			rows = append(rows, row)
			continue
		}
		if len(f.defs) == 0 {
			row.reason = "today's catalog is empty"
			rows = append(rows, row)
			continue
		}
		value, derivation, ok := rule.derive(f, net)
		if !ok {
			row.reason = "today's catalog is empty"
			rows = append(rows, row)
			continue
		}
		row.derived, row.analog, row.derivation = true, value, derivation
		switch {
		case row.value > row.analog:
			row.compare = "above"
		case row.value < row.analog:
			row.compare = "below"
		default:
			row.compare = "at"
		}
		rows = append(rows, row)
	}
	return rows
}

// configValue is the run's value for one registered flag (the coverage
// test pins every flag name here to exactly one Config field).
func configValue(cfg Config, flag string) int {
	for _, cf := range configFlags {
		if cf.name == flag {
			return *cf.field(&cfg)
		}
	}
	return 0
}

// The derivations. Each states, in one reproducible line, which count,
// min, max or sum over today's catalog produced the number.

// deriveMinOccurrences: the least-used macro in today's catalog — the
// smallest occurrence count any shipped macro was abstracted with.
func deriveMinOccurrences(f todayFacts, _ map[string]int) (int, string, bool) {
	if len(f.defs) == 0 {
		return 0, "", false
	}
	min, found := 0, false
	for _, d := range f.defs {
		if !found || f.occ[d.Name] < min {
			min, found = f.occ[d.Name], true
		}
	}
	return min, fmt.Sprintf("min statement sites over %d macros", len(f.defs)), true
}

// deriveMinFragmentChars: the shortest literal macro body shipped.
func deriveMinFragmentChars(f todayFacts, _ map[string]int) (int, string, bool) {
	if len(f.literal) == 0 {
		return 0, "", false
	}
	name, min := f.literal[0], f.defBytes[f.literal[0]]
	for _, n := range f.literal[1:] {
		if f.defBytes[n] < min {
			name, min = n, f.defBytes[n]
		}
	}
	return min, fmt.Sprintf("shortest of %d literal definitions (%s, %d bytes)",
		len(f.literal), name, min), true
}

// deriveMinSeedTokens: the shortest literal macro body, in tokens — the
// smallest sequence the literal search would have had to reach.
func deriveMinSeedTokens(f todayFacts, _ map[string]int) (int, string, bool) {
	if len(f.literal) == 0 {
		return 0, "", false
	}
	name, min := f.literal[0], f.defTokens[f.literal[0]]
	for _, n := range f.literal[1:] {
		if f.defTokens[n] < min {
			name, min = n, f.defTokens[n]
		}
	}
	return min, fmt.Sprintf("fewest tokens in a literal definition (%s, %d tokens)",
		name, min), true
}

// deriveMaxTokens: the longest definition of any kind, in tokens — the
// largest macro body today's catalog actually carries.
func deriveMaxTokens(f todayFacts, _ map[string]int) (int, string, bool) {
	if len(f.defs) == 0 {
		return 0, "", false
	}
	name, max := f.defs[0].Name, f.defTokens[f.defs[0].Name]
	for _, d := range f.defs[1:] {
		if f.defTokens[d.Name] > max {
			name, max = d.Name, f.defTokens[d.Name]
		}
	}
	return max, fmt.Sprintf("most tokens in any definition (%s, %d tokens)", name, max), true
}

// deriveMinFixedTokens: the least fixed (non-parameter) structure any
// parameterized macro in today's catalog keeps.
func deriveMinFixedTokens(f todayFacts, _ map[string]int) (int, string, bool) {
	if len(f.param) == 0 {
		return 0, "", false
	}
	name, min := f.param[0], f.defTokens[f.param[0]]-f.slots[f.param[0]]
	for _, n := range f.param[1:] {
		if fixed := f.defTokens[n] - f.slots[n]; fixed < min {
			name, min = n, fixed
		}
	}
	return min, fmt.Sprintf("min over %d parameterized definitions of non-slot tokens (%s, %d)",
		len(f.param), name, min), true
}

// deriveMinFixedChars: the same floor in bytes of fixed structure.
func deriveMinFixedChars(f todayFacts, _ map[string]int) (int, string, bool) {
	if len(f.param) == 0 {
		return 0, "", false
	}
	name, min := f.param[0], f.defBytes[f.param[0]]-f.slotBytes[f.param[0]]
	for _, n := range f.param[1:] {
		if fixed := f.defBytes[n] - f.slotBytes[n]; fixed < min {
			name, min = n, fixed
		}
	}
	return min, fmt.Sprintf("min over %d parameterized definitions of non-slot bytes (%s, %d)",
		len(f.param), name, min), true
}

// deriveMaxParams: the largest parameter count any shipped macro uses —
// the most arguments one invocation carries or one definition slots.
func deriveMaxParams(f todayFacts, _ map[string]int) (int, string, bool) {
	if len(f.defs) == 0 {
		return 0, "", false
	}
	params := func(n string) int {
		if f.slotMax[n] > f.arity[n] {
			return f.slotMax[n]
		}
		return f.arity[n]
	}
	name, max := f.defs[0].Name, params(f.defs[0].Name)
	for _, d := range f.defs[1:] {
		if params(d.Name) > max {
			name, max = d.Name, params(d.Name)
		}
	}
	return max, fmt.Sprintf("largest parameter count of any macro (%s, %d)", name, max), true
}

// deriveMaxArgTokens: the longest argument any invocation site carries,
// in tokens — what one parameter's argument looked like in practice.
func deriveMaxArgTokens(f todayFacts, _ map[string]int) (int, string, bool) {
	if f.args == 0 {
		return 0, "", false
	}
	return f.maxArgTok, fmt.Sprintf("most tokens in one of %d arguments at %d sites (%q)",
		f.args, f.sites, prefix(f.maxArgText, 24)), true
}

// deriveMacroPenalty: what one macro's definition actually costs today —
// the mean definition size the flat penalty is charged on top of.
func deriveMacroPenalty(f todayFacts, _ map[string]int) (int, string, bool) {
	if len(f.defs) == 0 {
		return 0, "", false
	}
	total := 0
	for _, d := range f.defs {
		total += len(d.Text)
	}
	mean := total / len(f.defs)
	return mean, fmt.Sprintf("mean definition size - %s over %d definitions",
		bytes(total), len(f.defs)), true
}

// deriveMinNetSavings: the smallest net savings any shipped macro
// realizes under this run's accounting (see netSavings) — the least
// valuable macro today's catalog carries.
func deriveMinNetSavings(f todayFacts, net map[string]int) (int, string, bool) {
	if len(f.defs) == 0 {
		return 0, "", false
	}
	name, min := "", 0
	found := false
	for _, d := range f.defs {
		if !found || net[d.Name] < min {
			name, min, found = d.Name, net[d.Name], true
		}
	}
	return min, fmt.Sprintf("min over %d macros of net savings (%s): inlined site bytes - invocation bytes - definition",
		len(f.defs), name), true
}

// deriveMacroCount: today's vocabulary size — what MaxMacros and
// MaxIterations are ultimately buying.
func deriveMacroCount(f todayFacts, _ map[string]int) (int, string, bool) {
	if len(f.defs) == 0 {
		return 0, "", false
	}
	return len(f.defs), fmt.Sprintf("macros in today's catalog (the headline's %d definitions)",
		len(f.defs)), true
}

// deriveIterationCount: the loop extracts one macro per iteration, so
// building today's catalog would take one iteration per macro.
func deriveIterationCount(f todayFacts, _ map[string]int) (int, string, bool) {
	if len(f.defs) == 0 {
		return 0, "", false
	}
	return len(f.defs), fmt.Sprintf("one extraction per iteration; today's catalog holds %d macros",
		len(f.defs)), true
}

// deriveTotalSites: every macro invocation site across today's stored
// statements — the catalog's whole invocation volume.
func deriveTotalSites(f todayFacts, _ map[string]int) (int, string, bool) {
	if f.sites == 0 {
		return 0, "", false
	}
	return f.sites, fmt.Sprintf("macro invocation sites across today's statements (%d sites)",
		f.sites), true
}

// deriveMaxOccurrences: the most-used macro in today's catalog — the
// largest occurrence set any one shipped macro was extracted from.
func deriveMaxOccurrences(f todayFacts, _ map[string]int) (int, string, bool) {
	if len(f.defs) == 0 {
		return 0, "", false
	}
	name, max := f.defs[0].Name, f.occ[f.defs[0].Name]
	for _, d := range f.defs[1:] {
		if f.occ[d.Name] > max {
			name, max = d.Name, f.occ[d.Name]
		}
	}
	return max, fmt.Sprintf("most-used macro's statement sites (%s, %d)", name, max), true
}

// analogRowsFor is the production path: today's definitions captured the
// same way the headline and the baseline capture them, the stored
// statements they are invoked from, and the production expander for the
// per-site inlining.
func (o *Optimizer) analogRowsFor() ([]analogRow, error) {
	defs, err := captureToday(o.docs)
	if err != nil {
		return nil, err
	}
	stmts := make([]string, 0, len(o.docs))
	for _, d := range o.docs {
		stmts = append(stmts, d.seedExpr)
	}
	net, err := netSavings(defs, stmts, store.ExpandMetricMacros)
	if err != nil {
		return nil, err
	}
	return analogRows(o.cfg, measureFacts(defs, stmts), net), nil
}
