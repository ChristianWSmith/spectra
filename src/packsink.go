package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// mapPackSink returns the extraction-side pack delivery: a map's pack record written into the
// store, the map_packs row replaced in place and the map's extracted zone set replaced with the
// record's zones (store.UpsertExtractedZoneSet). Each write is its own transaction; a failure of
// either is returned, and the caller reports it for that map.
func mapPackSink(st *store.Store) func(rec mappack.PackRecord) error {
	return func(rec mappack.PackRecord) error {
		if err := st.UpsertMapPack(rec.Pack); err != nil {
			return err
		}
		_, err := st.UpsertExtractedZoneSet(rec.Pack.Map, rec.Zones)
		return err
	}
}

// weaponStatsSink returns the extraction-side weapon data delivery: the stats replace the weapons
// table in one transaction (store.ReplaceWeaponFacts), so the table holds exactly this run's data.
func weaponStatsSink(st *store.Store) func(map[string]data.WeaponStats) error {
	return func(stats map[string]data.WeaponStats) error {
		facts := make([]store.WeaponFact, 0, len(stats))
		for key, s := range stats {
			facts = append(facts, store.WeaponFact{Key: key, MaxRunSpeed: float64(s.MaxRunSpeed), MoveInaccuracy: float64(s.MoveInaccuracy)})
		}
		return st.ReplaceWeaponFacts(facts)
	}
}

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
	if err := weaponStatsSink(st)(stats); err != nil {
		return err
	}
	return os.Remove(path)
}
