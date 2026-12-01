package main

import (
	"fmt"
	"log"
	"os"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
)

// runExtract runs every CS2 asset extractor headlessly: radar map packs (keep
// list), equipment icons, sounds, and the world-collision caches for the keep
// list. cs2Dir is the folder holding pak01_dir.vpk; empty means auto-detect.
// It exits non-zero when the install is missing or any extractor reports an
// error that leaves an asset absent.
func runExtract(cs2Dir string) {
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
	fmt.Printf("extract: CS2 install %s\n", cs2Dir)

	// The same steps the app runs (cs2extract.go), in the same order. The
	// CLI has no progress sink and no budget.
	rep := runCS2Extraction(cs2Dir, nil, nil)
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
	if rep.Failed(stepNameWeapons) {
		os.Exit(1)
	}
	if ok, missing := assetsReady(); !ok {
		fmt.Fprintf(os.Stderr, "extract: incomplete, missing: %v\n", missing)
		os.Exit(1)
	}
	fmt.Println("extract: all assets ready")
}
