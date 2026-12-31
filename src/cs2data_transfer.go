package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/cs2data"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/diskspace"
	"github.com/ChristianWSmith/spectra/internal/mappack"
	"github.com/ChristianWSmith/spectra/internal/store"
)

// The CS2 data archive (internal/cs2data) is written and read by these two functions only. The app's
// service methods and the CLI (-export-data, -import-data) both call them, so the rules live here once:
// what an export carries, and the order an import checks, stages, swaps and applies.

// exportSummary is what an export wrote.
type exportSummary struct {
	Maps  []string
	Files int
	Bytes int64
}

// importSummary is what an import applied. RulesChanged and GeometryChanged mean what they mean for a read
// (extractReport): the frontend's one background recompute and the geometry republish follow from them.
type importSummary struct {
	Maps            []string
	Files           int
	RulesChanged    bool
	GeometryChanged bool
	// Changed: the commit ran, so files and rows may have changed even when the import returns an error.
	Changed bool
}

// exportReady reports whether the live data is complete enough to export (every family is judged by
// checkAssets). importFamiliesComplete judges the staged icons and sounds of an archive the same way.
// They are variables only so a unit test can build a data set without the full icon and sound tables;
// the real extraction proof runs the defaults.
var (
	exportReady = func(st *store.Store) bool { return checkAssets(st).complete() }

	importFamiliesComplete = func(staged extractDirs) error {
		if len(mappack.MissingIcons(staged.Icons)) > 0 {
			return errors.New("the archive's icons are incomplete")
		}
		if len(mappack.MissingSounds(staged.Sounds)) > 0 {
			return errors.New("the archive's sounds are incomplete")
		}
		return nil
	}
)

// errExportNoData is the refusal when there is nothing complete to export.
var errExportNoData = errors.New("no complete extracted data to export")

// transferProgress is the byte progress of one CS2 data import or export. Start gets the archive's data bytes
// once they are known, before the first phase: every phase walks all of them, so each phase's total is that
// number. The phases report done of total (cumulative, ending at total). Apply is the install (promote and the
// database), reported in the bytes of the same files. A nil field is silent (the CLI, the tests).
type transferProgress struct {
	Start  func(total int64)
	Verify cs2data.Progress // import: every file's hash checked
	Unpack cs2data.Progress // import: every file written to the staging root
	Apply  cs2data.Progress // import: promote, then the database rows
	Hash   cs2data.Progress // export: the digests the manifest needs
	Write  cs2data.Progress // export: the zip entries
}

func (p transferProgress) start(total int64) {
	if p.Start != nil {
		p.Start(total)
	}
}

// exportCS2Data writes the extracted data to dest: every complete map (its pack, its render geometry and its
// complete high-res renders), the icons and sounds, and database.json with the rows a read writes (map packs
// with the game's extracted zones, weapons, prices and sides). The user's own edits, own zone sets and anything
// that is not extracted data are never written. dest is replaced only when the whole archive is written.
func exportCS2Data(st *store.Store, dest string, prog transferProgress) (exportSummary, error) {
	if st == nil {
		return exportSummary{}, errExportNoData
	}
	if !exportReady(st) {
		return exportSummary{}, errExportNoData
	}
	maps := completeMaps(st)
	if len(maps) == 0 {
		return exportSummary{}, errExportNoData
	}
	var items []cs2data.Item
	for _, m := range maps {
		var err error
		items, err = appendItems(items, filepath.Join(data.MapsDir(), m), "maps/"+m)
		if err != nil {
			return exportSummary{}, err
		}
		// A high-res render is carried only when it is complete (every section has its index, see
		// mappack.RenderUpp); a half-drawn render is never exported.
		if _, ok := mappack.RenderUpp(data.MapRendersDir(), m); ok {
			if items, err = appendItems(items, filepath.Join(data.MapRendersDir(), m), "map-renders/"+m); err != nil {
				return exportSummary{}, err
			}
		}
		// Every read writes <map>.render and <map>.floors; <map>.render.mats and <map>.doors are written
		// when the map has them, so each is carried when it is there.
		for _, ext := range []string{".render", ".render.mats", ".doors", ".floors"} {
			local := filepath.Join(data.RenderGeometryDir(), m+ext)
			fi, err := os.Stat(local)
			switch {
			case err == nil && fi.Mode().IsRegular():
				items = append(items, cs2data.Item{Name: "render/" + m + ext, Local: local})
			case err == nil:
				return exportSummary{}, fmt.Errorf("%s is not a regular file", local)
			case ext == ".floors" || ext == ".render":
				return exportSummary{}, fmt.Errorf("the data of %s is incomplete: %s is missing", m, m+ext)
			}
		}
	}
	var err error
	if items, err = appendItems(items, data.IconsDir(), "icons"); err != nil {
		return exportSummary{}, err
	}
	if items, err = appendItems(items, data.SoundsDir(), "sounds"); err != nil {
		return exportSummary{}, err
	}

	var need uint64
	for _, it := range items {
		if fi, err := os.Stat(it.Local); err == nil {
			need += uint64(fi.Size())
		}
	}
	if !diskspace.Enough(filepath.Dir(dest), need) {
		return exportSummary{}, errors.New("there is not enough free disk space for the export")
	}
	prog.start(int64(need))
	db, err := databaseRows(st, maps)
	if err != nil {
		return exportSummary{}, err
	}
	raw, err := cs2data.EncodeDatabase(db)
	if err != nil {
		return exportSummary{}, err
	}
	contents := cs2data.Contents{
		Maps: maps, Items: items, Database: raw, AppVersion: version, Now: time.Now().UTC(),
		Hashed: prog.Hash, Written: prog.Write,
	}
	if err := cs2data.Write(dest, contents); err != nil {
		return exportSummary{}, err
	}
	sum := exportSummary{Maps: maps, Files: len(items)}
	if fi, err := os.Stat(dest); err == nil {
		sum.Bytes = fi.Size()
	}
	return sum, nil
}

