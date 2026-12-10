package macroopt

import "testing"

// The real catalog end to end: every builtin metric, discovered, scored,
// extracted and validated with the shipped defaults. This pins the spec
// §10 completion claim on the actual production definitions — all builtin
// metrics reconstruct their original expansion exactly, and the proposal
// compresses the corpus.
func TestBuiltinCatalogOptimizesAndReconstructs(t *testing.T) {
	docs, err := LoadBuiltinCorpus()
	if err != nil {
		t.Fatalf("LoadBuiltinCorpus: %v", err)
	}
	if len(docs) == 0 {
		t.Fatal("no builtin metrics loaded")
	}
	// Corpus contract: deterministic order and a non-empty expansion.
	for i, d := range docs {
		if d.Expanded == "" {
			t.Errorf("%s: empty expansion", d.Name)
		}
		if i > 0 && docs[i-1].Name >= d.Name {
			t.Errorf("corpus not sorted by name: %q then %q", docs[i-1].Name, d.Name)
		}
	}

	o := New(docs, DefaultConfig())
	rejects := o.Optimize()
	if len(o.macros) == 0 {
		t.Fatal("no macros discovered over the real catalog")
	}
	fails := o.Validate()
	fails = append(fails, o.ValidateMacros()...)
	if len(fails) > 0 {
		t.Fatalf("reconstruction failed for %d metrics, first: %+v", len(fails), fails[0])
	}
	m := o.BuildManifest(fails)
	if !m.Validation.OK || m.Validation.Checked != len(docs) {
		t.Errorf("validation = %+v over %d docs", m.Validation, len(docs))
	}
	if m.Stats.SavingsBytes <= 0 {
		t.Errorf("no compression: %+v", m.Stats)
	}
	if m.Stats.ParameterizedMacros == 0 {
		t.Error("no parameterized macros discovered over the real catalog")
	}
	if m.Stats.MacrosDiscovered == 0 && len(rejects) == 0 {
		t.Error("neither macros nor residuals reported")
	}
	if _, err := m.Marshal(); err != nil {
		t.Errorf("marshal: %v", err)
	}
}
