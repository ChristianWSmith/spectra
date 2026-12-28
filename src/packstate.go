package main

import (
	"log/slog"
	"sort"

	"github.com/ChristianWSmith/spectra/internal/library"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/models"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// mapPackStateOf is THE map-pack state rule (models.MapState): absent with no
// pack row, stale when the row was written by an OLDER pack extractor
// (mappack.ExtractorVersion), fresh when it is this build's. Both readers
// share it — the map content notices (LibraryService.mapPackState) and the
// required setup screen's staleness gate (stalePacks) — so a pack reads the
// same everywhere and there is one spelling of "was this written by this
// build's extractor". A failed read is absent — never a fresh pack this build
// did not verify.
func mapPackStateOf(st *store.Store, name string) models.MapState {
	if st == nil {
		return models.MapAbsent
	}
	p, ok, err := st.MapPack(name)
	if err != nil {
		// A failed read is not a current pack: say so, and report absent.
		slog.Warn("map pack lookup", "map", name, "error", err)
		return models.MapAbsent
	}
	if !ok {
		return models.MapAbsent
	}
	if p.ExtractorVersion == mappack.ExtractorVersion {
		return models.MapFresh
	}
	return models.MapStale
}

// stalePacks lists the maps whose extracted pack is STALE — its map_packs row
// was written by an older pack extractor (mapPackStateOf, the state the map
// content notices read) — among the packs a re-read actually REFRESHES: the
// pack's files are on disk (library.MapFilesOnDisk) and the map is not turned off (the
// saved off delta, "a map you turn off keeps its data but stops being
// refreshed"). The required setup screen's open condition reads this list
// (GetMapPackStatus → MapPackStatus.StalePacks).
//
// Scoping to the refreshable set is what keeps that screen satisfiable: it is
// un-dismissable, and a re-read re-extracts exactly the selected maps
// (mappack.SelectMaps), so a stale pack the prompt's own action cannot
// rewrite — a turned-off map's row is never rewritten — would hold the screen
// open forever. Sorted by name; a failed read is no pack, never a stale one.
//
// The import gate (assetsReady) deliberately does NOT read this: a stale pack
// still imports, and the matches it serves carry the map-content notice
// instead. Staleness holds the setup screen open and nothing else.
func stalePacks(st *store.Store, off []string) []string {
	if st == nil {
		return nil
	}
	names, err := st.MapPackNames()
	if err != nil {
		slog.Warn("map pack list", "error", err)
		return nil
	}
	turnedOff := nameSet(off)
	var out []string
	for _, name := range names {
		if turnedOff[name] || !mappack.IsMapName(name) || !library.MapFilesOnDisk(st, name) {
			continue
		}
		if mapPackStateOf(st, name) == models.MapStale {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// staleAssetFamilies lists the asset families (icons, sounds) whose files were made by an OLDER extractor
// than this build's (mappack.ExtractorVersion, the version a read records per family). A family with no
// record reads as mappack.UnrecordedAssetExtractorVersion, so it is never stale on that account. A failed
// read is not stale: it is reported in the log and the family is left out, as a failed pack read is.
// Sorted in the order of store's asset families. A stale family holds the required setup screen open
// (StalePacks) and nothing else; the import gate does not read it, as with a stale pack.
func staleAssetFamilies(st *store.Store) []string {
	if st == nil {
		return nil
	}
	var out []string
	for _, family := range store.AssetFamilies() {
		v, ok, err := st.AssetExtractorVersion(family)
		if err != nil {
			slog.Warn("asset extractor version", "family", family, "error", err)
			continue
		}
		if !ok {
			v = mappack.UnrecordedAssetExtractorVersion
		}
		if v != mappack.ExtractorVersion {
			out = append(out, family)
		}
	}
	return out
}
