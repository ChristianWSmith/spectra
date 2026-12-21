package main

// Builtin catalog reachability: the metric seeds, the report templates and
// their scopes. Classification is by reference, never by name: a builtin is
// live when a shipped source names it (a root) or when a live builtin's
// stored statement reads it (an edge), and a dynamic construction that
// feeds a metric-NAME position makes a whole prefix family unchecked — a
// note, never a finding. A template that only builds display text (a
// label, a heading) names no metric and protects nothing, and chrome copy
// under the strings catalog documents a metric the way a document does —
// evidence, never a root. The four rules printed on failure apply here
// too: no allowlist, no name list, no special case; a false positive and
// a missed dead builtin are both scanner bugs.
//
// The three sections this file prints:
//   - Go 3. dead builtin metrics
//   - Go 4. duplicate builtin metrics (the de-macro'd statement compared)
//   - Go 5. dead builtin reports (a builtin with no mounting surface, an
//     orphan template file)
import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/report"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// metricRow is the slice of one builtin metric row the reachability rule
// reads: the name, the expanded statement every run uses, and the career
// twin a match metric's row points at (an edge of its own).
type metricRow struct {
	name       string
	runExpr    string
	careerTwin string
}

// corpusFile is one scanned file with its text and whether it is test code.
type corpusFile struct {
	path string // slash path, relative to the scan root
	text string
	test bool
}

// metricRefRe matches the stored read of another metric inside a run
// statement: metric('name'). The macro forms (SUM_STORED, RATIO_STORED,
// EXISTS_STORED, …) are already expanded into it by fillRunExprs, so the
// one pattern covers every edge shape.
var metricRefRe = regexp.MustCompile(`metric\('([^']+)'\)`)

// metricEdgeRefs is every metric a run statement reads, excluding itself: a
// statement's own name is metadata (a WHERE name = <self> clause), never a
// reference to another row.
func metricEdgeRefs(runExpr string, self string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range metricRefRe.FindAllStringSubmatch(runExpr, -1) {
		if m[1] == self || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		out = append(out, m[1])
	}
	return out
}

// wordRe finds identifier-shaped tokens: a metric name is a whole-word
// mention exactly when the token equals it.
var wordRe = regexp.MustCompile(`[A-Za-z0-9_$]+`)

// metaClauseRe matches the text immediately before a mention that reads a
// row's NAME rather than its value (a definition lookup such as
// `d.name === 'x'` or a SQL `WHERE name = 'x'`). Such a clause is
// metadata, not a reference to the metric's stored value.
var metaClauseRe = regexp.MustCompile(`(?:name\s*(?:===|==|!==|!=)\s*|(?:WHERE|where)\s+name\s*=\s*)$`)

// mentions lists every whole-word occurrence of a seed name in text,
// skipping the ones that sit in a metadata clause. The text before a
// mention is sliced back a bounded distance and trimmed of the quoting
// character, so a bounded, anchored test decides it.
func mentions(text string, names map[string]bool, skipMeta bool) []string {
	var out []string
	for _, m := range wordRe.FindAllStringIndex(text, -1) {
		tok := text[m[0]:m[1]]
		if !names[tok] {
			continue
		}
		if skipMeta {
			before := strings.TrimRight(text[max(0, m[0]-60):m[0]], " \t\r\n'\"`")
			if metaClauseRe.MatchString(before) {
				continue
			}
		}
		out = append(out, tok)
	}
	return out
}

// templateSite is one template literal in a shipped source: the dynamic
// head a construction site completes at run time, and whether the string it
// builds reaches a metric-NAME position. Only a name position protects a
// family: a construction that feeds display text names no metric.
type templateSite struct {
	head       string
	suffix     string // a literal tail after the first ${…} of a head-less template (`${name}_match`)
	metricName bool
}

