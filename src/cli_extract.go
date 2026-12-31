//go:build !production

package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ChristianWSmith/spectra/internal/budget"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// runExtract runs every CS2 asset extractor headlessly: radar map packs (the
// map selection), equipment icons, sounds, weapons. cs2Dir is the folder
// holding pak01_dir.vpk; empty means auto-detect. maps, when non-empty, is this
// run's map list (-maps); otherwise the saved selection (Settings > Maps)
// applies. It exits non-zero when the install is missing or any extractor
// reports an error that leaves an asset absent. Ctrl-C (or SIGTERM) cancels the
// read before anything is promoted: it then changes nothing and exits 1; a
// second Ctrl-C ends the process at once (cliCancelContext).
func runExtract(cs2Dir string, maps []string) {
	if err := data.EnsureDirs(); err != nil {
		log.Fatal(err)
	}
	ctx, stop := cliCancelContext()
	defer stop()
	cs2Dir = cs2DirHeadless(cs2Dir)
	if cs2Dir == "" {
		fmt.Fprintln(os.Stderr, "extract: Counter-Strike 2 not found (pass -cs2 <dir>)")
		os.Exit(1)
	}
	// The run's database payload (map packs, zones, weapon stats, prices) is applied to the
	// store after promote, in one transaction. Opening the store here carries the same caveat
	// as `spectra -import`: a second process on a live db marks that instance's queued jobs
	// failed (restart repair).
	st, err := store.Open(data.DBPath())
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	fmt.Printf("extract: CS2 install %s\n", cs2Dir)

	var sel mapSelection
	if len(maps) > 0 {
		sel = mapSelection{Pool: mappack.ActiveDutyPool(cs2Dir), Selected: maps}
	} else {
		on, off := savedMapDeltasHeadless()
		sel = mapSelectionFor(cs2Dir, on, off)
	}
	fmt.Printf("extract: maps %s\n", strings.Join(sel.Selected, " "))

	// The CLI draws maps in parallel too (poolSize), so it gets the app's budget:
	// the saved parallel-work size and memory settings (headlessBudget). A
	// low-memory start prints the warning and goes on (no question on the command line).
	b := headlessBudget()
	// The same steps the app runs (cs2extract.go), in the same order. Its
	// progress goes to stderr (cliProgress).
	rep := runCS2Extraction(ctx, cs2Dir, sel, cliProgress(time.Now()), b, st, nil, nil)
	if rep.Cancelled {
		fmt.Fprintln(os.Stderr, "Cancelled. Nothing was changed.")
		os.Exit(1)
	}
	for _, st := range rep.Steps {
		fmt.Printf("extract: %s %d\n", st.Name, st.Count)
		for _, e := range st.Errors {
			fmt.Fprintf(os.Stderr, "extract: %s: %s\n", st.Name, e)
		}
	}

	if rep.PromoteError != "" {
		fmt.Fprintf(os.Stderr, "extract: %s\n", rep.PromoteError)
		os.Exit(1)
	}
	if rep.DBError != "" {
		fmt.Fprintf(os.Stderr, "%s\n", rep.DBError)
		os.Exit(1)
	}
	if rep.Failed(stepNameWeapons) {
		os.Exit(1)
	}
	if ok, missing := assetsReady(st); !ok {
		fmt.Fprintf(os.Stderr, "extract: incomplete, missing: %v\n", missing)
		os.Exit(1)
	}
	fmt.Println("extract: all assets ready")
}

