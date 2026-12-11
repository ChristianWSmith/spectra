package macroopt

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Run is the dev tool's entry point (cmd/macroopt's five-line wrapper
// calls it, mirroring cs2find/RunDevTool): parse flags, load the builtin
// corpus through the production pipeline, optimize, validate, write the
// manifest and print the report. Exit codes: 0 success, 1 reconstruction
// validation failed, 2 the run could not start.
func Run(args []string, stdout, stderr io.Writer) int {
	cfg := DefaultConfig()
	fs := flag.NewFlagSet("macroopt", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPath := fs.String("o", defaultManifestPath(), "manifest JSON output path (`-` for stdout)")
	reportPath := fs.String("report", "", "report output path (default: stdout)")
	fs.IntVar(&cfg.MinOccurrences, "min-occ", cfg.MinOccurrences, "minimum occurrences for a fragment to be a candidate")
	fs.IntVar(&cfg.MinFragmentChars, "min-chars", cfg.MinFragmentChars, "minimum definition size in bytes for a literal macro")
	fs.IntVar(&cfg.MinFixedTokens, "min-fixed-tokens", cfg.MinFixedTokens, "minimum fixed tokens in a parameterized macro")
	fs.IntVar(&cfg.MinFixedChars, "min-fixed-chars", cfg.MinFixedChars, "minimum fixed bytes in a parameterized macro")
	fs.IntVar(&cfg.MaxParams, "max-params", cfg.MaxParams, "maximum parameter slots per macro")
	fs.IntVar(&cfg.MacroPenalty, "penalty", cfg.MacroPenalty, "byte cost charged per macro introduced")
	fs.IntVar(&cfg.MinNetSavings, "min-net", cfg.MinNetSavings, "minimum net byte savings to extract a macro")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: macroopt [flags]")
		_, _ = fmt.Fprintln(stderr, "")
		_, _ = fmt.Fprintln(stderr, "Analyzes the fully expanded SQL of every builtin metric and proposes a")
		_, _ = fmt.Fprintln(stderr, "compact macro dictionary (literal + parameterized) that reconstructs each")
		_, _ = fmt.Fprintln(stderr, "metric exactly. Read-only: it never edits the metric catalog.")
		_, _ = fmt.Fprintln(stderr, "")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}

	start := time.Now()
	docs, err := LoadBuiltinCorpus()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "macroopt: %v\n", err)
		return 2
	}
	o := New(docs, cfg)
	o.Optimize()
	fails := o.Validate()
	fails = append(fails, o.ValidateMacros()...)
	m := o.BuildManifest(fails)
	if m.Representation == nil || m.Representation.CaptureError != "" {
		msg := "today's catalog could not be captured"
		if m.Representation != nil && m.Representation.CaptureError != "" {
			msg = m.Representation.CaptureError
		}
		_, _ = fmt.Fprintf(stderr, "macroopt: %v\n", msg)
		return 2
	}

	data, err := m.Marshal()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "macroopt: encode manifest: %v\n", err)
		return 2
	}
	if err := writeOutput(*outPath, data, stdout, stderr); err != nil {
		_, _ = fmt.Fprintf(stderr, "macroopt: %v\n", err)
		return 2
	}

	reportSink := stdout
	if *reportPath != "" {
		f, err := os.Create(*reportPath)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "macroopt: create report: %v\n", err)
			return 2
		}
		defer func() { _ = f.Close() }()
		reportSink = f
	}
	o.Report(reportSink, m, fails, time.Since(start))
	if *outPath != "-" {
		_, _ = fmt.Fprintf(reportSink, "\nManifest written to %s\n", *outPath)
	}
	if len(fails) > 0 {
		_, _ = fmt.Fprintf(stderr, "macroopt: VALIDATION FAILED — %d metric(s) do not reconstruct; the proposal is not valid\n", len(fails))
		return 1
	}
	return 0
}

// defaultManifestPath is <tmp>/macroopt/manifest.json — outside the
// working tree, so a default run never writes into the repo (the cs2find
// precedent for dev-tool output).
func defaultManifestPath() string {
	return filepath.Join(os.TempDir(), "macroopt", "manifest.json")
}

// writeOutput writes the manifest to path ("-" = stdout), warning when a
// file target sits inside the working tree (never failing: a developer may
// want it beside the code on purpose).
func writeOutput(path string, data []byte, stdout, stderr io.Writer) error {
	if path == "-" {
		_, err := stdout.Write(data)
		return err
	}
	if abs, err := filepath.Abs(path); err == nil {
		if wd, err := os.Getwd(); err == nil && strings.HasPrefix(abs, wd+string(os.PathSeparator)) {
			_, _ = fmt.Fprintf(stderr, "macroopt: warning: %s is inside the working tree\n", path)
		}
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create output folder: %w", err)
		}
	}
	return os.WriteFile(path, data, 0o644)
}