// databaseRows reads the rows a read writes for the maps, the weapon data and the prices.
func databaseRows(st *store.Store, maps []string) (cs2data.Database, error) {
	var db cs2data.Database
	for _, m := range maps {
		p, ok, err := st.MapPack(m)
		if err != nil {
			return db, err
		}
		if !ok {
			return db, fmt.Errorf("export: the map pack for %s is not in the database", m)
		}
		zones, _, err := st.ExtractedZones(m)
		if err != nil {
			return db, err
		}
		db.Packs = append(db.Packs, cs2data.PackRow{Pack: p, Zones: zones})
	}
	facts, err := st.WeaponFacts()
	if err != nil {
		return db, err
	}
	for _, f := range facts {
		db.Weapons = append(db.Weapons, cs2data.WeaponRow{Key: f.Key, MaxRunSpeed: f.MaxRunSpeed, MoveInaccuracy: f.MoveInaccuracy})
	}
	if db.Prices, err = st.EquipmentPrices(); err != nil {
		return db, err
	}
	if db.Sides, err = st.EquipmentSides(); err != nil {
		return db, err
	}
	if db.GameSettings, err = st.GameSettings(); err != nil {
		return db, err
	}
	return db, nil
}

// appendItems adds the files under local to items as archive entries named prefix/<relative path>, sorted
// by name. A staged leftover (.tmp, .new, .old) is skipped. Any other file must be an allowed entry, and an
// error names it: an export never drops a data file silently. A missing local directory is no files.
func appendItems(items []cs2data.Item, local, prefix string) ([]cs2data.Item, error) {
	var found []cs2data.Item
	err := filepath.WalkDir(local, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && p == local {
				return nil
			}
			return err
		}
		if d.IsDir() || leftover(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(local, p)
		if err != nil {
			return err
		}
		name := prefix + "/" + filepath.ToSlash(rel)
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", p)
		}
		if _, ok := cs2data.ValidEntry(name); !ok {
			return fmt.Errorf("%s is not a file the archive carries", p)
		}
		found = append(found, cs2data.Item{Name: name, Local: p})
		return nil
	})
	if err != nil {
		return items, err
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	return append(items, found...), nil
}

// leftover reports a file a run or a swap left behind, which is never data.
func leftover(name string) bool {
	return strings.HasSuffix(name, ".tmp") || strings.HasSuffix(name, ".new") || strings.HasSuffix(name, ".old")
}