// runRender draws the high-res renders of the maps (-render) at the resolution detail (-detail, else the
// stored setting), the same function the CS2 data dialog's Render action runs (runMapRenders). It
// refuses an unknown map (not read yet) or an unknown resolution before anything is drawn, prints the
// low-memory warning when a render would be held by free memory, and exits non-zero when a map fails.
// Ctrl-C (or SIGTERM) cancels it: the maps finished before the cancel keep their renders, the map being
// drawn keeps the render it had, and the command exits 1 (cliCancelContext).
func runRender(cs2Dir string, maps []string, detail string) {
	if err := data.EnsureDirs(); err != nil {
		log.Fatal(err)
	}
	ctx, stop := cliCancelContext()
	defer stop()
	if len(maps) == 0 {
		fmt.Fprintln(os.Stderr, "render: no map given (-render de_dust2,de_nuke)")
		os.Exit(2)
	}
	if detail == "" {
		detail = mapTileDetailHeadless()
	}
	if !mappack.ValidTileDetail(detail) {
		fmt.Fprintf(os.Stderr, "render: unknown resolution %q (use sd, hd, fhd, qhd or uhd4k)\n", detail)
		os.Exit(2)
	}
	cs2Dir = cs2DirHeadless(cs2Dir)
	if cs2Dir == "" {
		fmt.Fprintln(os.Stderr, "render: Counter-Strike 2 not found (pass -cs2 <dir>)")
		os.Exit(1)
	}
	known := map[string]bool{}
	for _, m := range rememberedMaps(data.MapsDir(), data.RenderGeometryDir()) {
		known[m] = true
	}
	for _, m := range maps {
		if !validPackName(m) || !known[m] {
			fmt.Fprintf(os.Stderr, "render: %s has not been read yet (run -extract first)\n", m)
			os.Exit(1)
		}
	}
	b := headlessBudget()
	if b.MemoryShort(budget.KindMapDrawing) {
		fmt.Fprintln(os.Stderr, "Spectra may run out of memory. Close other programs first.")
	}
	if msg := renderRefusal(detail, maps); msg != "" {
		fmt.Fprintf(os.Stderr, "render: %s\n", msg)
		os.Exit(1)
	}
	mappack.RecoverRenderRootIfIdle(data.MapRendersDir())
	fmt.Printf("render: CS2 install %s\n", cs2Dir)
	fmt.Printf("render: maps %s at %s\n", strings.Join(maps, " "), detail)
	// The same function the app's Render action runs (RenderMaps): its GC setting and render root.
	failed := runMapRenders(ctx, cs2Dir, maps, detail, b)
	for _, f := range failed {
		if f.Cancelled {
			fmt.Fprintln(os.Stderr, "Cancelled. Maps finished before the cancel keep their renders.")
			os.Exit(1)
		}
	}
	if len(failed) > 0 {
		fmt.Fprintf(os.Stderr, "render: %s\n", renderFailureText(failed))
		os.Exit(1)
	}
	fmt.Println("render: all maps rendered")
}

// cliCancelContext is the command line's cancel signal: the first Ctrl-C or SIGTERM says so on stderr (the
// work in hand can take some seconds to stop) and cancels the returned context. The signal handling is
// released then, so the next one has the default action and ends the process at once. The caller defers the
// returned stop. -extract, -render and -import all use it.
func cliCancelContext() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-sig:
			signal.Stop(sig)
			fmt.Fprintln(os.Stderr, "\nCancelling, this can take some seconds. Press Ctrl-C again to stop at once.")
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, func() {
		signal.Stop(sig)
		cancel()
	}
}

// runExportData writes the extracted CS2 data to path (-export-data): the same function the app's Export
// action runs (exportCS2Data). It exits non-zero when there is no complete data or the write fails; the
// existing file at path survives a failure.
func runExportData(path string) {
	if err := data.EnsureDirs(); err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(data.DBPath())
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	sum, err := exportCS2Data(st, path, transferProgress{})
	if err != nil {
		fmt.Fprintf(os.Stderr, "export-data: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("export-data: %d maps, %d files, %d bytes written to %s\n", len(sum.Maps), sum.Files, sum.Bytes, path)
}

// runImportData reads the CS2 data archive at path into the data folder (-import-data): the same function the
// app's Import action runs (importCS2Data). It exits non-zero when the archive is refused; nothing live changes
// then.
func runImportData(path string) {
	if err := data.EnsureDirs(); err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(data.DBPath())
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	sum, err := importCS2Data(st, path, nil, transferProgress{})
	if err != nil {
		fmt.Fprintf(os.Stderr, "import-data: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("import-data: %d maps, %d files imported from %s\n", len(sum.Maps), sum.Files, path)
	if ok, missing := assetsReady(st); !ok {
		fmt.Printf("import-data: the data is still incomplete, missing: %v\n", missing)
	}
}