// callNameRe matches the identifier an argument list belongs to when its
// arguments are metric names: a metric read (`metric(…)`), a batch read
// (`readMetrics(…)`), or a computed-key lookup (`.get(…)` — the metric
// catalog's own shape). Anything else — a label, a heading, a plain object
// — builds display text and protects nothing.
var callNameRe = regexp.MustCompile(`(?:\bmetric|\breadMetrics|\.get)$`)

// metricNameUseRe matches the text immediately before an identifier when
// the identifier is read as a metric name: inside the argument list of one
// of the three positions, with no ')' between the opener and the name.
var metricNameUseRe = regexp.MustCompile(`(?:\bmetric\s*\(|\.get\s*\(\s*|\breadMetrics\s*\()[^)]*$`)

// assignRe finds a declaration binding in the text of a template's own
// line before the site, so a construction bound to a variable can be
// followed to its use (the `const metricName = …` shape, where the read
// sits lines away from the construction).
var assignRe = regexp.MustCompile(`(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*`)

// enclosingCall names the call a constructed string is an argument of: the
// text before the innermost '(' that encloses off, walking back at most
// bound bytes. A ')' closes a nested call, a ';' ends the statement — the
// string is then not inside a call's arguments at all.
func enclosingCall(src string, off int) (string, bool) {
	depth := 0
	for i := off - 1; i >= 0 && off-i <= 512; i-- {
		switch src[i] {
		case ')':
			depth++
		case ';':
			return "", false
		case '(':
			if depth == 0 {
				return src[max(0, i-40):i], true
			}
			depth--
		}
	}
	return "", false
}

// usesMetricName reports whether v is read as a metric name anywhere in
// src: every whole-word occurrence of it (wordRe, so `metricName2` never
// matches `metricName`) whose preceding text sits inside one of the three
// name positions.
func usesMetricName(src string, v string) bool {
	for _, m := range wordRe.FindAllStringIndex(src, -1) {
		if src[m[0]:m[1]] != v {
			continue
		}
		before := strings.TrimRight(src[max(0, m[0]-120):m[0]], " \t\r\n")
		if metricNameUseRe.MatchString(before) {
			return true
		}
	}
	return false
}

// inMetricNamePosition decides whether the template literal starting at
// off in src builds a metric name. Directly: it is an argument of one of
// the three name positions. Otherwise through the variable its own line
// binds it to, when that variable is read in one of them anywhere in the
// same file. A construction with neither is display text. Both signals
// together are conservative: a head seen in either position protects its
// family — never a false positive.
func inMetricNamePosition(src string, off int) bool {
	if call, ok := enclosingCall(src, off); ok && callNameRe.MatchString(strings.TrimRight(call, " \t")) {
		return true
	}
	lineStart := strings.LastIndex(src[:off], "\n") + 1
	var v string
	for _, m := range assignRe.FindAllStringSubmatch(src[lineStart:off], -1) {
		v = m[1]
	}
	return v != "" && usesMetricName(src, v)
}

// templateSites is every template literal in src with a non-empty head —
// the text before its first ${ — paired with whether the constructed
// string sits in a metric-name position.
func templateSites(src string) []templateSite {
	var out []templateSite
	for i := 0; i < len(src); i++ {
		if src[i] != '`' {
			continue
		}
		j := i + 1
		for ; j < len(src); j++ {
			if src[j] == '\\' {
				j++
				continue
			}
			if src[j] == '`' {
				break
			}
		}
		body := src[i+1 : j]
		if k := strings.Index(body, "${"); k > 0 {
			if head := body[:k]; head != "" {
				out = append(out, templateSite{head: head, metricName: inMetricNamePosition(src, i)})
			}
		} else if k == 0 {
			// A head-less construction: the stem is a variable, the tail a literal suffix.
			if end := strings.Index(body, "}"); end > 0 && end+1 < len(body) && isIdentStart(body[end+1]) {
				out = append(out, templateSite{suffix: body[end+1:], metricName: inMetricNamePosition(src, i)})
			}
		}
		i = j
	}
	return out
}

