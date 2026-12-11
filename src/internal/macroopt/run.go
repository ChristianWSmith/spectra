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

// runOptions are Run's non-Config knobs: where the manifest and the
// report are written.
type runOptions struct {
	outPath    string
	reportPath string
}

// configFlag binds one Config field to its command-line flag: the name
// --help shows, the help sentence, and the field the flag writes.
type configFlag struct {
	name  string
	usage string
	field func(*Config) *int
}

// configFlags is THE registration list, in DefaultConfig's order: every
// Config field exactly once. The command line (parseFlags) and the
// report's effective-configuration section both read it, so a flag and
// the report can never drift apart; TestConfigFlagsCoverEveryConfigField
// pins the bijection with Config's fields, so a field added later fails
// the test until it joins this table.
var configFlags = []configFlag{
	{"min-occ", "minimum occurrences for a fragment to be a candidate",
		func(c *Config) *int { return &c.MinOccurrences }},
	{"min-chars", "minimum definition size in bytes for a literal macro",
		func(c *Config) *int { return &c.MinFragmentChars }},
	{"min-seed-tokens", "token length the literal search starts from",
		func(c *Config) *int { return &c.MinSeedTokens }},
	{"max-tokens", "maximum token length of a candidate",
		func(c *Config) *int { return &c.MaxTokens }},
	{"min-fixed-tokens", "minimum fixed tokens in a parameterized macro",
		func(c *Config) *int { return &c.MinFixedTokens }},
	{"min-fixed-chars", "minimum fixed bytes in a parameterized macro",
		func(c *Config) *int { return &c.MinFixedChars }},
	{"max-params", "maximum parameter slots per macro",
		func(c *Config) *int { return &c.MaxParams }},
	{"max-arg-tokens", "maximum tokens in one parameter's argument",
		func(c *Config) *int { return &c.MaxArgTokens }},
	{"window-span", "tokens on each side of a seed occurrence the search considers",
		func(c *Config) *int { return &c.WindowSpan }},
	{"penalty", "byte cost charged per macro introduced",
		func(c *Config) *int { return &c.MacroPenalty }},
	{"min-net", "minimum net byte savings to extract a macro",
		func(c *Config) *int { return &c.MinNetSavings }},
	{"def-weight", "multiplier on definition bytes in the net score",
		func(c *Config) *int { return &c.DefWeight }},
	{"inv-weight", "multiplier on invocation bytes in the net score",
		func(c *Config) *int { return &c.InvWeight }},
	{"arg-weight", "multiplier on argument bytes in the net score",
		func(c *Config) *int { return &c.ArgWeight }},
	{"max-macros", "maximum macros the greedy loop may extract",
		func(c *Config) *int { return &c.MaxMacros }},
	{"max-iterations", "maximum iterations of the greedy loop",
		func(c *Config) *int { return &c.MaxIterations }},
	{"max-candidates", "maximum literal candidates held per discovery round",
		func(c *Config) *int { return &c.MaxCandidates }},
	{"max-total-occurrences", "maximum total occurrences counted per discovery round",
		func(c *Config) *int { return &c.MaxTotalOccurrences }},
	{"max-seeds", "maximum parameterized seeds per discovery round",
		func(c *Config) *int { return &c.MaxSeeds }},
	{"max-seed-occurrences", "maximum occurrences considered per seed",
		func(c *Config) *int { return &c.MaxSeedOccurrences }},
	{"max-groups-per-seed", "maximum anti-unification groups per seed",
		func(c *Config) *int { return &c.MaxGroupsPerSeed }},
	{"max-residuals", "maximum repeated fragments kept in the report",
		func(c *Config) *int { return &c.MaxResiduals }},
}

// parseFlags builds macroopt's flag set and parses args into it. Every
// Config field is bound through configFlags with its own current value
// as the default, so --help always prints DefaultConfig's numbers and a
// run with no flags is unchanged. The two output paths are the only
// flags that are not Config fields. The flag set is returned for callers
// that enumerate it (the coverage test).
func parseFlags(cfg *Config, opts *runOptions, args []string, stderr io.Writer) (*flag.FlagSet, error) {
	fs := flag.NewFlagSet("macroopt", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.outPath, "o", defaultManifestPath(), "manifest JSON output path (`-` for stdout)")
	fs.StringVar(&opts.reportPath, "report", "", "report output path (default: stdout)")
	for _, cf := range configFlags {
		p := cf.field(cfg)
		fs.IntVar(p, cf.name, *p, cf.usage)
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: macroopt [flags]")
		_, _ = fmt.Fprintln(stderr, "")
		_, _ = fmt.Fprintln(stderr, "Analyzes the fully expanded SQL of every builtin metric and proposes a")
		_, _ = fmt.Fprintln(stderr, "compact macro dictionary (literal + parameterized) that reconstructs each")
		_, _ = fmt.Fprintln(stderr, "metric exactly. Read-only: it never edits the metric catalog.")
		_, _ = fmt.Fprintln(stderr, "")
		fs.PrintDefaults()
	}
	return fs, fs.Parse(args)
}

// Run is the dev tool's entry point (cmd/macroopt's five-line wrapper
// calls it, mirroring cs2find/RunDevTool): parse flags, load the builtin
// corpus through the production pipeline, optimize, validate, write the
// manifest and print the report. Exit codes: 0 success, 1 reconstruction
// validation failed, 2 the run could not start.
func Run(args []string, stdout, stderr io.Writer) int {
	cfg := DefaultConfig()
	var opts runOptions
	if _, err := parseFlags(&cfg, &opts, args, stderr); err != nil {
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
	if err := writeOutput(opts.outPath, data, stdout, stderr); err != nil {
		_, _ = fmt.Fprintf(stderr, "macroopt: %v\n", err)
		return 2
	}

	reportSink := stdout
	if opts.reportPath != "" {
		f, err := os.Create(opts.reportPath)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "macroopt: create report: %v\n", err)
			return 2
		}
		defer func() { _ = f.Close() }()
		reportSink = f
	}
	o.Report(reportSink, m, fails, time.Since(start))
	if opts.outPath != "-" {
		_, _ = fmt.Fprintf(reportSink, "\nManifest written to %s\n", opts.outPath)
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
