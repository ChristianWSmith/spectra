package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestTestOnlyPackageValuesAreInfra: a value a test file reads directly is
// test infrastructure when its package is one no production package imports,
// and a test-only finding when it sits in a production package. A value
// nothing uses is unreachable in both.
func TestTestOnlyPackageValuesAreInfra(t *testing.T) {
	requireGoCommand(t)
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":  "module example.com/syn\n\ngo 1.22\n",
		"main.go": "package main\n\nimport \"example.com/syn/lib\"\n\nfunc main() { lib.Run() }\n",
		"lib/lib.go": "package lib\n\nvar OnlyTested = 1\n\nvar runs int\n\n" +
			"func Run() { runs++; println(runs) }\n",
		"fixture/fixture.go": "package fixture\n\nvar Shared = 2\n\nvar Orphan = 3\n",
		"lib/lib_test.go": "package lib\n\nimport (\n\t\"testing\"\n\n\t\"example.com/syn/fixture\"\n)\n\n" +
			"func TestRun(t *testing.T) {\n\tif OnlyTested == fixture.Shared {\n\t\tt.Fatal()\n\t}\n\tRun()\n}\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := loadScan(dir)
	if err != nil {
		t.Fatalf("loadScan: %v", err)
	}
	s.collectDecls()
	s.collectRoots()
	s.collectServices()
	s.buildGraphs()
	s.collectUses()
	s.markTestInfra()
	s.markIfaceSatisfied()
	b := s.classify()
	for _, c := range []struct {
		bucket string
		got    []finding
		want   []string
	}{
		{"test infrastructure", b.infra, []string{"Shared"}},
		{"test-only", b.testOnly, []string{"OnlyTested"}},
		{"unreachable", b.unreached, []string{"Orphan"}},
	} {
		var names []string
		for _, f := range c.got {
			names = append(names, f.d.name)
		}
		slices.Sort(names)
		if !slices.Equal(names, c.want) {
			t.Errorf("%s = %v, want %v", c.bucket, names, c.want)
		}
	}
}