// isIdentStart reports whether c can begin the literal tail of a construction.
func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// metricNameSuffixes are the literal tails of every head-less construction
// that feeds a metric-name position (`${name}_match` read through metric()).
func metricNameSuffixes(src string) []string {
	var out []string
	for _, s := range templateSites(src) {
		if s.metricName && s.suffix != "" {
			out = append(out, s.suffix)
		}
	}
	return out
}

// suffixFamilies maps each seed whose name is another seed plus a protected
// suffix (`career_record_most_kills_match` = `career_record_most_kills` +
// `_match`) to that construction, `${name}` + suffix. The stem must itself be
// a seed, so a suffix protects only the names a stem is actually built into.
func suffixFamilies(suffixes []string, names []string) map[string]string {
	known := map[string]bool{}
	for _, n := range names {
		known[n] = true
	}
	out := map[string]string{}
	for _, suf := range suffixes {
		for _, n := range names {
			if stem := strings.TrimSuffix(n, suf); stem != n && known[stem] {
				out[n] = "${name}" + suf
			}
		}
	}
	return out
}

// metricNameHeads are the heads of every construction that feeds a
// metric-name position. A head seen in both positions stays here — a
// display use never revokes a name use.
func metricNameHeads(src string) []string {
	var out []string
	for _, s := range templateSites(src) {
		if s.metricName {
			out = append(out, s.head)
		}
	}
	return out
}

// dynamicFamilies maps each seed name that a template head prefixes to that
// head, for every head that prefixes at least two seed names. The heads are
// metric-name heads only (metricNameHeads): a construction that builds
// display text protects no family. A family is derived from the corpus and
// the seed list alone — never from names this repository is known to have.
func dynamicFamilies(heads []string, names []string) map[string]string {
	out := map[string]string{}
	for _, head := range heads {
		var members []string
		for _, n := range names {
			if strings.HasPrefix(n, head) {
				members = append(members, n)
			}
		}
		if len(members) < 2 {
			continue
		}
		for _, n := range members {
			out[n] = head
		}
	}
	return out
}

// deadMetric is one unreached builtin with the evidence that explains why it
// is not live. Every bin fails: a metric nothing ships reads is dead
// whether or not a test or a document still names it.
type deadMetric struct {
	name   string
	bin    string // no reference / dead refs / test-only / docs-only
	detail string
}

// reachableMetrics is the fixpoint over the seed rows: live starts as the
// roots plus every dynamic family and grows by the edges out of live rows.
// A reference from a row that is not live adds nothing.
func reachableMetrics(rows []metricRow, roots map[string]bool, families map[string]string) map[string]bool {
	live := map[string]bool{}
	for n := range roots {
		live[n] = true
	}
	for n := range families {
		live[n] = true
	}
	byName := map[string]metricRow{}
	for _, r := range rows {
		byName[r.name] = r
	}
	for grew := true; grew; {
		grew = false
		for _, r := range rows {
			if !live[r.name] {
				continue
			}
			for _, ref := range append(metricEdgeRefs(r.runExpr, r.name), refIfBuiltin(byName, r.careerTwin)) {
				if ref != "" && !live[ref] {
					live[ref] = true
					grew = true
				}
			}
		}
	}
	return live
}

// refIfBuiltin names the twin only when it is a seed of its own: a twin
// outside the catalog is a value another catalog owns, not an edge here.
func refIfBuiltin(byName map[string]metricRow, twin string) string {
	if twin == "" {
		return ""
	}
	if _, ok := byName[twin]; !ok {
		return ""
	}
	return twin
}

// isChromeCopy reports whether a shipped source is chrome copy: the
// strings catalog, the user-facing text a surface MAY render. A metric
// name living there documents the copy — evidence like a document, never a
// root (no surface reads a metric through a label).
func isChromeCopy(path string) bool {
	return strings.Contains(path, "/lib/strings/")
}

