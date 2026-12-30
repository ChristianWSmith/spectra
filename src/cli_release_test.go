//go:build production

package main

import "testing"

// TestReleaseIgnoresCommandLine pins the release build: every argument it
// receives, the developer flags included, parses to no option and runs no
// command, so a launcher's %u or a stray flag starts the app window.
func TestReleaseIgnoresCommandLine(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"-import", "match.dem"},
		{"-extract", "-maps", "de_dust2"},
		{"-skip-first-run-prompt"},
		{"-no-such-flag"},
		{"spectra://open"},
	} {
		if o := parseCommandLine(args); o != (cliOptions{}) {
			t.Errorf("parseCommandLine(%q) = %+v, want no options", args, o)
		}
	}
	if runCommandModes(cliOptions{}) {
		t.Error("runCommandModes ran a command in a release build")
	}
}
