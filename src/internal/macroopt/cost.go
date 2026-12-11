package macroopt

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The representation accounting: ONE function (Measure) applied to both
// catalogs — today's shipped macro catalog and the optimizer's proposal —
// so the headline comparison is apples to apples. Nothing here is
// side-specific; a catalog is just its statements plus its definitions.
//
// What is measured (a reader can reproduce every number by hand):
//
//   - statements: the stored macro-form expression of one metric, in the
//     bytes it occupies as stored (no normalization of any kind).
//   - invocations: at every parseable `{{name}}` site of a statement, the
//     bytes `{{` + name + `}}` — 4 + len(name). Example: `{{KILLS_CTE}}`
//     costs 13 bytes (4 + 9).
//   - arguments: the argument texts exactly as stored between the
//     separators, escaping included — the stored bytes are what the
//     representation occupies, and both catalogs store escaped text under
//     the same rule. Example: `{{HUMAN:ps.steam_id}}` carries the argument
//     `ps.steam_id` = 11 bytes.
//   - parameter separators (statement side): one `:` per argument — the
//     syntax that carries parameters. Example: the same invocation has 1
//     separator byte. Hand check: 4+5 (invocation `{{HUMAN}}`) + 11
//     (argument) + 1 (separator) = 21 = len(`{{HUMAN:ps.steam_id}}`).
//   - plain SQL: whatever of a statement is none of the above
//     (len(statement) − invocations − arguments − separators), so the four
//     statement components always sum back to the statement's bytes.
//   - definitions: one macro's definition text, measured with its
//     parameter slots written `{{k}}` and its macro references expanded
//     (captureToday probes today's macros through the production
//     expander — the catalog's definitions are code, so the expansion is
//     the only faithful reading of a body; expandNested expands the
//     proposal's definitions the same way). The rule is identical on
//     both sides: text shared through a reference counts once per
//     referencing definition in each column.
//   - parameter slots: the `{{k}}` bytes inside definitions (`{{1}}` = 5
//     bytes), counted inside the definition's bytes and reported as a
//     sub-figure — the definition subtotal stays additive with the total.
//   - total: statements + definitions, nothing else. Both columns of the
//     report are built from this one function, so a difference between
//     them can only come from the catalogs.

// Definition is one macro's definition text (its name for identification
// in the baseline file), as the accounting above measures it.
type Definition struct {
	Name string `json:"name"`
	Text string `json:"definition"`
}

// Cost is one catalog's representation cost under the accounting above.
// The sub-fields are a partition: Statements = PlainSQL + Invocations +
// Arguments + ParamSeparators, and Total = Statements + Definitions
// (ParamSlots sits inside Definitions and is reported as a sub-figure).
type Cost struct {
	Statements      int `json:"statements"`
	PlainSQL        int `json:"plainSQL"`
	Invocations     int `json:"invocations"`
	Arguments       int `json:"arguments"`
	ParamSeparators int `json:"parameterSeparators"`
	Definitions     int `json:"definitions"`
	ParamSlots      int `json:"parameterSlots"`
	StatementCount  int `json:"statementCount"`
	DefinitionCount int `json:"definitionCount"`
	Total           int `json:"total"`
}

// Measure prices a catalog: its statements and its definitions, under the
// one accounting documented above. The same function runs on today's
// catalog and on the proposal.
func Measure(statements []string, definitions []Definition) Cost {
	var c Cost
	c.StatementCount = len(statements)
	for _, s := range statements {
		inv, args, seps := invocationBytes(s)
		c.Statements += len(s)
		c.Invocations += inv
		c.Arguments += args
		c.ParamSeparators += seps
		c.PlainSQL += len(s) - inv - args - seps
	}
	c.DefinitionCount = len(definitions)
	for _, d := range definitions {
		c.Definitions += len(d.Text)
		c.ParamSlots += paramSlotBytes(d.Text)
	}
	c.Total = c.Statements + c.Definitions
	return c
}

// invocationBytes prices the macro invocations of one statement: every
// parseable `{{name…}}` contributes its invocation core, its stored
// argument texts and one separator byte per argument. Text inside an
// argument (including an escaped nested reference) is argument bytes —
// it is counted once, at the site that stores it. A `{{` that does not
// parse is plain SQL, exactly as the production expander would treat it.
func invocationBytes(s string) (inv, args, seps int) {
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '{' || s[i+1] != '{' {
			continue
		}
		name, as, end, ok := parseInvocation(s, i)
		if !ok {
			continue
		}
		inv += 4 + len(name)
		seps += len(as)
		for _, a := range as {
			args += len(a)
		}
		i = end - 1
	}
	return inv, args, seps
}

