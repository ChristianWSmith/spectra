package applycheck_test

import (
	"os/exec"
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback/applycheck"
	"golang.org/x/tools/go/analysis/analysistest"
)

// TestAnalyzer pins the payload rule (plan 4.4): the good cases stay
// clean, the bad cases — a func literal and a method value as an apply —
// carry the expected diagnostics.
func TestAnalyzer(t *testing.T) {
	// analysistest loads the testdata package with the go command. Skip only
	// where go is not on PATH (Wine's Windows runs); GitHub's Windows runner has it.
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("needs the go command on PATH: %v", err)
	}
	analysistest.Run(t, analysistest.TestData(), applycheck.Analyzer, "a")
}
