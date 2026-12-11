package macroopt

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// The configuration-analog section: every option's row is COMPUTED from
// a catalog capture (never a hardcoded number), the options with no
// honest analog are pinned with their reasons, and the per-macro net
// savings formula is checked against the catalog's own saving.

// TestConfigAnalogsCoverEveryFlag pins the bijection between the analog
// rules and the registered flags, in the same order, so a Config field
// added later fails here until it declares a derivation or a
// not-derivable reason.
func TestConfigAnalogsCoverEveryFlag(t *testing.T) {
	if len(configAnalogs) != len(configFlags) {
		t.Fatalf("%d analog rules for %d flags", len(configAnalogs), len(configFlags))
	}
	for i, cf := range configFlags {
		rule := configAnalogs[i]
		if rule.flag != cf.name {
			t.Errorf("configAnalogs[%d] = -%s, configFlags[%d] = -%s (the lists must match in order)",
				i, rule.flag, i, cf.name)
		}
		switch {
		case rule.derive == nil && rule.reason == "":
			t.Errorf("-%s is neither derivable nor states why it is not", rule.flag)
		case rule.derive != nil && rule.reason != "":
			t.Errorf("-%s both derives an analog and declares itself not derivable", rule.flag)
		}
	}
}

// notDerivableFlags is THE pinned list of options the catalog cannot
// answer, in report order. A new entry needs a derivation instead; a
// removed one means somebody invented a number.
var notDerivableFlags = []string{
	"window-span",
	"def-weight",
	"inv-weight",
	"arg-weight",
	"max-candidates",
	"max-seeds",
	"max-groups-per-seed",
	"max-residuals",
}

// TestNotDerivableOptionsArePinned: exactly the declared options report
// "not derivable", each with a one-line reason.
func TestNotDerivableOptionsArePinned(t *testing.T) {
	var got []string
	for _, rule := range configAnalogs {
		if rule.derive == nil {
			got = append(got, rule.flag)
			if strings.TrimSpace(rule.reason) == "" {
				t.Errorf("-%s is not derivable but states no reason", rule.flag)
			}
		}
	}
	if len(got) != len(notDerivableFlags) {
		t.Fatalf("not-derivable options = %v, want %v", got, notDerivableFlags)
	}
	for i, flag := range notDerivableFlags {
		if got[i] != flag {
			t.Errorf("not-derivable option %d = -%s, want -%s", i, got[i], flag)
		}
	}
}

// fixtureExpander is the production expansion stand-in for fixture
// catalogs: substitute each invocation's arguments into the fixture's
// own definition, exactly what netSavings needs a body reading for.
func fixtureExpander(defs []Definition) func(string) (string, error) {
	byName := map[string]string{}
	for _, d := range defs {
		byName[d.Name] = d.Text
	}
	return func(site string) (string, error) {
		name, args, _, ok := parseInvocation(site, 0)
		if !ok {
			return "", fmt.Errorf("fixture site %q does not parse", site)
		}
		def, known := byName[name]
		if !known {
			return "", fmt.Errorf("fixture catalog has no macro %q", name)
		}
		out := def
		for i, a := range args {
			out = strings.ReplaceAll(out, "{{"+strconv.Itoa(i+1)+"}}", unescapeArg(a))
		}
		return out, nil
	}
}

// fixtureRows builds the analog rows for a fixture catalog directly —
// the same measureFacts/netSavings/analogRows path production runs,
// with the fixture's own expander standing in for the production one.
func fixtureRows(t *testing.T, defs []Definition, stmts []string) []analogRow {
	t.Helper()
	net, err := netSavings(defs, stmts, fixtureExpander(defs))
	if err != nil {
		t.Fatalf("netSavings: %v", err)
	}
	return analogRows(DefaultConfig(), measureFacts(defs, stmts), net)
}

// analogOf returns one derived row's analog value, failing when the row
// is missing or reports not derivable.
func analogOf(t *testing.T, rows []analogRow, flag string) analogRow {
	t.Helper()
	for _, r := range rows {
		if r.flag == flag {
			if !r.derived {
				t.Fatalf("-%s reports not derivable (%s), want a derived analog", flag, r.reason)
			}
			return r
		}
	}
	t.Fatalf("no analog row for -%s", flag)
	return analogRow{}
}