// importCS2Data reads an archive into the live data. Order: the whole archive is checked (versions, names,
// digests), its database rows are checked, then it is unpacked into a staging run and its icons and sounds are
// checked complete. Only then does the shared commit run (commitStagedRun): promote (the maps and render geometry
// of the archive replace the live ones, the maps it does not list stay as they were), the archive's high-res
// renders swap in map by map, and the database rows apply. A failure before the commit changes nothing. swap is
// the compute lock (nil in the CLI and tests).
func importCS2Data(st *store.Store, src string, swap sync.Locker, prog transferProgress) (importSummary, error) {
	if st == nil {
		// Refused before anything is staged: the rows could not be applied after promote.
		return importSummary{}, errors.New("no database to import the data into")
	}
	a, err := cs2data.Open(src)
	if err != nil {
		return importSummary{}, err
	}
	defer func() { _ = a.Close() }()
	prog.start(a.Size())
	if err := a.Check(prog.Verify); err != nil {
		return importSummary{}, err
	}
	raw, err := a.Database()
	if err != nil {
		return importSummary{}, err
	}
	db, err := cs2data.DecodeDatabase(raw, a.Manifest.Maps)
	if err != nil {
		return importSummary{}, err
	}
	run, err := beginStagingRun()
	if err != nil {
		return importSummary{}, err
	}
	defer run.end()
	need := uint64(a.Size())
	if !diskspace.Enough(run.root, need) {
		return importSummary{}, errors.New("there is not enough free disk space for the archive's data")
	}
	if err := a.Unpack(run.root, prog.Unpack); err != nil {
		return importSummary{}, err
	}
	if err := importFamiliesComplete(run.staged); err != nil {
		return importSummary{}, err
	}
	if err := checkArchiveMaps(run.staged, db, a.Manifest.Maps); err != nil {
		return importSummary{}, err
	}
	batch := &extractBatch{assetVersion: mappack.ExtractorVersion}
	for _, p := range db.Packs {
		batch.packs = append(batch.packs, mappack.PackRecord{Pack: p.Pack, Zones: p.Zones})
	}
	wd := mappack.WeaponData{Stats: map[string]data.WeaponStats{}, Prices: db.Prices, Sides: db.Sides, GameSettings: db.GameSettings}
	for _, w := range db.Weapons {
		wd.Stats[w.Key] = data.WeaponStats{MaxRunSpeed: float32(w.MaxRunSpeed), MoveInaccuracy: float32(w.MoveInaccuracy)}
	}
	batch.weapons = &wd

	// The install's stages (promoteStages) map to the archive's bytes: the promote walks every file.
	announce := func(done, total int) {
		if prog.Apply != nil && total > 0 {
			prog.Apply(int64(need)*int64(done)/int64(total), int64(need))
		}
	}
	out := commitStagedRun(run, batch, a.Manifest.Maps, nil, st, swap, announce, func() error {
		return swapArchiveRenders(run.root, a.Manifest.Maps)
	})
	// The commit ran: the promote may have moved files even when the database step then failed.
	sum := importSummary{
		Maps: a.Manifest.Maps, Files: len(a.Manifest.Files),
		RulesChanged: out.RulesChanged, GeometryChanged: out.GeometryChanged, Changed: true,
	}
	if out.PromoteError != "" {
		return sum, errors.New(out.PromoteError)
	}
	if out.DBError != "" {
		return sum, errors.New(out.DBError)
	}
	return sum, nil
}

// checkArchiveMaps refuses an archive whose map is not complete, before anything is promoted. A complete map
// is judged as library.MapComplete judges a live one: its pack row, its render geometry and its floor map
// (every read writes both), and its radar tiles by the pack row's sections (mappack.TilesComplete, which
// accepts a tiles.unavailable marker).
func checkArchiveMaps(staged extractDirs, db cs2data.Database, maps []string) error {
	rows := map[string]cs2data.PackRow{}
	for _, p := range db.Packs {
		rows[p.Pack.Map] = p
	}
	for _, m := range maps {
		row, ok := rows[m]
		if !ok {
			return fmt.Errorf("the archive has no pack row for %s", m)
		}
		for _, ext := range []string{".render", ".floors"} {
			if _, err := os.Stat(filepath.Join(staged.Render, m+ext)); err != nil {
				return fmt.Errorf("the archive has no %s for %s", ext[1:], m)
			}
		}
		if !mappack.TilesComplete(filepath.Join(staged.Maps, m), mappack.TileSections(row.Pack.Layers)) {
			return fmt.Errorf("the archive's radar tiles for %s are incomplete", m)
		}
	}
	return nil
}

// swapArchiveRenders swaps in each archive map's high-res render (staged under root/map-renders/<map>) with
// the render swap a redraw uses. A map the archive has no render for keeps its own.
func swapArchiveRenders(root string, maps []string) error {
	for _, m := range maps {
		staged := filepath.Join(root, "map-renders", m)
		if _, err := os.Stat(staged); err != nil {
			continue
		}
		if err := mappack.SwapRender(staged, filepath.Join(data.MapRendersDir(), m)); err != nil {
			return fmt.Errorf("the render of %s: %w", m, err)
		}
	}
	return nil
}