// rootMentions splits one shipped source's whole-word mentions of seed
// names into roots (a shipped read of the metric) and docs-class evidence
// (chrome copy). Test code never reaches this split; it is counted as test
// hits.
func rootMentions(f corpusFile, nameSet map[string]bool) (roots, docs []string) {
	for _, n := range mentions(f.text, nameSet, true) {
		if isChromeCopy(f.path) {
			docs = append(docs, n)
			continue
		}
		roots = append(roots, n)
	}
	return roots, docs
}

// deadMetrics is every builtin row the fixpoint did not reach, binned by
// its evidence. refsIn maps a name to the rows whose statement reads it;
// testHits / docHits are the whole-word mention counts outside shipped
// code.
func deadMetrics(rows []metricRow, live map[string]bool, refsIn map[string][]string, testHits map[string]int, docFiles map[string][]string) []deadMetric {
	var out []deadMetric
	for _, r := range rows {
		if live[r.name] {
			continue
		}
		d := deadMetric{name: r.name}
		switch {
		case len(refsIn[r.name]) == 0 && testHits[r.name] == 0 && len(docFiles[r.name]) == 0:
			d.bin, d.detail = "no reference at all", "nothing in the repository names it"
		case len(refsIn[r.name]) > 0:
			d.bin = "referenced only by dead metrics"
			d.detail = "read by " + strings.Join(referrerChain(refsIn, r.name), ", ") + " (every referrer is dead)"
		case testHits[r.name] > 0:
			d.bin = "test-only"
			d.detail = fmt.Sprintf("%d mention(s) in test code only", testHits[r.name])
		default:
			d.bin = "docs-only"
			d.detail = "mentioned only in " + strings.Join(sortedSet(docFiles[r.name]), ", ")
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// referrerChain walks the dead-reference chain upward from name: the rows
// whose statement reads it, then their own readers, until a row has none or
// the walk hits its bound. Every referrer on the chain is dead — a live one
// would have made this row live — and no row is listed twice, so a cycle
// ends the walk instead of repeating it.
func referrerChain(refsIn map[string][]string, name string) []string {
	seen := map[string]bool{name: true}
	var out []string
	cur := name
	for len(out) < 8 {
		next := ""
		for _, r := range refsIn[cur] {
			if !seen[r] {
				next = r
				break
			}
		}
		if next == "" {
			break
		}
		seen[next] = true
		out = append(out, next)
		cur = next
	}
	return out
}

// normalizeRunExpr is the duplicate key of a run statement: line and block
// comments gone, every whitespace run collapsed to one space, trimmed. The
// comparison is textual — an exact match of what the engine runs, never a
// semantic one.
func normalizeRunExpr(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '-' && i+1 < len(s) && s[i+1] == '-' {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			if i < len(s) {
				out = append(out, '\n')
			}
			continue
		}
		if s[i] == '/' && i+1 < len(s) && s[i+1] == '*' {
			i += 2
			for i+1 < len(s) && (s[i] != '*' || s[i+1] != '/') {
				if s[i] == '\n' {
					out = append(out, '\n')
				}
				i++
			}
			i++
			continue
		}
		out = append(out, s[i])
	}
	fields := strings.Fields(string(out))
	return strings.Join(fields, " ")
}

// ---- the scan ----

// builtinScan is the collected evidence the three sections report from.
type builtinScan struct {
	root        string
	schema      string // schema.sql text, for seed line numbers
	dead        []deadMetric
	dupes       [][]string // duplicate groups, each with its schema line numbers
	reports     []string   // dead builtin report lines
	notes       []string   // stderr notes: unprovable or unenumerable, never findings
	familyHeads map[string][]string
}

// lineOfSeed locates a metric's seed row in schema.sql: the tuple that
// starts with ('name', .
func (b *builtinScan) lineOfSeed(name string) int {
	needle := "('" + name + "',"
	idx := strings.Index(b.schema, needle)
	if idx < 0 {
		return 0
	}
	return strings.Count(b.schema[:idx], "\n") + 1
}

// collectCorpus walks the shipped sources: the frontend directories the scan
// was pointed at (production and test split by path), and under the module
// root every Go file (test = _test.go) and every Markdown document.
func collectCorpus(root string, jsDirs []string) (prod, test, docs []corpusFile) {
	skipDir := map[string]bool{
		"node_modules": true, "dist": true, "generated": true,
		".git": true, ".dom-cache": true, "bin": true,
	}
	walk := func(base string, match func(rel string, name string) (string, bool)) {
		_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if skipDir[d.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			kind, ok := match(filepath.ToSlash(p), d.Name())
			if !ok {
				return nil
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			f := corpusFile{path: filepath.ToSlash(p), text: string(data)}
			switch kind {
			case "test":
				f.test = true
				test = append(test, f)
			case "prod":
				prod = append(prod, f)
			case "doc":
				docs = append(docs, f)
			}
			return nil
		})
	}
	for _, dir := range jsDirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		walk(dir, func(rel, name string) (string, bool) {
			if !strings.HasSuffix(name, ".js") && !strings.HasSuffix(name, ".mjs") &&
				!strings.HasSuffix(name, ".ts") && !strings.HasSuffix(name, ".svelte") {
				return "", false
			}
			if strings.Contains(rel, "/test/") || strings.Contains(name, ".test.") {
				return "test", true
			}
			return "prod", true
		})
	}
	walk(root, func(rel, name string) (string, bool) {
		switch {
		case strings.HasSuffix(name, "_test.go"):
			return "test", true
		case strings.HasSuffix(name, ".go"):
			return "prod", true
		case strings.HasSuffix(name, ".md"):
			return "doc", true
		}
		return "", false
	})
	return prod, test, docs
}

// scanBuiltins collects the rows, the corpora and every finding. It returns
// the report body lines and the number of failing findings.
func scanBuiltins(root string, jsDirs []string) *builtinScan {
	b := &builtinScan{root: root, familyHeads: map[string][]string{}}
	schemaPath := filepath.Join(root, "internal", "store", "schema.sql")
	if data, err := os.ReadFile(schemaPath); err == nil {
		b.schema = string(data)
	}

	st, err := store.Open(":memory:")
	if err != nil {
		b.notes = append(b.notes, fmt.Sprintf("note: the builtin metric catalog could not be opened (%v); dead and duplicate metrics are unchecked, never dead.", err))
		return b
	}
	defer func() { _ = st.Close() }()
	rows, err := st.ListMetrics()
	if err != nil {
		b.notes = append(b.notes, fmt.Sprintf("note: the builtin metric catalog could not be listed (%v); dead and duplicate metrics are unchecked, never dead.", err))
		return b
	}
	var metrics []metricRow
	var names []string
	for _, m := range rows {
		if m.Origin != "builtin" {
			continue
		}
		metrics = append(metrics, metricRow{name: m.Name, runExpr: m.RunExpr, careerTwin: m.CareerTwin})
		names = append(names, m.Name)
	}
	sort.Strings(names)
	nameSet := map[string]bool{}
	for _, n := range names {
		nameSet[n] = true
	}

	prod, test, docs := collectCorpus(root, jsDirs)

	// Roots: a whole-word mention in shipped code. Test and document
	// mentions are evidence, never roots — and so is chrome copy: the
	// strings catalog is the copy a surface MAY render, so a metric name
	// living in it is documentation of user-facing text, docs-class.
	prodHits := map[string]int{}
	docFiles := map[string][]string{}
	var heads, suffixes []string
	for _, f := range prod {
		roots, docs := rootMentions(f, nameSet)
		for _, n := range roots {
			prodHits[n]++
		}
		for _, n := range docs {
			docFiles[n] = append(docFiles[n], f.path)
		}
		if strings.HasSuffix(f.path, ".js") || strings.HasSuffix(f.path, ".svelte") ||
			strings.HasSuffix(f.path, ".mjs") || strings.HasSuffix(f.path, ".ts") {
			heads = append(heads, metricNameHeads(f.text)...)
			suffixes = append(suffixes, metricNameSuffixes(f.text)...)
		}
	}
	testHits := map[string]int{}
	for _, f := range test {
		for _, n := range mentions(f.text, nameSet, true) {
			testHits[n]++
		}
	}
	for _, f := range docs {
		for _, n := range mentions(f.text, nameSet, false) {
			docFiles[n] = append(docFiles[n], f.path)
		}
	}

	roots := map[string]bool{}
	for n, c := range prodHits {
		if c > 0 {
			roots[n] = true
		}
	}
	// A family is unenumerable only from a construction that BUILDS a
	// metric name; heads of display-text constructions are dropped here.
	families := dynamicFamilies(heads, names)
	for n, head := range suffixFamilies(suffixes, names) {
		families[n] = head
	}
	for _, n := range names {
		if head, ok := families[n]; ok {
			b.familyHeads[head] = append(b.familyHeads[head], n)
		}
	}

	live := reachableMetrics(metrics, roots, families)

	refsIn := map[string][]string{}
	for _, r := range metrics {
		for _, ref := range append(metricEdgeRefs(r.runExpr, r.name), refIfBuiltin(mapRows(metrics), r.careerTwin)) {
			if nameSet[ref] {
				refsIn[ref] = append(refsIn[ref], r.name)
			}
		}
	}
	for k := range refsIn {
		sort.Strings(refsIn[k])
	}
	b.dead = deadMetrics(metrics, live, refsIn, testHits, docFiles)

	// ---- duplicates ----
	byExpr := map[string][]string{}
	for _, r := range metrics {
		k := normalizeRunExpr(r.runExpr)
		if k == "" {
			continue
		}
		byExpr[k] = append(byExpr[k], r.name)
	}
	var dupKeys []string
	for k, g := range byExpr {
		if len(g) > 1 {
			dupKeys = append(dupKeys, k)
		}
	}
	sort.Strings(dupKeys)
	for _, k := range dupKeys {
		group := byExpr[k]
		sort.Strings(group)
		// Q4: a duplicate every member of which is LIVE (a shipped surface
		// reads it, directly or through a live metric) is a question for the
		// owner — which one survives is not this scanner's verdict. A
		// duplicate with a dead member is reported: pruning that member
		// takes the duplicate with it.
		liveIn := 0
		for _, n := range group {
			if live[n] {
				liveIn++
			}
		}
		if liveIn >= 2 {
			b.notes = append(b.notes, fmt.Sprintf("note: duplicate builtin metrics %s have identical statements and are both live (read from shipped surfaces); which one survives is the owner's call, not this scanner's. Not reported as a finding.", strings.Join(group, ", ")))
			continue
		}
		b.dupes = append(b.dupes, group)
	}

	// ---- builtin reports ----
	b.reports = b.deadReports(root)

	return b
}

func mapRows(metrics []metricRow) map[string]metricRow {
	out := map[string]metricRow{}
	for _, r := range metrics {
		out[r.name] = r
	}
	return out
}

// surfaceTemplatesRe locates the SURFACE_TEMPLATES object: the one place a
// shipped surface names the report scope it mounts.
var surfaceTemplatesRe = regexp.MustCompile(`const\s+SURFACE_TEMPLATES\s*=\s*\{([^}]*)\}`)

// deadReports checks the two ways a builtin report template can be dead: a
// scope no shipped surface mounts, and a template file no builtin lists.
// An unparseable surface table is a note — unchecked, never dead (the
// section-4 precedent).
func (b *builtinScan) deadReports(root string) []string {
	var out []string
	metaPath := filepath.Join(root, "internal", "report", "templates.go")
	meta, _ := os.ReadFile(metaPath)
	metaText := string(meta)

	builtins := report.Builtins()

	scopes := map[string]bool{}
	surfPath := filepath.Join(root, "frontend", "src", "lib", "builtins", "reports", "ReportsView.svelte")
	if data, err := os.ReadFile(surfPath); err == nil {
		if m := surfaceTemplatesRe.FindStringSubmatch(string(data)); m != nil {
			for _, km := range regexp.MustCompile(`([A-Za-z_$][\w$]*)\s*:`).FindAllStringSubmatch(m[1], -1) {
				scopes[km[1]] = true
			}
		}
	}
	if len(scopes) == 0 {
		b.notes = append(b.notes, "note: the report surfaces' scope table could not be read; builtin report scopes are unchecked, never dead.")
	} else {
		for _, t := range builtins {
			if scopes[t.Scope] {
				continue
			}
			line := strings.Index(metaText, `"`+t.ID+`"`)
			ln := 0
			if line >= 0 {
				ln = strings.Count(metaText[:line], "\n") + 1
			}
			out = append(out, fmt.Sprintf("%s:%d: builtin report %s (scope %q) has no mounting surface: no shipped surface offers that scope",
				filepath.ToSlash(filepath.Join("internal", "report", "templates.go")), ln, t.ID, t.Scope))
		}
	}

	// Orphan template files: in the directory, in no builtin's id.
	listed := map[string]bool{}
	for _, t := range builtins {
		listed[t.ID] = true
	}
	dir := filepath.Join(root, "internal", "report", "templates")
	entries, err := os.ReadDir(dir)
	if err != nil {
		b.notes = append(b.notes, "note: the builtin report template directory could not be read; orphan templates are unchecked, never dead.")
		return out
	}
	var orphans []string
	for _, e := range entries {
		if e.IsDir() || listed[e.Name()] {
			continue
		}
		orphans = append(orphans, e.Name())
	}
	sort.Strings(orphans)
	for _, o := range orphans {
		out = append(out, fmt.Sprintf("internal/report/templates/%s: orphan template file (no builtin lists it; it is never rendered)", o))
	}
	return out
}

// print writes the three sections and the unprovable-state notes, and
// returns the number of failing findings.
func (b *builtinScan) print() int {
	fmt.Printf("\n== Go 3. dead builtin metrics: no shipped surface reads them (%d)\n", len(b.dead))
	for _, d := range b.dead {
		fmt.Printf("internal/store/schema.sql:%d  metric %s (evidence: %s — %s)\n",
			b.lineOfSeed(d.name), d.name, d.bin, d.detail)
	}
	fmt.Printf("\n== Go 4. duplicate builtin metrics: identical statements (%d)\n", len(b.dupes))
	for _, g := range b.dupes {
		for _, n := range g {
			fmt.Printf("internal/store/schema.sql:%d  metric %s (duplicate group: %s)\n", b.lineOfSeed(n), n, strings.Join(g, ", "))
		}
	}
	fmt.Printf("\n== Go 5. dead builtin reports (%d)\n", len(b.reports))
	for _, l := range b.reports {
		fmt.Println(l)
	}
	for _, head := range sortedKeys(b.familyHeads) {
		fmt.Fprintf(os.Stderr, "deadscan: dynamic metric family %q (%d members) is unenumerable from its metric-name construction site: %s. Unchecked — a note, never a finding.\n",
			head, len(b.familyHeads[head]), strings.Join(b.familyHeads[head], ", "))
	}
	for _, n := range b.notes {
		fmt.Fprintln(os.Stderr, "deadscan: "+n)
	}
	return len(b.dead) + len(b.dupes) + len(b.reports)
}

func sortedKeys(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedSet(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}
