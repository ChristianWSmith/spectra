//go:build production

package main

// cliOptions is empty in a release build: the release binary has no
// command-line modes. The one field keeps main's reads of the developer flag
// compiling; it is never set here.
type cliOptions struct {
	skipFirstRunPrompt bool
}

// parseCommandLine ignores its arguments: the release binary always starts the
// app window, and a launcher's arguments (the desktop entry passes %u) are not
// an error.
func parseCommandLine([]string) cliOptions {
	return cliOptions{}
}

// refuseHeldCommand has nothing to refuse in a release build: every start is a window.
func refuseHeldCommand(cliOptions) {}

// runCommandModes runs no command in a release build.
func runCommandModes(cliOptions) bool {
	return false
}
