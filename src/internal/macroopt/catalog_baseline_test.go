package macroopt

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

// The committed baseline of TODAY's catalog — the "today" side of the
// report's headline comparison (cost.go): every builtin metric's stored
// macro-form expression (what the editor shows) and every macro
// definition's text, both captured through the production pipeline
// (LoadBuiltinCorpus + captureToday). Like the repo's other golden
// fixtures it is regenerated only deliberately:
//
//	go test ./internal/macroopt -run TestTodayCatalogMatchesBaseline -update
//
// and the diff is explained when committed: a change to this file IS a
// change to what ships as the catalog.

var updateCatalogBaseline = flag.Bool("update", false,
	"rewrite testdata/catalog_baseline.json from the current builtin catalog")

// catalogBaseline is the committed record: the statements as stored, and
// each macro's definition text in the slot form the accounting measures.
type catalogBaseline struct {
	Metrics []baselineMetric `json:"metrics"`
	Macros  []Definition     `json:"macros"`
}

// baselineMetric is one builtin metric's identity and stored macro form.
type baselineMetric struct {
	Name string `json:"name"`
	Expr string `json:"expr"`
}

// currentCatalogBaseline captures today's catalog exactly as the run's
// report prices it: statements and definitions from the live seeds.
func currentCatalogBaseline(t *testing.T) catalogBaseline {
	t.Helper()
	docs, err := LoadBuiltinCorpus()
	if err != nil {
		t.Fatalf("LoadBuiltinCorpus: %v", err)
	}
	o := New(docs, DefaultConfig())
	defs, err := captureToday(o.docs)
	if err != nil {
		t.Fatalf("capture today's definitions: %v", err)
	}
	out := catalogBaseline{Macros: defs}
	for _, d := range o.docs {
		out.Metrics = append(out.Metrics, baselineMetric{Name: d.name, Expr: d.seedExpr})
	}
	if len(out.Metrics) == 0 || len(out.Macros) == 0 {
		t.Fatalf("empty capture: %d metrics, %d macros", len(out.Metrics), len(out.Macros))
	}
	return out
}

// TestTodayCatalogMatchesBaseline requires the live capture to equal the
// committed baseline byte for byte — same metrics, same order, same
// statements, same definition texts. No normalization of any kind; a
// mismatch means the catalog changed and the baseline must be
// regenerated deliberately with the diff explained.
func TestTodayCatalogMatchesBaseline(t *testing.T) {
	got := currentCatalogBaseline(t)
	data, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatalf("encode baseline: %v", err)
	}
	data = append(data, '\n')
	path := filepath.Join("testdata", "catalog_baseline.json")

	if *updateCatalogBaseline {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create testdata: %v", err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatalf("write baseline: %v", err)
		}
		t.Logf("wrote %s (%d metrics, %d macros, %d bytes)",
			path, len(got.Metrics), len(got.Macros), len(data))
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read baseline %s: %v", path, err)
	}
	if string(data) == string(want) {
		return
	}
	n := len(want)
	if len(data) < n {
		n = len(data)
	}
	off := 0
	for off < n && data[off] == want[off] {
		off++
	}
	t.Errorf("today's catalog differs from the committed baseline at byte %d (capture %s, baseline %s)\n"+
		"regenerate deliberately with -update and explain the diff",
		off, clip(string(data), off), clip(string(want), off))
}
