package macroopt

import (
	"flag"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// The command line covers Config: every field is settable, exactly one
// flag writes it, and the flags that are not Config fields are exactly
// the output paths. parseFlags — the constructor Run uses — is the only
// registration site, so these tests exercise the production flag set.

// pathFlags are Run's output knobs: the only flags that do not write a
// Config field. A new non-Config flag must be declared here (and the
// report's effective-configuration section does not carry it).
var pathFlags = []string{"o", "report"}

// probeSet builds the flag set through the production constructor over a
// fresh DefaultConfig.
func probeSet(t *testing.T, args ...string) (*flag.FlagSet, *Config, *runOptions) {
	t.Helper()
	cfg := DefaultConfig()
	opts := &runOptions{}
	fs, err := parseFlags(&cfg, opts, args, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags(%q): %v", args, err)
	}
	return fs, &cfg, opts
}

// configFieldNames lists Config's fields in declaration order and fails
// if one is not an int: the flag probe below writes and compares ints.
func configFieldNames(t *testing.T) []string {
	t.Helper()
	typ := reflect.TypeOf(Config{})
	names := make([]string, 0, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Type.Kind() != reflect.Int {
			t.Fatalf("Config.%s is %s; the flag coverage probe compares int fields", f.Name, f.Type)
		}
		names = append(names, f.Name)
	}
	return names
}

// changedFields returns the Config fields whose value differs from want.
func changedFields(got, want Config) []string {
	gv, wv := reflect.ValueOf(got), reflect.ValueOf(want)
	names := make([]string, 0, 2)
	for i := 0; i < gv.NumField(); i++ {
		if gv.Field(i).Int() != wv.Field(i).Int() {
			names = append(names, gv.Type().Field(i).Name)
		}
	}
	return names
}

// TestConfigFlagsCoverEveryConfigField pins the bijection: every Config
// field is written by exactly one registered flag, every flag writes
// exactly one field (or is a declared output path), and every flag carries
// help text. A Config field added without a flag — or a second flag on an
// existing field — fails here.
func TestConfigFlagsCoverEveryConfigField(t *testing.T) {
	fs, _, _ := probeSet(t)

	owner := map[string]string{} // flag name -> the Config field it writes ("" = path flag)
	fs.VisitAll(func(f *flag.Flag) {
		if f.Usage == "" {
			t.Errorf("flag -%s has no help text", f.Name)
		}
		// A sentinel no default can collide with: every default is positive.
		sentinel := -(len(owner) + 1)
		cfg := DefaultConfig()
		var opts runOptions
		if _, err := parseFlags(&cfg, &opts,
			[]string{"-" + f.Name + "=" + strconv.Itoa(sentinel)}, io.Discard); err != nil {
			t.Fatalf("parsing -%s: %v", f.Name, err)
		}
		changed := changedFields(cfg, DefaultConfig())
		switch len(changed) {
		case 0:
			owner[f.Name] = "" // a path flag: it writes no Config field
		case 1:
			owner[f.Name] = changed[0]
		default:
			t.Errorf("flag -%s changed %d Config fields: %v", f.Name, len(changed), changed)
		}
	})

	// Exactly the declared paths are the field-less flags.
	for _, p := range pathFlags {
		got, known := owner[p]
		if !known {
			t.Errorf("declared path flag -%s is not registered", p)
		} else if got != "" {
			t.Errorf("path flag -%s writes Config.%s", p, got)
		}
	}
	for name, field := range owner {
		if field == "" && !isPathFlag(name) {
			t.Errorf("flag -%s writes no Config field and is not a declared path flag", name)
		}
	}

	// Every Config field is owned by exactly one flag.
	claims := map[string][]string{}
	for name, field := range owner {
		if field != "" {
			claims[field] = append(claims[field], name)
		}
	}
	for _, field := range configFieldNames(t) {
		switch flags := claims[field]; len(flags) {
		case 1:
			// covered exactly once
		case 0:
			t.Errorf("Config.%s has no flag", field)
		default:
			t.Errorf("Config.%s is written by %d flags: %v", field, len(flags), flags)
		}
	}
}

func isPathFlag(name string) bool {
	for _, p := range pathFlags {
		if p == name {
			return true
		}
	}
	return false
}

// TestNoFlagsRunsOnDefaultConfig: an empty command line leaves the config
// equal to DefaultConfig, so a plain run behaves exactly as before flags
// covered the whole struct.
func TestNoFlagsRunsOnDefaultConfig(t *testing.T) {
	_, cfg, opts := probeSet(t)
	if *cfg != DefaultConfig() {
		t.Errorf("empty flags gave %+v, want DefaultConfig %+v", *cfg, DefaultConfig())
	}
	if opts.reportPath != "" {
		t.Errorf("report path = %q, want empty (report defaults to stdout)", opts.reportPath)
	}
	if opts.outPath != defaultManifestPath() {
		t.Errorf("manifest path = %q, want %q", opts.outPath, defaultManifestPath())
	}
}

// TestSearchBoundsFlagsSetConfig exercises the flags that were added for
// the search bounds and loop caps end to end: each reaches its field, and
// nothing else moves.
func TestSearchBoundsFlagsSetConfig(t *testing.T) {
	_, cfg, _ := probeSet(t,
		"-min-seed-tokens=5",
		"-max-tokens=9",
		"-max-arg-tokens=4",
		"-window-span=2",
		"-max-macros=11",
		"-max-iterations=7",
		"-max-candidates=13",
		"-max-total-occurrences=17",
		"-max-seeds=19",
		"-max-seed-occurrences=23",
		"-max-groups-per-seed=29",
		"-max-residuals=31",
	)
	want := DefaultConfig()
	want.MinSeedTokens = 5
	want.MaxTokens = 9
	want.MaxArgTokens = 4
	want.WindowSpan = 2
	want.MaxMacros = 11
	want.MaxIterations = 7
	want.MaxCandidates = 13
	want.MaxTotalOccurrences = 17
	want.MaxSeeds = 19
	want.MaxSeedOccurrences = 23
	want.MaxGroupsPerSeed = 29
	want.MaxResiduals = 31
	if *cfg != want {
		t.Errorf("flags did not produce the expected config\ndiffering from want: %v\ngot  %+v\nwant %+v",
			changedFields(*cfg, want), *cfg, want)
	}
}

// TestCostWeightFlagsSetConfig exercises the per-bucket cost-weight flags
// end to end: each reaches its field, and nothing else moves.
func TestCostWeightFlagsSetConfig(t *testing.T) {
	_, cfg, _ := probeSet(t,
		"-def-weight=2",
		"-inv-weight=3",
		"-arg-weight=4",
	)
	want := DefaultConfig()
	want.DefWeight = 2
	want.InvWeight = 3
	want.ArgWeight = 4
	if *cfg != want {
		t.Errorf("flags did not produce the expected config\ndiffering from want: %v\ngot  %+v\nwant %+v",
			changedFields(*cfg, want), *cfg, want)
	}
}

// TestReportShowsEffectiveConfig: the report ends with every flag and the
// value the run used, so a run can be reproduced from its own report.
func TestReportShowsEffectiveConfig(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxSeeds = 7
	cfg.WindowSpan = 2
	o := &Optimizer{cfg: cfg}
	var b strings.Builder
	o.Report(&b, &Manifest{}, nil, 0)
	out := b.String()
	if !strings.Contains(out, "Effective configuration") {
		t.Fatalf("report has no effective-configuration section:\n%s", out)
	}
	for _, cf := range configFlags {
		want := fmt.Sprintf("  -%-24s %d", cf.name, *cf.field(&cfg))
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q", want)
		}
	}
}