// TestConfigAnalogsComputeFromFixtureCatalog: every reported number comes
// from the catalog data. The fixture starts with a two-parameter macro —
// MaxParams' analog reads 2 — and adding a macro with four parameters
// moves it to 4, along with the other size-derived analogs.
func TestConfigAnalogsComputeFromFixtureCatalog(t *testing.T) {
	defs := []Definition{
		{Name: "LIT", Text: "x = 1"},
		{Name: "P2", Text: "{{1}} = {{2}}"},
	}
	stmts := []string{
		"SELECT {{LIT}} FROM t",
		"SELECT {{P2:ps.kills:ps.deaths}} FROM t",
	}

	rows := fixtureRows(t, defs, stmts)
	if len(rows) != len(configFlags) {
		t.Fatalf("%d rows for %d flags", len(rows), len(configFlags))
	}
	if got := analogOf(t, rows, "max-params"); got.analog != 2 {
		t.Errorf("max-params analog = %d, want 2 (the fixture's two-parameter macro)", got.analog)
	}
	if got := analogOf(t, rows, "min-chars"); got.analog != 5 || got.compare != "above" {
		t.Errorf("min-chars analog = %d (%s), want 5 with the default above it (LIT is five bytes)", got.analog, got.compare)
	}
	if got := analogOf(t, rows, "min-occ"); got.analog != 1 || got.compare != "above" {
		t.Errorf("min-occ analog = %d (%s), want 1 (above: default 2)", got.analog, got.compare)
	}
	if got := analogOf(t, rows, "max-macros"); got.analog != 2 {
		t.Errorf("max-macros analog = %d, want 2 (two fixture macros)", got.analog)
	}
	// The net-savings formula on the fixture, countable by hand:
	// LIT: (5 inlined - 8 site) - 5 definition = -8;
	// P2:  (20 inlined - 25 site) - 13 definition = -18.
	if got := analogOf(t, rows, "min-net"); got.analog != -18 {
		t.Errorf("min-net analog = %d, want -18 (P2's hand-computed net)", got.analog)
	}

	// Mutate the catalog: a macro with four parameters joins it.
	defs = append(defs, Definition{Name: "P4", Text: "{{1}} + {{2}} + {{3}} + {{4}}"})
	stmts = append(stmts, "SELECT {{P4:a:b:c:d}} FROM t")
	rows = fixtureRows(t, defs, stmts)

	if got := analogOf(t, rows, "max-params"); got.analog != 4 {
		t.Errorf("max-params analog after adding P4 = %d, want 4", got.analog)
	}
	if got := analogOf(t, rows, "max-macros"); got.analog != 3 {
		t.Errorf("max-macros analog after adding P4 = %d, want 3", got.analog)
	}
	if got := analogOf(t, rows, "max-tokens"); got.analog != 7 {
		t.Errorf("max-tokens analog after adding P4 = %d, want 7 (P4's token count)", got.analog)
	}
	if got := analogOf(t, rows, "min-net"); got.analog != -30 {
		t.Errorf("min-net analog after adding P4 = %d, want -30 (P4's hand-computed net)", got.analog)
	}
	// The statically not-derivable options stay not derivable, with reasons.
	for _, flag := range notDerivableFlags {
		for _, r := range rows {
			if r.flag != flag {
				continue
			}
			if r.derived {
				t.Errorf("-%s derives an analog (%d); the pin says not derivable", flag, r.analog)
			}
			if r.reason == "" {
				t.Errorf("-%s reports not derivable without a reason", flag)
			}
		}
	}
}

// parseAnalogRow finds one option's row in a rendered report and reads
// its columns back: the value, then the rest of the line — for a derived
// row the analog, the comparison and the derivation; for a not-derivable
// row the "not derivable" marker and the reason.
func parseAnalogRow(t *testing.T, out, flag string) (value int, rest []string) {
	t.Helper()
	prefix := "  -" + flag + " "
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			// The effective-configuration block renders the same flag as
			// a bare "flag value" line; an analog row has more columns.
			continue
		}
		v, err := strconv.Atoi(fields[1])
		if err != nil {
			t.Fatalf("value column of -%s is not a number: %q", flag, line)
		}
		return v, fields[2:]
	}
	t.Fatalf("report has no analog row for -%s:\n%s", flag, out)
	return 0, nil
}