// paramSlotBytes is the `{{k}}` placeholder bytes inside a definition
// (`{{1}}` = 5, `{{10}}` = 6). Only digit slots count: after the capture
// expands every macro reference, the only `{{…}}` left in a definition is
// a parameter slot.
func paramSlotBytes(s string) int {
	total := 0
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '{' || s[i+1] != '{' {
			continue
		}
		j := i + 2
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j > i+2 && j+1 < len(s) && s[j] == '}' && s[j+1] == '}' {
			total += j + 2 - i
			i = j + 1
		}
	}
	return total
}

// savings is today's total minus the proposal's total, and that saving as
// a share of today's total (0 when today's catalog is empty). A negative
// result means the proposal costs more than today's catalog.
func savings(today, proposed Cost) (int, float64) {
	saved := today.Total - proposed.Total
	ratio := 0.0
	if today.Total > 0 {
		ratio = float64(saved) / float64(today.Total)
	}
	return saved, ratio
}

// RepresentationSnap is the headline comparison in the manifest: both
// catalogs priced by the same accounting, the saving against today, and
// the expanded-SQL reference figure. Deterministic — no timestamps.
type RepresentationSnap struct {
	// CaptureError is set instead of the comparison when today's catalog
	// could not be captured (a run must then fail rather than report a
	// comparison it could not compute).
	CaptureError     string  `json:"captureError,omitempty"`
	Today            Cost    `json:"today"`
	Proposed         Cost    `json:"proposed"`
	SavedBytes       int     `json:"savedBytes"`
	SavedRatio       float64 `json:"savedRatio"`
	ExpandedSQLBytes int     `json:"expandedSQLBytes"`
}

// representation prices both catalogs of a settled optimizer: today's
// statements and definitions (captured from the production pipeline) and
// the proposal's rewritten statements and definitions.
func (o *Optimizer) representation() (*RepresentationSnap, error) {
	todayDefs, err := captureToday(o.docs)
	if err != nil {
		return nil, err
	}
	todayStmts := make([]string, 0, len(o.docs))
	proposedStmts := make([]string, 0, len(o.docs))
	for _, d := range o.docs {
		todayStmts = append(todayStmts, d.seedExpr)
		proposedStmts = append(proposedStmts, d.text)
	}
	proposedDefs := make([]Definition, 0, len(o.macros))
	for _, m := range o.macros {
		text, err := expandNested(m.Definition, o.byID)
		if err != nil {
			return nil, fmt.Errorf("macro %s: expand its definition for measurement: %w", m.ID, err)
		}
		proposedDefs = append(proposedDefs, Definition{Name: m.ID, Text: text})
	}
	today := Measure(todayStmts, todayDefs)
	proposed := Measure(proposedStmts, proposedDefs)
	saved, ratio := savings(today, proposed)
	expanded := 0
	for _, d := range o.docs {
		expanded += len(d.orig)
	}
	return &RepresentationSnap{
		Today:            today,
		Proposed:         proposed,
		SavedBytes:       saved,
		SavedRatio:       ratio,
		ExpandedSQLBytes: expanded,
	}, nil
}

// captureToday renders every macro today's catalog defines, as the
// statements reference them: the inventory is the set of `{{name…}}`
// names appearing in the stored macro-form expressions (a name the
// production expander does not know would fail LoadBuiltinCorpus first),
// sorted by name for determinism.
//
// Each definition is recovered by INVOKING the macro through the
// production expander (store.ExpandMetricMacros) with canonical
// placeholder arguments — the catalog's definitions are code, not text,
// so the expansion is the only faithful reading of "what this macro's
// body is". Parameter slots are probed with sentinel words of exactly the
// placeholder's byte length and rewritten back to `{{k}}`, so a captured
// definition has the same shape as a proposed one and the same length a
// slot form would have. Nested macro references inside a body expand
// during the probe — the proposal's definitions are expanded the same way
// (expandNested), so the rule is identical on both sides.
//
// A macro that rejects sentinel arguments is a keyed lookup: its argument
// selects the body instead of filling a slot ({{CONST:NAME}},
// {{UNUSED_UTIL_FOLD:KEY}}, …). It is measured from its first invocation
// site in statement order (deterministic) and carries no slot.
func captureToday(docs []*doc) ([]Definition, error) {
	type todayMacro struct {
		arity    int
		realArgs []string // the first invocation's arguments (lookup fallback)
	}
	seen := map[string]*todayMacro{}
	var order []string
	for _, d := range docs {
		for i := 0; i+1 < len(d.seedExpr); i++ {
			if d.seedExpr[i] != '{' || d.seedExpr[i+1] != '{' {
				continue
			}
			name, args, end, ok := parseInvocation(d.seedExpr, i)
			if !ok {
				continue
			}
			m := seen[name]
			if m == nil {
				m = &todayMacro{}
				seen[name] = m
				order = append(order, name)
			}
			if len(args) > m.arity {
				m.arity = len(args)
			}
			if m.realArgs == nil {
				m.realArgs = args
			}
			i = end - 1
		}
	}
	sort.Strings(order)
	out := make([]Definition, 0, len(order))
	for _, name := range order {
		text, err := probeToday(name, seen[name].arity, seen[name].realArgs)
		if err != nil {
			return nil, fmt.Errorf("macro %s: capture its definition: %w", name, err)
		}
		out = append(out, Definition{Name: name, Text: text})
	}
	return out, nil
}

