package main

import (
	"fmt"
	"log"
	"os"
	"strings"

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
	if cs2Dir == "" {
		cs2Dir = mappack.FindCS2("")
	}
	if cs2Dir == "" {
		fmt.Fprintln(os.Stderr, "extract: Counter-Strike 2 not found (pass -cs2 <dir>)")
		os.Exit(1)
	}
	// The weapon job delivers its decoded prices into the store's
	// equipment_prices table (the sole price path — see equipmentPriceSink),
	// so the headless run fills the table exactly like the in-app one.
	// Opening the store here carries the same caveat as `spectra -import`:
	// a second process on a live db marks that instance's queued jobs
	// failed (restart repair). The sink is restored on return, so the
	// caller that continues into runImport (which opens its own store)
	// never holds a sink over a closed handle.
	st, err := store.Open(data.DBPath())
	if err != nil {
		log.Fatal(err)
	}
	prevSink := mappack.SetEquipmentPriceSink(equipmentPriceSink(st))
	prevPacks := mappack.SetMapPackSink(mapPackSink(st))
	prevWeapons := mappack.SetWeaponStatsSink(weaponStatsSink(st))
	defer func() {
		mappack.SetEquipmentPriceSink(prevSink)
		mappack.SetMapPackSink(prevPacks)
		mappack.SetWeaponStatsSink(prevWeapons)
		_ = st.Close()
	}()
	fmt.Printf("extract: CS2 install %s\n", cs2Dir)

	var sel mapSelection
	if len(maps) > 0 {
		sel = mapSelection{Pool: mappack.ActiveDutyPool(cs2Dir), Selected: maps}
	} else {
		on, off := savedMapDeltasHeadless()
		sel = mapSelectionFor(cs2Dir, on, off)
	}
	fmt.Printf("extract: maps %s\n", strings.Join(sel.Selected, " "))

	// The same steps the app runs (cs2extract.go), in the same order. The
	// CLI has no progress sink and no budget.
	rep := runCS2Extraction(cs2Dir, sel, nil, nil)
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
	if ok, missing := assetsReady(st); !ok {
		fmt.Fprintf(os.Stderr, "extract: incomplete, missing: %v\n", missing)
		os.Exit(1)
	}
	fmt.Println("extract: all assets ready")
}
