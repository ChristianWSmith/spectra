package store

import (
	"os"
	"regexp"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

func TestExpandMetricMacrosConstants(t *testing.T) {
	got, err := ExpandMetricMacros("SELECT {{CONST:UTIL_BLIND_FLOOR_MS}} AS a, {{CONST:BURST_MIN_SHOTS}} AS b")
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if want := "SELECT 300 AS a, 4 AS b"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if _, err := ExpandMetricMacros("SELECT {{CONST:NO_SUCH_CONST}}"); err == nil {
		t.Fatal("unknown constant name: want error, got nil")
	}
}

// TestUtilityPriceConstantsMatchModels pins the six UTIL_PRICE_* constants (the SQL
// side of unused_utility_at_death) to models.UtilityPrice, the Go price table, so the
// two tables cannot drift apart.
func TestUtilityPriceConstantsMatchModels(t *testing.T) {
	cases := map[string]string{
		"UTIL_PRICE_FLASH":      "Flashbang",
		"UTIL_PRICE_SMOKE":      "Smoke Grenade",
		"UTIL_PRICE_HE":         "HE Grenade",
		"UTIL_PRICE_MOLOTOV":    "Molotov",
		"UTIL_PRICE_INCENDIARY": "Incendiary Grenade",
		"UTIL_PRICE_DECOY":      "Decoy Grenade",
	}
	for constName, item := range cases {
		c, ok := metricConstants[constName]
		if !ok {
			t.Errorf("constant %s missing from metricConstants", constName)
			continue
		}
		if want := models.UtilityPrice(item); c.Value != float64(want) {
			t.Errorf("%s = %v, models.UtilityPrice(%q) = %d", constName, c.Value, item, want)
		}
	}
}

// TestMetricConstantsAreTheSQLEntries pins that metricConstants is exactly the registry's
// SQL-consumer entries, with their values and docs: the table derives, it is not a second copy.
func TestMetricConstantsAreTheSQLEntries(t *testing.T) {
	want := map[string]thresholds.Entry{}
	for _, e := range thresholds.All {
		if e.Consumers.SQL {
			want[e.Name] = e
		}
	}
	if len(metricConstants) != len(want) {
		t.Fatalf("metricConstants has %d rows, the registry has %d SQL entries", len(metricConstants), len(want))
	}
	for name, e := range want {
		c, ok := metricConstants[name]
		if !ok {
			t.Errorf("registry SQL entry %s missing from metricConstants", name)
			continue
		}
		if c.Value != e.Value || c.Comment != e.Doc {
			t.Errorf("%s: metricConstants %+v != registry value %v doc %q", name, c, e.Value, e.Doc)
		}
	}
}

// constNameRE matches a `{{CONST:NAME}}` reference in a text.
var constNameRE = regexp.MustCompile(`\{\{CONST:([A-Z][A-Z0-9_]*)\}\}`)

// TestEveryConstMacroInTheSeedResolves pins that every {{CONST:X}} written in the schema and the
// seed macro source names a registry SQL entry (the doc-comment placeholder NAME aside).
func TestEveryConstMacroInTheSeedResolves(t *testing.T) {
	for _, file := range []string{"schema.sql", "seed_macros.go"} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		for _, m := range constNameRE.FindAllStringSubmatch(string(raw), -1) {
			if m[1] == "NAME" {
				continue
			}
			if _, ok := metricConstants[m[1]]; !ok {
				t.Errorf("%s: {{CONST:%s}} is not a threshold registry SQL entry", file, m[1])
			}
		}
	}
}

// TestManualListsEveryConstMacro pins the metric-language manual's constant list against the
// registry: every SQL entry is named in the manual, and every CONST it names resolves.
func TestManualListsEveryConstMacro(t *testing.T) {
	raw, err := os.ReadFile("../../frontend/src/lib/docs/manuals/metric-language.js")
	if err != nil {
		t.Fatalf("read manual: %v", err)
	}
	manual := string(raw)
	for name := range metricConstants {
		if !regexp.MustCompile(`\b` + name + `\b`).MatchString(manual) {
			t.Errorf("the metric manual does not name the constant %s", name)
		}
	}
	for _, m := range constNameRE.FindAllStringSubmatch(manual, -1) {
		if m[1] == "NAME" {
			continue
		}
		if _, ok := metricConstants[m[1]]; !ok {
			t.Errorf("the metric manual names {{CONST:%s}}, not a registry SQL entry", m[1])
		}
	}
}
