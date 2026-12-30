//go:build !production

package main

import (
	"reflect"
	"testing"
)

// TestSkipFirstRunPromptFlagParses pins the developer-only
// -skip-first-run-prompt flag: it is off by default (the first-run prompt
// still blocks), it parses alongside the existing flags, and it is the only
// option it sets.
func TestSkipFirstRunPromptFlagParses(t *testing.T) {
	def, err := parseCLIArgs(nil)
	if err != nil {
		t.Fatal(err)
	}
	if def.skipFirstRunPrompt {
		t.Error("skipFirstRunPrompt is true without the flag; the first-run prompt must still block by default")
	}

	on, err := parseCLIArgs([]string{"-skip-first-run-prompt"})
	if err != nil {
		t.Fatalf("parse -skip-first-run-prompt: %v", err)
	}
	if !on.skipFirstRunPrompt {
		t.Error("-skip-first-run-prompt did not set skipFirstRunPrompt")
	}
	if on.doExtract || on.importPath != "" || on.cs2Dir != "" {
		t.Errorf("-skip-first-run-prompt set other options: %+v", on)
	}

	both, err := parseCLIArgs([]string{"-skip-first-run-prompt", "-extract", "-cs2", "/x"})
	if err != nil {
		t.Fatalf("parse combined flags: %v", err)
	}
	if !both.skipFirstRunPrompt || !both.doExtract || both.cs2Dir != "/x" {
		t.Errorf("combined flags = %+v, want skip, extract and cs2=/x", both)
	}
	if _, err := parseCLIArgs([]string{"-no-such-flag"}); err == nil {
		t.Error("an unknown flag parsed without error")
	}
}

// TestMapsFlagParses pins -maps: it takes the run's map list with -extract and
// is empty by default (the saved selection applies).
func TestMapsFlagParses(t *testing.T) {
	def, err := parseCLIArgs([]string{"-extract"})
	if err != nil {
		t.Fatal(err)
	}
	if def.maps != "" {
		t.Errorf("maps = %q without the flag, want empty (the saved selection)", def.maps)
	}
	o, err := parseCLIArgs([]string{"-extract", "-maps", "de_dust2,de_nuke"})
	if err != nil {
		t.Fatalf("parse -maps: %v", err)
	}
	if got := parseMapList(o.maps); len(got) != 2 || got[0] != "de_dust2" || got[1] != "de_nuke" {
		t.Errorf("parsed maps = %v, want de_dust2 and de_nuke", got)
	}
}

// TestRenderFlagsParse pins the developer command: -render takes the maps and -detail the resolution, and
// -detail is no longer a flag of the read.
func TestRenderFlagsParse(t *testing.T) {
	opts, err := parseCLIArgs([]string{"-render", "de_dust2,de_nuke", "-detail", "uhd4k"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.render != "de_dust2,de_nuke" || opts.detail != "uhd4k" {
		t.Errorf("parsed render=%q detail=%q", opts.render, opts.detail)
	}
	if _, err := parseCLIArgs([]string{"-extract", "-detail", "uhd4k"}); err == nil {
		t.Error("-detail was accepted with -extract")
	}
}

// TestParseMapList pins the -maps flag: comma-separated, blanks dropped.
func TestParseMapList(t *testing.T) {
	if got := parseMapList(" de_dust2, de_nuke ,,"); !reflect.DeepEqual(got, []string{"de_dust2", "de_nuke"}) {
		t.Errorf("parseMapList = %v", got)
	}
	if got := parseMapList(""); got != nil {
		t.Errorf("empty list = %v, want nil (the saved selection)", got)
	}
}
