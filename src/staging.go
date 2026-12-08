package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/data"
)

// Extraction is atomic from the user's side. Every run writes into a staging
// root (<data root>/staging-<run id>) that has the same layout as the data
// root, and the live data is touched only by promote, which runs once after
// every step of the run succeeded. A failed run discards the staging root and
// leaves the previous good data in place.

// stagingPrefix names a staging root: <data root>/staging-<run id>.
const stagingPrefix = "staging-"

// prevDirName is the directory inside a staging root that holds the previous
// live copy of each unit while promote swaps it out (it is discarded with the
// staging root, or restored by cleanStaleExtraction after a crash).
const prevDirName = "prev"

// extractUnit is one output location a run replaces as a whole: a family
// directory (maps, render, icons, sounds) or the weapons.json file.
type extractUnit int

const (
	unitMaps extractUnit = iota
	unitRender
	unitIcons
	unitSounds
	unitWeapons
)

// allUnits is every unit, in promote order.
var allUnits = []extractUnit{unitMaps, unitRender, unitIcons, unitSounds, unitWeapons}

// name is the unit's entry name under a data root (the same layout
// data.MapsDir and friends use).
func (u extractUnit) name() string {
	switch u {
	case unitMaps:
		return "maps"
	case unitRender:
		return "render"
	case unitIcons:
		return "icons"
	case unitSounds:
		return "sounds"
	default:
		return data.WeaponDataFile
	}
}

// isDir reports whether the unit is a family directory (not a file).
func (u extractUnit) isDir() bool { return u != unitWeapons }

// extractDirs is the location of every unit under one root. The live set is
// the data root; the staged set is the same layout under a staging root. The
// steps write only to the staged set.
type extractDirs struct {
	Maps, Render, Icons, Sounds, Weapons string
}

// dirsUnder returns the extractDirs layout rooted at root.
func dirsUnder(root string) extractDirs {
	return extractDirs{
		Maps:    filepath.Join(root, unitMaps.name()),
		Render:  filepath.Join(root, unitRender.name()),
		Icons:   filepath.Join(root, unitIcons.name()),
		Sounds:  filepath.Join(root, unitSounds.name()),
		Weapons: filepath.Join(root, unitWeapons.name()),
	}
}

// of returns the path of unit u in d.
func (d extractDirs) of(u extractUnit) string {
	switch u {
	case unitMaps:
		return d.Maps
	case unitRender:
		return d.Render
	case unitIcons:
		return d.Icons
	case unitSounds:
		return d.Sounds
	default:
		return d.Weapons
	}
}

// extractRunMu serializes staged runs: a second run cannot clean up or promote
// over a first run's staging root. It is held from beginStagingRun to end.
var extractRunMu sync.Mutex

// stagingRun is one extraction run: the staging root, where the steps write
// (staged), and the live data root promote writes into (live).
type stagingRun struct {
	root   string
	staged extractDirs
	live   extractDirs
}

// beginStagingRun starts a run. It first cleans up what earlier killed runs
// left behind (cleanStaleExtraction), then creates a fresh staging root with
// the family directories in place. Callers must call end.
func beginStagingRun() (*stagingRun, error) {
	extractRunMu.Lock()
	base := data.RootDir()
	if err := os.MkdirAll(base, 0o755); err != nil {
		extractRunMu.Unlock()
		return nil, fmt.Errorf("extract: data root: %w", err)
	}
	cleanStaleExtraction(base)
	root := filepath.Join(base, fmt.Sprintf("%s%d-%d", stagingPrefix, os.Getpid(), time.Now().UnixNano()))
	run := &stagingRun{root: root, staged: dirsUnder(root), live: dirsUnder(base)}
	for _, u := range allUnits {
		if !u.isDir() {
			continue
		}
		if err := os.MkdirAll(run.staged.of(u), 0o755); err != nil {
			run.end()
			return nil, fmt.Errorf("extract: staging %s: %w", u.name(), err)
		}
	}
	return run, nil
}

// end discards the staging root (whatever promote left in it) and releases the
// run lock. It is safe to call after a successful promote: the promoted data is
// already live, and only the staging root and its prev/ copies are removed.
func (r *stagingRun) end() {
	_ = os.RemoveAll(r.root)
	extractRunMu.Unlock()
}