// reportFixture is a two-metric fixture over REAL macro names, so the
// report path exercises the production capture and expander end to end.
func reportFixture() []MetricDoc {
	return []MetricDoc{
		{
			Name:     "fixture_human",
			SeedExpr: "SELECT {{HUMAN:ps.steam_id}} FROM player_stats ps WHERE ps.match_id = :match_id",
			Expanded: "SELECT ps.steam_id FROM player_stats ps WHERE ps.match_id = :match_id AND ps.steam_id <> '' AND NOT is_bot_key(ps.steam_id)",
		},
	}
}

// TestReportShowsConfigAnalogs: the report carries the section with a
// row for every flag, the derived rows' values come from the catalog
// capture, and the pinned options report not derivable with their
// reasons. Adding a three-parameter macro to the fixture moves the
// reported MaxParams analog.
func TestReportShowsConfigAnalogs(t *testing.T) {
	render := func(docs []MetricDoc) string {
		var b strings.Builder
		New(docs, DefaultConfig()).Report(&b, &Manifest{}, nil, 0)
		return b.String()
	}

	out := render(reportFixture())
	if !strings.Contains(out, "Configuration options vs today's catalog") {
		t.Fatalf("report has no configuration-analog section:\n%s", out)
	}
	for _, cf := range configFlags {
		if !strings.Contains(out, "  -"+cf.name+" ") {
			t.Errorf("analog section lacks a row for -%s", cf.name)
		}
	}

	// One macro, one argument at the site — the capture probes HUMAN
	// with a single sentinel, so its definition slots once: the
	// MaxParams analog reads 1, above which sits the default 3.
	value, rest := parseAnalogRow(t, out, "max-params")
	if value != 3 {
		t.Errorf("max-params value = %d, want the default 3", value)
	}
	if len(rest) < 3 || rest[0] != "1" || rest[1] != "above" {
		t.Fatalf("max-params row reads %v, want analog 1, default above it", rest)
	}
	if !strings.Contains(strings.Join(rest[2:], " "), "HUMAN") {
		t.Errorf("max-params derivation names no macro: %v", rest[2:])
	}

	// The pinned options: not derivable, with their reasons.
	for _, flag := range notDerivableFlags {
		_, rest := parseAnalogRow(t, out, flag)
		if len(rest) < 3 || rest[0] != "not" || rest[1] != "derivable" {
			t.Errorf("-%s row reads %v, want not derivable", flag, rest)
		}
		if strings.TrimSpace(strings.Join(rest[2:], " ")) == "" {
			t.Errorf("-%s reports not derivable without a reason", flag)
		}
	}

	// Mutate the fixture: SIDE_JOIN carries three parameters, so the
	// reported analog moves from 1 to 3 (at the default).
	docs := append(reportFixture(), MetricDoc{
		Name:     "fixture_side_join",
		SeedExpr: "SELECT {{SIDE_JOIN:sa:e:attacker}} FROM events e",
		Expanded: "SELECT 1 FROM events e LEFT JOIN round_player_sides sa ON sa.match_id = e.match_id",
	})
	out = render(docs)
	_, rest = parseAnalogRow(t, out, "max-params")
	if len(rest) < 3 || rest[0] != "3" || rest[1] != "at" {
		t.Errorf("max-params row after adding SIDE_JOIN reads %v, want analog 3 at", rest)
	}
}

// TestNetSavingsSumToCatalogSaving: the per-macro net savings the analog
// section reports are the catalog's own arithmetic — summed over every
// macro they equal today's saving against fully expanded SQL, so no
// per-macro number can drift from the headline's accounting.
func TestNetSavingsSumToCatalogSaving(t *testing.T) {
	docs, err := LoadBuiltinCorpus()
	if err != nil {
		t.Fatalf("LoadBuiltinCorpus: %v", err)
	}
	o := New(docs, DefaultConfig())
	defs, err := captureToday(o.docs)
	if err != nil {
		t.Fatalf("captureToday: %v", err)
	}
	stmts := make([]string, 0, len(o.docs))
	expanded := 0
	for _, d := range o.docs {
		stmts = append(stmts, d.seedExpr)
		expanded += len(d.orig)
	}
	net, err := netSavings(defs, stmts, store.ExpandMetricMacros)
	if err != nil {
		t.Fatalf("netSavings: %v", err)
	}
	sum := 0
	for _, v := range net {
		sum += v
	}
	want := expanded - Measure(stmts, defs).Total
	if sum != want {
		t.Errorf("net savings sum = %d, want %d (expanded SQL %d - today's catalog total %d)",
			sum, want, expanded, Measure(stmts, defs).Total)
	}
}
