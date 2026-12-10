package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// zoneSetSink returns the extraction-side zone delivery: a map's extracted zones written into the
// store's extracted zone set for that map (store.UpsertExtractedZoneSet), in one transaction.
func zoneSetSink(st *store.Store) func(mapName string, zones []models.Zone) error {
	return func(mapName string, zones []models.Zone) error {
		_, err := st.UpsertExtractedZoneSet(mapName, zones)
		return err
	}
}

// backfillExtractedZoneSets imports the extracted zones of every map pack on disk that has no
// extracted zone set in the store yet. It runs once at startup: an install whose packs predate the
// zone tables gets its extracted sets without re-extraction. A map that already has its set costs
// one indexed lookup and no file read, so later starts are cheap. A map whose pack cannot be read
// is reported on stderr and skipped; it never stops the app.
func backfillExtractedZoneSets(st *store.Store, mapsDir string) {
	entries, err := os.ReadDir(mapsDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || !mappack.IsMapName(name) {
			continue
		}
		has, err := st.HasExtractedZoneSet(name)
		if err != nil || has {
			if err != nil {
				fmt.Fprintf(os.Stderr, "spectra: zone sets: %s: %v\n", name, err)
			}
			continue
		}
		places, err := mappack.ReadPackPlaces(filepath.Join(mapsDir, name))
		if err != nil {
			if !os.IsNotExist(err) {
				fmt.Fprintf(os.Stderr, "spectra: zone sets: %s: %v\n", name, err)
			}
			continue
		}
		zones, _ := mappack.ZonesFromPlaces(places)
		if _, err := st.UpsertExtractedZoneSet(name, zones); err != nil {
			fmt.Fprintf(os.Stderr, "spectra: zone sets: %s: %v\n", name, err)
		}
	}
}
