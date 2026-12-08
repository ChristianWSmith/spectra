package mappack

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
)

// gamemodesPath is the KeyValues file in pak01 that defines the game modes,
// the competitive queue's map template and every map group.
const gamemodesPath = "gamemodes.txt"

// mapNamePattern is the sanity limit on names read from the install: anything
// else in the file is ignored, so a malformed or hostile entry never becomes a
// map name.
var mapNamePattern = regexp.MustCompile(`^(de|cs)_[a-z0-9_]+$`)

// builtinMaps is the ten maps that are always supported. Anything else comes
// from the active-duty pool or from maps already extracted on disk.
var builtinMaps = []string{
	"de_ancient", "de_anubis", "de_cache", "de_dust2", "de_inferno",
	"de_mirage", "de_nuke", "de_overpass", "de_train", "de_vertigo",
}

// parseActiveDutyPool returns the active-duty pool named by a gamemodes.txt
// body, sorted. The rule: a map group counts when it is named in the
// "competitive" template of the templates block (the Competitive queue's map
// list, which references each group by its mapgroups key) AND its grouptype is
// "active". The maps of every counting group are the pool. Groups that are not
// in the template (the stale mg_active group, the Mapping-veto and
// Shortnuke/Ancient-night variants) never count.
func parseActiveDutyPool(data []byte) ([]string, error) {
	root, err := parseKV(data)
	if err != nil {
		return nil, fmt.Errorf("gamemodes: %w", err)
	}
	gm, ok := root["GameModes.txt"].(map[string]kvValue)
	if !ok {
		return nil, fmt.Errorf("gamemodes: no GameModes.txt block")
	}
	tmpl, _ := gm["templates#include"].(map[string]kvValue)
	queue, _ := tmpl["competitive"].(map[string]kvValue)
	groups, _ := gm["mapgroups"].(map[string]kvValue)
	if queue == nil || groups == nil {
		return nil, fmt.Errorf("gamemodes: no competitive template or mapgroups block")
	}
	seen := map[string]bool{}
	var pool []string
	for groupName := range queue {
		g, ok := groups[groupName].(map[string]kvValue)
		if !ok {
			continue
		}
		if gt, _ := g["grouptype"].(string); gt != "active" {
			continue
		}
		maps, _ := g["maps"].(map[string]kvValue)
		for m := range maps {
			if mapNamePattern.MatchString(m) && !seen[m] {
				seen[m] = true
				pool = append(pool, m)
			}
		}
	}
	sort.Strings(pool)
	return pool, nil
}

// poolFromVPK reads gamemodes.txt from an open pak01 and returns the pool.
// A missing or unparsable file is an empty pool, never an error: the caller
// then supports exactly the built-in ten.
func poolFromVPK(v *vpk) []string {
	if v == nil {
		return nil
	}
	for _, name := range []string{gamemodesPath, " /" + gamemodesPath} {
		raw, found, err := v.read(name)
		if err != nil || !found {
			continue
		}
		pool, err := parseActiveDutyPool(raw)
		if err != nil {
			return nil
		}
		return pool
	}
	return nil
}

// ActiveDutyPool returns the active-duty pool of the CS2 install at cs2Dir
// (sorted), or nil when there is no install or its gamemodes.txt cannot be
// read. It is the pool half of SupportedMaps.
func ActiveDutyPool(cs2Dir string) []string {
	pak := resolvePak(cs2Dir)
	if pak == "" {
		return nil
	}
	v, err := openVPK(pak)
	if err != nil {
		return nil
	}
	defer v.close()
	return poolFromVPK(v)
}

// SupportedMaps is THE supported set for an install: the built-in ten, the
// active-duty pool read from cs2Dir, and every map in extracted (names of
// maps already on disk). The result is sorted and de-duplicated. Callers that
// run once per job should call it once and reuse the answer.
func SupportedMaps(cs2Dir string, extracted []string) []string {
	return unionSorted(builtinMaps, ActiveDutyPool(cs2Dir), extracted)
}

// IsSupportedMap reports whether mapName is in SupportedMaps(cs2Dir, extracted).
// Prefer SupportedMaps when checking many maps in one run.
func IsSupportedMap(cs2Dir string, extracted []string, mapName string) bool {
	for _, m := range SupportedMaps(cs2Dir, extracted) {
		if m == mapName {
			return true
		}
	}
	return false
}

// unionSorted returns the sorted union of the given name lists.
func unionSorted(lists ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range lists {
		for _, m := range l {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	sort.Strings(out)
	return out
}

// runMapSet is the supported set of one extraction run: the built-in ten, the
// pool read from the open pak01 v, and the remembered maps (those the user
// already has). Nothing here drops a map.
func runMapSet(v *vpk, remembered []string) map[string]bool {
	return setOf(unionSorted(builtinMaps, poolFromVPK(v), remembered))
}

// mapVPKPresent reports whether the install has the per-map VPK that render
// geometry is read from (maps/<map>.vpk).
func mapVPKPresent(cs2Dir, mapName string) bool {
	_, err := os.Stat(filepath.Join(cs2Dir, "maps", mapName+".vpk"))
	return err == nil
}

// setOf turns a name list into a set.
func setOf(names []string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}

// sortedSet returns the names of a set, sorted.
func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// BuiltinMaps returns the built-in ten, sorted.
func BuiltinMaps() []string { return unionSorted(builtinMaps) }

// IsBuiltinMap reports whether name is one of the built-in ten.
func IsBuiltinMap(name string) bool {
	for _, m := range builtinMaps {
		if m == name {
			return true
		}
	}
	return false
}

// IsMapName reports whether name passes the sanity limit on map names read
// from an install (^(de|cs)_[a-z0-9_]+$). It does not check the install.
func IsMapName(name string) bool { return mapNamePattern.MatchString(name) }
