package main

import (
	"fmt"
	"log"
	"os"
	"strings"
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
// reports an error that leaves an asset absent.
func runExtract(cs2Dir string, maps []string) {
	if err := data.EnsureDirs(); err != nil {
		log.Fatal(err)
	}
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

	// The CLI draws maps in parallel too (poolSize), so it gets the app's rules:
	// a budget of the machine's size with the default headroom. A low-memory
	// start prints the warning and goes on (no question on the command line).
	b := budget.New(0)
	// The same steps the app runs (cs2extract.go), in the same order. Its
	// progress goes to stderr (cliProgress).
	rep := runCS2Extraction(cs2Dir, sel, cliProgress(time.Now()), b, st, nil, nil)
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
func runRender(cs2Dir string, maps []string, detail string) {
	if err := data.EnsureDirs(); err != nil {
		log.Fatal(err)
	}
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
	b := budget.New(0)
	if b.MemoryShort(mappack.HeavyKindMapDrawing) {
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
	failed := runMapRenders(cs2Dir, maps, detail, b)
	if len(failed) > 0 {
		fmt.Fprintf(os.Stderr, "render: %s\n", renderFailureText(failed))
		os.Exit(1)
	}
	fmt.Println("render: all maps rendered")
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
	sum, err := exportCS2Data(st, path)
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
	sum, err := importCS2Data(st, path, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "import-data: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("import-data: %d maps, %d files imported from %s\n", len(sum.Maps), sum.Files, path)
	if ok, missing := assetsReady(st); !ok {
		fmt.Printf("import-data: the data is still incomplete, missing: %v\n", missing)
	}
}
