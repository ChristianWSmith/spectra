package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ChristianWSmith/spectra/internal/atomicfile"
	"github.com/ChristianWSmith/spectra/internal/data"
	"github.com/ChristianWSmith/spectra/internal/mappack"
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
// directory (maps, render, icons, sounds).
type extractUnit int

const (
	unitMaps extractUnit = iota
	unitRender
	unitIcons
	unitSounds
)

// allUnits is every unit, in promote order.
var allUnits = []extractUnit{unitMaps, unitRender, unitIcons, unitSounds}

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
	default:
		return "sounds"
	}
}

// extractDirs is the location of every unit under one root. The live set is
// the data root; the staged set is the same layout under a staging root. The
// steps write only to the staged set.
type extractDirs struct {
	Maps, Render, Icons, Sounds string
}

// dirsUnder returns the extractDirs layout rooted at root.
func dirsUnder(root string) extractDirs {
	return extractDirs{
		Maps:   filepath.Join(root, unitMaps.name()),
		Render: filepath.Join(root, unitRender.name()),
		Icons:  filepath.Join(root, unitIcons.name()),
		Sounds: filepath.Join(root, unitSounds.name()),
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
	default:
		return d.Sounds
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

// carryOver keeps the remembered maps of the map and render units, one group
// per map at a time. A group is every live entry of one map: the map directory
// (maps unit), or every file named <map>.<anything> in the render directory
// (<map>.render, its .mats sidecar, <map>.doors, ...). A group is carried whole
// only when this run staged no entry of that map, so a map is either all from
// this run or all from the previous data, never mixed. Names must pass
// mappack.IsMapName; other live entries (such as a leftover absent.txt) are not carried.
func (r *stagingRun) carryOver(units ...extractUnit) error {
	for _, u := range units {
		if err := carryMapGroups(r.live.of(u), r.staged.of(u), mapGroupKey(u)); err != nil {
			return fmt.Errorf("carry over %s: %w", u.name(), err)
		}
		if u == unitMaps {
			// A remembered map from an earlier install carries its old radar
			// pictures (radar.png, radar_<section>.png): Spectra reads none, so
			// they are dropped from the carried copy and the map keeps its tiles.
			if err := removeRadarPictures(r.staged.of(u)); err != nil {
				return fmt.Errorf("carry over %s: %w", u.name(), err)
			}
		}
	}
	return nil
}

// removeRadarPictures deletes the radar pictures of earlier packs (radar*.png
// at the top of each map folder under mapsDir). The extractor writes none, so
// the only ones here were carried over from before the tiles. The links are
// removed from the staged copy only: the live files are unaffected.
func removeRadarPictures(mapsDir string) error {
	maps, err := os.ReadDir(mapsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, m := range maps {
		if !m.IsDir() {
			continue
		}
		pics, err := filepath.Glob(filepath.Join(mapsDir, m.Name(), "radar*.png"))
		if err != nil {
			return err
		}
		for _, p := range pics {
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}

// mapGroupKey returns the map an entry of a map unit belongs to. In the maps
// unit an entry is the map directory itself; in the render unit it is the
// part of the file name before the first dot.
func mapGroupKey(u extractUnit) func(name string) (string, bool) {
	if u == unitRender {
		return func(name string) (string, bool) {
			stem, _, dotted := strings.Cut(name, ".")
			return stem, dotted && mappack.IsMapName(stem)
		}
	}
	return func(name string) (string, bool) { return name, mappack.IsMapName(name) }
}

// carryMapGroups links into staged every whole map group of live that staged
// has no entry for. Groups are keyed by key; a staged group wins.
func carryMapGroups(live, staged string, key func(string) (string, bool)) error {
	entries, err := os.ReadDir(live)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	stagedKeys := map[string]bool{}
	if staged, err := os.ReadDir(staged); err == nil {
		for _, e := range staged {
			if k, ok := key(e.Name()); ok {
				stagedKeys[k] = true
			}
		}
	}
	for _, e := range entries {
		k, ok := key(e.Name())
		if !ok || stagedKeys[k] {
			continue
		}
		if err := linkTree(filepath.Join(live, e.Name()), filepath.Join(staged, e.Name())); err != nil {
			return fmt.Errorf("%s: %w", e.Name(), err)
		}
	}
	return nil
}

// linkTree hard-links the file or directory tree at src to dst. A file that
// cannot be hard-linked (some filesystems, exFAT, refuse) is copied instead.
func linkTree(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		if err := os.Link(src, dst); err == nil {
			return nil
		}
		return copyFile(src, dst)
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

// copyFile copies a regular file (the fallback when a hard link is refused).
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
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
				_ = atomicfile.Rename(s.prev, s.to)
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
			if err := atomicfile.Rename(s.to, s.prev); err != nil {
				rollback()
				return fmt.Errorf("promote %s: move previous aside: %w", u.name(), err)
			}
			s.movedOld = true
		}
		done = append(done, s)
		if err := atomicfile.Rename(r.staged.of(u), s.to); err != nil {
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
			_ = atomicfile.Rename(prev, live.of(u))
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
