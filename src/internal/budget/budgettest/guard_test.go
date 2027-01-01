package budgettest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTestsNeverBuildARealBudget fails when a test file in this module calls budget.New: that budget reads
// the machine's real free memory, so a test can wait on it forever. Tests use budgettest.New (a fake free
// memory) instead. The budget package's own tests are exempt: they install their own fake query.
func TestTestsNeverBuildARealBudget(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	var offenders []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".git", "frontend":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") || strings.Contains(path, filepath.Join("internal", "budget")+string(filepath.Separator)) {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(raw), "budget.New(") {
			offenders = append(offenders, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(offenders) > 0 {
		t.Fatalf("these test files call budget.New (real free memory); use budgettest.New: %v", offenders)
	}
}
