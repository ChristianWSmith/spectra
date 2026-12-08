package mappack

import (
	"sort"
)

// MapOffer is one map the map probe offers. Name is the map key. ActiveDuty is
// true for a map in the active-duty pool (the "active" groups of the
// competitive template). Group and GroupType name the first competitive group
// that lists the map ("" when none does, e.g. a map only the user has).
// Offered is false for a map the install does not offer (no map VPK or no
// overview), which the UI shows as unavailable.
type MapOffer struct {
	Name       string `json:"name"`
	ActiveDuty bool   `json:"activeDuty"`
	Group      string `json:"group,omitempty"`
	GroupType  string `json:"groupType,omitempty"`
	Offered    bool   `json:"offered"`
}

// MapProbe is the install read behind the map list. Offered is sorted by name
// and holds every candidate the probe checked. Pool is the active-duty pool
// (sorted), nil when the pool could not be read. Err says why the pool could
// not be read ("" when it was read).
type MapProbe struct {
	Pool    []string   `json:"pool"`
	Offered []MapOffer `json:"offered"`
	Err     string     `json:"err,omitempty"`
}

// ProbeMaps reads the install at cs2Dir and returns the maps it offers: every
// defuse map (IsMapName) the competitive template names, the active-duty and
// reserve groups together, each one only when its map VPK exists and pak01 has
// its overview. Known names (maps already on disk or matched by the library)
// are not offered: a map outside those groups is kept by SelectMaps but is not
// a choice the install offers. No map name is hardcoded: a new map in the
// install is offered on the first probe after the update.
//
// When pak01 or gamemodes.txt cannot be read, the probe offers only the known
// names that have a map VPK (Pool is nil and Err says why).
func ProbeMaps(cs2Dir string, known []string) MapProbe {
	pak := resolvePak(cs2Dir)
	if pak == "" {
		return unreadableProbe(cs2Dir, known, "Counter-Strike 2 was not found at this folder")
	}
	v, err := openVPK(pak)
	if err != nil {
		return unreadableProbe(cs2Dir, known, "the game files could not be opened: "+err.Error())
	}
	defer v.close()
	groups, err := groupsFromVPK(v)
	if err != nil {
		return unreadableProbe(cs2Dir, known, err.Error())
	}
	overviews := map[string]bool{}
	for _, p := range v.names(overviewPfx, ".txt") {
		overviews[p[len(overviewPfx):len(p)-len(".txt")]] = true
	}
	pool := activeDutyPool(groups)
	active := setOf(pool)
	first := map[string]MapGroup{}
	for _, g := range groups {
		for _, m := range g.Maps {
			if _, ok := first[m]; !ok {
				first[m] = g
			}
		}
	}
	var offered []MapOffer
	for _, m := range keysOf(first) {
		if !IsMapName(m) {
			continue
		}
		g := first[m]
		offered = append(offered, MapOffer{
			Name:       m,
			ActiveDuty: active[m],
			Group:      g.Name,
			GroupType:  g.GroupType,
			Offered:    mapVPKPresent(cs2Dir, m) && overviews[m],
		})
	}
	if pool == nil {
		pool = []string{}
	}
	return MapProbe{Pool: pool, Offered: offered}
}

// unreadableProbe is the probe when the install's game files cannot be read:
// the known maps that have a map VPK are offered, with no pool.
func unreadableProbe(cs2Dir string, known []string, why string) MapProbe {
	var offered []MapOffer
	for _, m := range unionSorted(known) {
		if !IsMapName(m) {
			continue
		}
		offered = append(offered, MapOffer{Name: m, Offered: mapVPKPresent(cs2Dir, m)})
	}
	return MapProbe{Pool: nil, Offered: offered, Err: why}
}

// keysOf returns the keys of a group index, sorted.
func keysOf(m map[string]MapGroup) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// SelectMaps is the map set of an extraction run:
//
//	(pool ∪ extracted ∪ on) − off
//
// pool is the active-duty pool (nil when unreadable), extracted the maps on
// disk, on and off the user's own deltas (see ToggleMapDelta). The result is
// sorted. Nothing here checks the install: a selected map without data is
// read as far as the install allows.
func SelectMaps(pool, extracted, on, off []string) []string {
	drop := setOf(off)
	out := []string{} // non-nil: an empty selection is not "no selection"
	for _, m := range unionSorted(pool, extracted, on) {
		if !drop[m] {
			out = append(out, m)
		}
	}
	return out
}

// DefaultMapSet is the selection with no user deltas: the active-duty pool and
// the maps already on disk. It is the state a map is in when the user has not
// touched it.
func DefaultMapSet(pool, extracted []string) []string {
	return SelectMaps(pool, extracted, nil, nil)
}

// ToggleMapDelta returns the new on and off delta lists after the user sets
// name to want. defaultOn is whether name is selected with no delta
// (DefaultMapSet contains it). A delta is kept only while it differs from the
// default: setting a map to its default state removes both entries.
func ToggleMapDelta(on, off []string, defaultOn bool, name string, want bool) (newOn, newOff []string) {
	onSet, offSet := setOf(on), setOf(off)
	delete(onSet, name)
	delete(offSet, name)
	switch {
	case want == defaultOn:
		// Back to the default: no delta.
	case want:
		onSet[name] = true
	default:
		offSet[name] = true
	}
	return sortedSet(onSet), sortedSet(offSet)
}

// OfferedMapNames returns the names the probe offers for the install at
// cs2Dir (sorted, offered maps only). Dev tools and tests use it where a
// fixed list of maps used to stand.
func OfferedMapNames(cs2Dir string) []string {
	var out []string
	for _, o := range ProbeMaps(cs2Dir, nil).Offered {
		if o.Offered {
			out = append(out, o.Name)
		}
	}
	return out
}
