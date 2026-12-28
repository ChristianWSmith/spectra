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
func runExtract(cs2Dir string, maps []string, detail string) {
	if err := data.EnsureDirs(); err != nil {
		log.Fatal(err)
	}
	if cs2Dir == "" {
		cs2Dir = mappack.FindCS2("")
	}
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
	// The radar tiles are drawn at the -detail key, or else the stored setting (map_tile_detail).
	if detail == "" {
		detail = mapTileDetailHeadless()
	}
	detail = mappack.NormalizeTileDetail(detail)
	if len(sel.Selected) > 0 && mappack.TileDetailDrawn(detail) && b.MemoryShort(mappack.HeavyKindMapDrawing) {
		fmt.Fprintln(os.Stderr, "Spectra may run out of memory. Close other programs first.")
	}
	fmt.Printf("extract: map tiles drawn in %s\n", detail)
	// The same steps the app runs (cs2extract.go), in the same order. Its
	// progress goes to stderr (cliProgress).
	rep := runCS2Extraction(cs2Dir, sel, cliProgress(time.Now()), b, st, nil, nil, mappack.WithTileDetail(detail))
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
