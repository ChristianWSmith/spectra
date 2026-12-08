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

// MapGroup is one map group the "competitive" template of gamemodes.txt
// names: its key, its grouptype ("active", "reserves", "hostage", ...) and its
// maps (sanity-checked names only).
type MapGroup struct {
	Name      string   `json:"name"`
	GroupType string   `json:"groupType"`
	Maps      []string `json:"maps"`
}

// parseCompetitiveGroups returns the map groups named by the "competitive"
// template of a gamemodes.txt body, sorted by group key. The template is the
// Competitive queue's map list; it references each group by its mapgroups
// key. Groups outside the template (stale or variant groups) are never
// returned. The maps of each group are sorted and pass mapNamePattern.
func parseCompetitiveGroups(data []byte) ([]MapGroup, error) {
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
	var out []MapGroup
	for groupName := range queue {
		g, ok := groups[groupName].(map[string]kvValue)
		if !ok {
			continue
		}
		gt, _ := g["grouptype"].(string)
		mg := MapGroup{Name: groupName, GroupType: gt}
		maps, _ := g["maps"].(map[string]kvValue)
		for m := range maps {
			if mapNamePattern.MatchString(m) {
				mg.Maps = append(mg.Maps, m)
			}
		}
		sort.Strings(mg.Maps)
		out = append(out, mg)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// activeDutyPool is the active-duty pool of parsed groups: the maps of every
// group whose grouptype is "active", sorted and de-duplicated.
func activeDutyPool(groups []MapGroup) []string {
	var lists [][]string
	for _, g := range groups {
		if g.GroupType == "active" {
			lists = append(lists, g.Maps)
		}
	}
	return unionSorted(lists...)
}

// parseActiveDutyPool returns the active-duty pool named by a gamemodes.txt
// body, sorted. The rule: a map group counts when it is named in the
// "competitive" template AND its grouptype is "active" (see
// parseCompetitiveGroups).
func parseActiveDutyPool(data []byte) ([]string, error) {
	groups, err := parseCompetitiveGroups(data)
	if err != nil {
		return nil, err
	}
	return activeDutyPool(groups), nil
}

// groupsFromVPK reads gamemodes.txt from an open pak01 and returns the
// competitive map groups. A missing or unparsable file is an error the caller
// reports; the probe then offers only the maps it already has.
func groupsFromVPK(v *vpk) ([]MapGroup, error) {
	if v == nil {
		return nil, fmt.Errorf("no game files open")
	}
	for _, name := range []string{gamemodesPath, " /" + gamemodesPath} {
		raw, found, err := v.read(name)
		if err != nil || !found {
			continue
		}
		return parseCompetitiveGroups(raw)
	}
	return nil, fmt.Errorf("gamemodes.txt is not in the game files")
}

// poolFromVPK reads gamemodes.txt from an open pak01 and returns the pool.
// A missing or unparsable file is an empty pool, never an error.
func poolFromVPK(v *vpk) []string {
	groups, err := groupsFromVPK(v)
	if err != nil {
		return nil
	}
	return activeDutyPool(groups)
}

// ActiveDutyPool returns the active-duty pool of the CS2 install at cs2Dir
// (sorted), or nil when there is no install or its gamemodes.txt cannot be
// read.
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

// runMapSet is the map set of one extraction run: the selection the caller
// resolved (mapSet), or DefaultMapSet when none was given (the pool read from
// the open pak01 plus the remembered maps).
func runMapSet(v *vpk, mapSet, remembered []string) map[string]bool {
	if mapSet != nil {
		return setOf(mapSet)
	}
	return setOf(DefaultMapSet(poolFromVPK(v), remembered))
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

// IsMapName reports whether name passes the sanity limit on map names read
// from an install (^(de|cs)_[a-z0-9_]+$). It does not check the install.
func IsMapName(name string) bool { return mapNamePattern.MatchString(name) }

// MapAllowed reports whether a map may be read from this install: a
// sanity-checked name with its own VPK in the install. It is the one guard the
// render, worldcol and dev-tool paths use.
func MapAllowed(cs2Dir, name string) bool {
	return IsMapName(name) && mapVPKPresent(cs2Dir, name)
}