// carryOver keeps the remembered data of the map units that this run did not
// write: every live entry of a unit's directory that the staged directory
// lacks is hard-linked into the staging root, so the whole-unit swap in promote
// keeps it. A staged entry always wins. Hard links cost no space and no copy,
// and the live files stay in place until promote renames the unit, so a
// cancelled or failed run (which never promotes) leaves the live data untouched.
func (r *stagingRun) carryOver(units ...extractUnit) error {
	for _, u := range units {
		if !u.isDir() {
			continue
		}
		if err := mergeMissing(r.live.of(u), r.staged.of(u)); err != nil {
			return fmt.Errorf("carry over %s: %w", u.name(), err)
		}
	}
	return nil
}

// mergeMissing hard-links into staged every entry of live that staged lacks.
// Where both have a directory, it recurses, so a re-extracted map keeps the
// old files it did not rewrite. A file present in staged always wins.
func mergeMissing(live, staged string) error {
	entries, err := os.ReadDir(live)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		src, dst := filepath.Join(live, e.Name()), filepath.Join(staged, e.Name())
		fi, err := os.Lstat(dst)
		switch {
		case err != nil:
			if err := linkTree(src, dst); err != nil {
				return fmt.Errorf("%s: %w", e.Name(), err)
			}
		case fi.IsDir() && e.IsDir():
			if err := mergeMissing(src, dst); err != nil {
				return err
			}
		}
	}
	return nil
}

// linkTree hard-links the file or directory tree at src to dst.
func linkTree(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return os.Link(src, dst)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := linkTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// swap is one unit's promote step, kept so a failed promote can roll back.
type swap struct {
	to, prev string
	movedOld bool // the previous live copy was moved to prev
	placed   bool // the staged copy was renamed into to
}

// promote moves each unit from the staging root into the live root, in the
// order given. A unit is replaced whole: the previous live copy (a directory or
// the file) is renamed into the staging root's prev/, then the staged copy is
// renamed into its place. Rename within one file system is atomic per entry,
// so the live entry is never a partial copy. If any unit fails, every unit
// already swapped is rolled back, so the live root keeps its previous data.
func (r *stagingRun) promote(units ...extractUnit) error {
	var done []swap
	rollback := func() {
		for i := len(done) - 1; i >= 0; i-- {
			s := done[i]
			if s.placed {
				_ = os.RemoveAll(s.to)
			}
			if s.movedOld {
				_ = os.Rename(s.prev, s.to)
			}
		}
	}
	for _, u := range units {
		s := swap{to: r.live.of(u), prev: filepath.Join(r.root, prevDirName, u.name())}
		if _, err := os.Lstat(s.to); err == nil {
			if err := os.MkdirAll(filepath.Dir(s.prev), 0o755); err != nil {
				rollback()
				return fmt.Errorf("promote %s: %w", u.name(), err)
			}
			if err := os.Rename(s.to, s.prev); err != nil {
				rollback()
				return fmt.Errorf("promote %s: move previous aside: %w", u.name(), err)
			}
			s.movedOld = true
		}
		done = append(done, s)
		if err := os.Rename(r.staged.of(u), s.to); err != nil {
			rollback()
			return fmt.Errorf("promote %s: %w", u.name(), err)
		}
		done[len(done)-1].placed = true
	}
	return nil
}

// cleanStaleExtraction runs at the start of every run. It removes leftover
// *.tmp files from the live locations (an interrupted atomic write), and every
// staging root a killed run left behind. A killed run may have moved some live
// units aside during promote: when a staging root holds prev/ copies, the
// previous data is restored for those units, so a crash never leaves a mix of
// old and new units.
func cleanStaleExtraction(base string) {
	live := dirsUnder(base)
	entries, _ := os.ReadDir(base)
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), stagingPrefix) {
			continue
		}
		root := filepath.Join(base, e.Name())
		for _, u := range allUnits {
			prev := filepath.Join(root, prevDirName, u.name())
			if _, err := os.Lstat(prev); err != nil {
				continue
			}
			_ = os.RemoveAll(live.of(u))
			_ = os.Rename(prev, live.of(u))
		}
		_ = os.RemoveAll(root)
	}
	removeTmpFiles(base)
	removeTmpFiles(live.Maps)
	removeTmpFiles(live.Render)
	removeTmpFiles(live.Icons)
	removeTmpFiles(live.Sounds)
	// Map packs keep their files one level down (maps/<map>/).
	if packs, err := os.ReadDir(live.Maps); err == nil {
		for _, p := range packs {
			if p.IsDir() {
				removeTmpFiles(filepath.Join(live.Maps, p.Name()))
			}
		}
	}
}

// removeTmpFiles deletes the *.tmp files directly inside dir. It never recurses.
func removeTmpFiles(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".tmp") {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