// sentinelPrefix marks probe arguments; sentinelArg's byte length always
// equals the `{{k}}` placeholder it stands for (5 bytes for slots 1–9,
// 6 for 10–99), so a probe measures the slot form exactly.
const sentinelPrefix = "zqzz"

func sentinelArg(slot int) string { return sentinelPrefix + strconv.Itoa(slot) }

// sentinelPattern finds probe sentinels in a probe result.
var sentinelPattern = regexp.MustCompile(sentinelPrefix + `(\d+)`)

// rewriteSentinels turns probe sentinels back into `{{k}}` slots,
// preserving byte length (sentinelArg and `{{k}}` are the same width).
func rewriteSentinels(s string) string {
	return sentinelPattern.ReplaceAllStringFunc(s, func(m string) string {
		return "{{" + sentinelPattern.FindStringSubmatch(m)[1] + "}}"
	})
}

// probeToday expands one of today's macros with canonical arguments
// (see captureToday). The whole probe goes through the production
// expander — never a private re-implementation of the catalog.
func probeToday(name string, arity int, realArgs []string) (string, error) {
	if arity > 0 {
		slots := make([]string, arity)
		for i := range slots {
			slots[i] = sentinelArg(i + 1)
		}
		text := "{{" + name + ":" + strings.Join(slots, ":") + "}}"
		out, err := store.ExpandMetricMacros(text)
		if err == nil {
			return rewriteSentinels(out), nil
		}
		if realArgs != nil {
			real, rerr := store.ExpandMetricMacros("{{" + name + ":" + strings.Join(realArgs, ":") + "}}")
			if rerr == nil {
				return real, nil
			}
			return "", fmt.Errorf("placeholder probe: %v; first-invocation probe: %w", err, rerr)
		}
		return "", err
	}
	return store.ExpandMetricMacros("{{" + name + "}}")
}

// expandNested substitutes every reference to a known proposed macro in a
// definition until none remain — the same expansion the probe performs on
// today's side, so both catalogs' definitions are measured in the same
// slot form. Parameter placeholders (`{{1}}`, …) and escaped text are
// left untouched. Definitions only reference older macros, so the process
// terminates; the bound is a defensive backstop.
func expandNested(text string, byID map[string]*proposedMacro) (string, error) {
	out := text
	bound := 8*len(byID) + 16
	for iter := 0; iter <= bound; iter++ {
		i := findKnownInvocation(out, byID)
		if i < 0 {
			return out, nil
		}
		name, args, end, ok := parseInvocation(out, i)
		if !ok {
			return out, nil
		}
		rendered, err := renderMacro(byID[name], args)
		if err != nil {
			return "", fmt.Errorf("{{%s}}: %w", name, err)
		}
		out = out[:i] + rendered + out[end:]
	}
	return "", fmt.Errorf("definition expansion did not converge after %d rounds", bound)
}

// findKnownInvocation is the offset of the first `{{` that parses as an
// invocation of a proposed macro, skipping parameter placeholders and
// escaped text.
func findKnownInvocation(text string, byID map[string]*proposedMacro) int {
	for i := 0; i+1 < len(text); i++ {
		if text[i] != '{' || text[i+1] != '{' {
			continue
		}
		name, _, end, ok := parseInvocation(text, i)
		if !ok {
			continue
		}
		if _, known := byID[name]; known {
			return i
		}
		i = end - 1 // a placeholder like {{1}}: nothing inside to scan
	}
	return -1
}
