package applycheck_test

import (
	"testing"

	"github.com/ChristianWSmith/spectra/internal/writeback/applycheck"
	"golang.org/x/tools/go/analysis/analysistest"
)

// TestAnalyzer pins the payload rule (plan 4.4): the good cases stay
// clean, the bad cases — a func literal and a method value as an apply —
// carry the expected diagnostics.
func TestAnalyzer(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), applycheck.Analyzer, "a")
}
