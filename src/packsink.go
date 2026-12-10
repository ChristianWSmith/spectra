package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// backfillLegacyFiles is the one startup import of the data that used to live in JSON files. A map
// directory with a legacy meta.json is read ONCE: its pack row is written when the map has none, and
// its extracted zone set when the map has none. The file is removed only after every write it
// feeds succeeded; a file that cannot be read or saved stays, is reported on stderr, and is tried
// again at the next start. The legacy weapons.json is imported the same way (replace the weapons
// table, then remove the file). After a successful import the database is the only copy.
func backfillLegacyFiles(st *store.Store, mapsDir string) {
	entries, err := os.ReadDir(mapsDir)
	if err == nil {
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() || !mappack.IsMapName(name) {
				continue
			}
			if _, err := os.Stat(filepath.Join(mapsDir, name, "meta.json")); err != nil {
				continue
			}
			if err := importLegacyPack(st, filepath.Join(mapsDir, name)); err != nil {
				fmt.Fprintf(os.Stderr, "spectra: map pack %s: %v\n", name, err)
			}
		}
	}
	if err := importLegacyWeapons(st, data.WeaponDataPath()); err != nil {
		fmt.Fprintf(os.Stderr, "spectra: weapon data: %v\n", err)
	}
}

// importLegacyPack imports one map directory's legacy meta.json and removes it on success.
func importLegacyPack(st *store.Store, mapDir string) error {
	rec, err := mappack.ReadLegacyPack(mapDir)
	if err != nil {
		return err
	}
	name := rec.Pack.Map
	havePack, err := st.HasMapPack(name)
	if err != nil {
		return err
	}
	if !havePack {
		if err := st.UpsertMapPack(rec.Pack); err != nil {
			return err
		}
	}
	haveZones, err := st.HasExtractedZoneSet(name)
	if err != nil {
		return err
	}
	if !haveZones {
		if _, err := st.UpsertExtractedZoneSet(name, rec.Zones); err != nil {
			return err
		}
	}
	return os.Remove(filepath.Join(mapDir, "meta.json"))
}

// importLegacyWeapons imports the legacy weapons.json (replacing the weapons table) and removes it
// on success. A missing file is nothing to do.
func importLegacyWeapons(st *store.Store, path string) error {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	stats, err := data.LoadWeaponData(path)
	if err != nil {
		return err
	}
	if err := st.ReplaceWeaponFacts(weaponFacts(stats)); err != nil {
		return err
	}
	return os.Remove(path)
}
