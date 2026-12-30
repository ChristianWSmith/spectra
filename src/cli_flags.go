//go:build !production

package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// cliOptions is the parsed command line (see parseCLIArgs). Only development
// builds have command-line modes; a release build parses nothing (cli_release.go).
type cliOptions struct {
	importPath string
	doExtract  bool
	cs2Dir     string
	// maps is the -maps list for -extract: the maps this run extracts instead
	// of the saved selection (comma-separated map names). Empty = saved.
	maps string
	// render is the -render list: the maps whose high-res render is drawn this run (comma-separated).
	render string
	// detail is the -detail resolution key of -render (empty: the stored setting).
	detail string
	// exportData and importData are the -export-data and -import-data archive paths (the CS2 data zip).
	exportData string
	importData string
	// skipFirstRunPrompt is the developer-only -skip-first-run-prompt flag.
	skipFirstRunPrompt bool
}

// parseCommandLine parses the command line (args excludes the program name)
// and exits on -h (0) or a bad flag (2).
func parseCommandLine(args []string) cliOptions {
	opts, err := parseCLIArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		os.Exit(0)
	}
	if err != nil {
		os.Exit(2)
	}
	return opts
}

// parseCLIArgs parses the command line. It uses its own FlagSet so the flag
// definitions are testable; ContinueOnError returns the error (flag.ErrHelp
// for -h) instead of exiting.
func parseCLIArgs(args []string) (cliOptions, error) {
	var o cliOptions
	fs := flag.NewFlagSet("spectra", flag.ContinueOnError)
	fs.StringVar(&o.importPath, "import", "", "import a demo, print the result, exit (reads the CS2 data first if it is missing; no time limit, Ctrl-C cancels it)")
	fs.BoolVar(&o.doExtract, "extract", false, "read the CS2 data (map data, icons, sounds), print the result, exit; Ctrl-C cancels it before anything is changed")
	fs.StringVar(&o.cs2Dir, "cs2", "", "CS2 install folder for -extract, -import and -render (default: the folder saved in Settings, else auto-detect)")
	fs.StringVar(&o.render, "render", "", "draw the high-res renders of these maps, comma-separated (e.g. de_dust2,de_nuke), print the result, exit; the maps must be read first; Ctrl-C keeps the maps already finished")
	fs.StringVar(&o.detail, "detail", "", "with -render: the resolution sd, hd, fhd, qhd or uhd4k; default the stored setting (Settings > CS2 data)")
	fs.StringVar(&o.maps, "maps", "", "with -extract: the maps to extract this run, comma-separated (e.g. de_dust2,de_nuke); default the saved selection (Settings > Maps)")
	fs.BoolVar(&o.skipFirstRunPrompt, "skip-first-run-prompt", false,
		"DEVELOPMENT ONLY: hide the first-run CS2 data prompt for this launch. Extracts nothing and changes no stored data; the app otherwise behaves as normal")
	fs.StringVar(&o.exportData, "export-data", "", "write the extracted CS2 data (maps, renders, icons, sounds, database rows) to this .zip, print the result, exit")
	fs.StringVar(&o.importData, "import-data", "", "read extracted CS2 data from this .zip into the data folder (no CS2 install needed), print the result, exit")
	if err := fs.Parse(args); err != nil {
		return cliOptions{}, err
	}
	if o.detail != "" && o.render == "" {
		return cliOptions{}, errors.New("-detail goes with -render: the read draws no resolution")
	}
	if o.exportData != "" || o.importData != "" {
		if o.exportData != "" && o.importData != "" {
			return cliOptions{}, errors.New("-export-data and -import-data cannot be given together")
		}
		if o.doExtract || o.render != "" || o.importPath != "" {
			return cliOptions{}, errors.New("-export-data and -import-data run alone: they cannot be given with -extract, -render or -import")
		}
	}
	return o, nil
}

// commandMode reports whether the parsed flags ask for a headless command
// rather than the app window.
func commandMode(o cliOptions) bool {
	return o.exportData != "" || o.importData != "" || o.doExtract ||
		o.render != "" || o.importPath != ""
}

// refuseHeldCommand is the command-side answer to a held data folder: when the
// flags ask for a command, the sentence goes to stderr and the process exits 1
// with nothing written. A plain start returns and the caller shows the window.
func refuseHeldCommand(o cliOptions) {
	if !commandMode(o) {
		return
	}
	fmt.Fprintln(os.Stderr, alreadyRunningText)
	os.Exit(1)
}

// runCommandModes runs the headless command the flags ask for and reports true
// when one ran (main returns then). Each mode exits or returns on its own.
func runCommandModes(opts cliOptions) bool {
	if opts.exportData != "" {
		runExportData(opts.exportData)
		return true
	}
	if opts.importData != "" {
		runImportData(opts.importData)
		return true
	}
	if opts.doExtract {
		runExtract(opts.cs2Dir, parseMapList(opts.maps))
		return true
	}
	if opts.render != "" {
		runRender(opts.cs2Dir, parseMapList(opts.render), opts.detail)
		return true
	}
	if opts.importPath != "" {
		if ok, _ := assetsReadyAtStart(); !ok {
			fmt.Println("import: CS2 data missing, reading it first")
			runExtract(opts.cs2Dir, nil)
		}
		os.Exit(runImport(opts.importPath))
	}
	return false
}

// assetsReadyAtStart is assetsReady for the headless paths that run before the
// store is opened for the app: it opens the store for the one check.
func assetsReadyAtStart() (bool, []string) {
	st, err := store.Open(data.DBPath())
	if err != nil {
		return false, []string{err.Error()}
	}
	defer func() { _ = st.Close() }()
	return assetsReady(st)
}

// parseMapList splits a comma-separated -maps value into map names, trimming
// blanks. An empty value is nil (the saved selection).
func parseMapList(list string) []string {
	var out []string
	for _, m := range strings.Split(list, ",") {
		if m = strings.TrimSpace(m); m != "" {
			out = append(out, m)
		}
	}
	return out
}
